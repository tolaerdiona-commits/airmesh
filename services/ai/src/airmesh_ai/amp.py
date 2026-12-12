"""Asyncio client for AMP, the AirMesh broker protocol (see docs/PROTOCOL.md)."""

from __future__ import annotations

import asyncio
import contextlib
import logging
import random
import re
import ssl
import struct
from collections.abc import Awaitable, Callable
from dataclasses import dataclass

VERSION = 1
HEADER = struct.Struct(">BBHQB")  # version, type, flags, id, topic length
HEADER_LEN = HEADER.size  # 13
DEFAULT_MAX_FRAME = 64 * 1024

CONNECT, CONNACK, PUBLISH, PUBACK, SUBSCRIBE, SUBACK, DELIVER, ACK = range(1, 9)
UNSUBSCRIBE, PING, PONG, ERROR, DISCONNECT = range(9, 14)

FLAG_FROM_EARLIEST = 1
FLAG_REDELIVERY = 1
FLAG_FATAL = 1

ERROR_NAMES = {
    1: "protocol",
    2: "unsupported_version",
    3: "unauthorized",
    4: "forbidden_topic",
    5: "rate_limited",
    6: "slow_consumer",
    7: "too_large",
    8: "internal",
    9: "shutting_down",
}

_TOPIC_RE = re.compile(r"^[a-z0-9][a-z0-9._-]{0,63}$")
_DURABLE_RE = re.compile(r"^[A-Za-z0-9._-]{0,64}$")
_TOPIC_TYPES = {PUBLISH, PUBACK, SUBSCRIBE, SUBACK, DELIVER, ACK, UNSUBSCRIBE}


class ProtocolError(Exception):
    """The peer sent something that breaks the protocol."""


class BrokerError(Exception):
    """The broker sent an ERROR frame."""

    def __init__(self, code: int, text: str, fatal: bool) -> None:
        super().__init__(f"{ERROR_NAMES.get(code, code)}: {text}")
        self.code = code
        self.fatal = fatal


@dataclass(frozen=True, slots=True)
class Frame:
    type: int
    flags: int = 0
    id: int = 0
    topic: str = ""
    payload: bytes = b""


def encode(f: Frame) -> bytes:
    """Encode a frame, length prefix included."""
    topic = f.topic.encode("ascii")
    if f.topic and not _TOPIC_RE.match(f.topic):
        raise ValueError(f"bad topic {f.topic!r}")
    if (f.type in _TOPIC_TYPES) != bool(f.topic):
        raise ValueError("topic required exactly for topic frames")
    body = HEADER.pack(VERSION, f.type, f.flags, f.id, len(topic)) + topic + f.payload
    return struct.pack(">I", len(body)) + body


def decode_body(body: bytes) -> Frame:
    """Decode a frame body (everything after the length prefix)."""
    if len(body) < HEADER_LEN:
        raise ProtocolError("frame too short")
    version, ftype, flags, fid, tlen = HEADER.unpack_from(body)
    if version != VERSION:
        raise ProtocolError(f"unsupported version {version}")
    if not CONNECT <= ftype <= DISCONNECT:
        raise ProtocolError(f"unknown frame type {ftype}")
    if HEADER_LEN + tlen > len(body):
        raise ProtocolError("topic runs past the frame")
    try:
        topic = body[HEADER_LEN : HEADER_LEN + tlen].decode("ascii")
    except UnicodeDecodeError as e:
        raise ProtocolError("topic is not ASCII") from e
    if topic and not _TOPIC_RE.match(topic):
        raise ProtocolError("bad topic")
    if (ftype in _TOPIC_TYPES) != bool(topic):
        raise ProtocolError("topic present on the wrong frame type")
    return Frame(ftype, flags, fid, topic, bytes(body[HEADER_LEN + tlen :]))


async def read_frame(reader: asyncio.StreamReader, max_frame: int = DEFAULT_MAX_FRAME) -> Frame:
    """Read one frame. The length is checked before the body is read."""
    prefix = await reader.readexactly(4)
    (length,) = struct.unpack(">I", prefix)
    if length < HEADER_LEN or length > max_frame - 4:
        raise ProtocolError(f"frame length {length} out of range")
    return decode_body(await reader.readexactly(length))


def u64(n: int) -> bytes:
    return struct.pack(">Q", n)


def parse_u64(p: bytes) -> int:
    if len(p) != 8:
        raise ProtocolError("expected an 8-byte payload")
    return struct.unpack(">Q", p)[0]


def client_tls(ca_file: str) -> ssl.SSLContext:
    """A TLS 1.3 client context that verifies the broker against ca_file."""
    ctx = ssl.create_default_context(ssl.Purpose.SERVER_AUTH, cafile=ca_file)
    ctx.minimum_version = ssl.TLSVersion.TLSv1_3
    ctx.check_hostname = True
    ctx.verify_mode = ssl.CERT_REQUIRED
    return ctx


@dataclass(frozen=True, slots=True)
class Message:
    topic: str
    offset: int
    payload: bytes
    redelivered: bool


Handler = Callable[[Message], Awaitable[None]]


@dataclass(slots=True)
class _Sub:
    topic: str
    durable: str
    from_earliest: bool
    handler: Handler


@dataclass(slots=True)
class _Pending:
    topic: str
    payload: bytes
    future: asyncio.Future[int]


class Client:
    """A reconnecting AMP client.

    Register subscriptions with subscribe() before calling run(). Each
    delivery is acknowledged after its handler returns, so delivery is at least
    once; handlers must tolerate duplicates.
    """

    def __init__(
        self,
        host: str,
        port: int,
        tls: ssl.SSLContext,
        server_name: str,
        token: Callable[[], str],
        *,
        name: str = "client",
        max_frame: int = DEFAULT_MAX_FRAME,
        connect_timeout: float = 5.0,
        write_timeout: float = 5.0,
        min_backoff: float = 0.1,
        max_backoff: float = 10.0,
        max_pending: int = 10000,
        logger: logging.Logger | None = None,
    ) -> None:
        self._host, self._port, self._tls, self._server_name = host, port, tls, server_name
        self._token = token
        self._name = name
        self._max_frame = max_frame
        self._connect_timeout = connect_timeout
        self._write_timeout = write_timeout
        self._min_backoff, self._max_backoff = min_backoff, max_backoff
        self._max_pending = max_pending
        self._log = logger or logging.getLogger("airmesh.amp")
        self._subs: list[_Sub] = []
        self._pending: dict[int, _Pending] = {}
        self._next_id = 1
        self._writer: asyncio.StreamWriter | None = None
        self._write_lock = asyncio.Lock()
        self._last_write = 0.0
        self.connected = asyncio.Event()
        self.reconnects = 0

    def subscribe(self, topic: str, durable: str, from_earliest: bool, handler: Handler) -> None:
        if not _TOPIC_RE.match(topic) or not _DURABLE_RE.match(durable):
            raise ValueError("bad topic or durable name")
        self._subs.append(_Sub(topic, durable, from_earliest, handler))

    def _new_id(self) -> int:
        i = self._next_id
        self._next_id += 1
        return i

    async def publish(self, topic: str, payload: bytes, ack_timeout: float = 10.0) -> int:
        """Publish and wait for the broker's acknowledgement; returns the offset.

        While disconnected the message waits and is sent after reconnecting.
        """
        if not _TOPIC_RE.match(topic):
            raise ValueError("bad topic")
        if len(payload) > self._max_frame - 4 - HEADER_LEN - len(topic):
            raise ValueError("payload too large")
        if len(self._pending) >= self._max_pending:
            raise RuntimeError("too many unacknowledged publishes")
        fid = self._new_id()
        fut: asyncio.Future[int] = asyncio.get_running_loop().create_future()
        self._pending[fid] = _Pending(topic, payload, fut)
        if self.connected.is_set():
            with contextlib.suppress(OSError, ConnectionError, TimeoutError):
                await self._send(Frame(PUBLISH, 0, fid, topic, payload))
        # On timeout the message stays pending and is resent after a reconnect,
        # so the caller must treat a timeout as "maybe published".
        return await asyncio.wait_for(asyncio.shield(fut), ack_timeout)

    async def _send(self, f: Frame) -> None:
        w = self._writer
        if w is None:
            raise ConnectionError("not connected")
        data = encode(f)
        async with self._write_lock:
            w.write(data)
            await asyncio.wait_for(w.drain(), self._write_timeout)
            self._last_write = asyncio.get_running_loop().time()

    async def run(self, stop: asyncio.Event) -> None:
        """Connect and keep reconnecting until stop is set."""
        attempt = 0
        while not stop.is_set():
            try:
                await self._session(stop)
                attempt = 0
            except asyncio.CancelledError:
                raise
            except BrokerError as e:
                self._log.warning("broker error", extra={"client": self._name, "err": str(e)})
            except (
                OSError,
                ConnectionError,
                TimeoutError,
                ProtocolError,
                asyncio.IncompleteReadError,
                ssl.SSLError,
            ) as e:
                self._log.info("connection lost", extra={"client": self._name, "err": repr(e)})
            finally:
                self.connected.clear()
                self._writer = None
            if stop.is_set():
                break
            attempt += 1
            self.reconnects += 1
            cap = min(self._max_backoff, self._min_backoff * (2 ** min(attempt, 16)))
            delay = random.uniform(0, cap)  # noqa: S311 - jitter, not security
            with contextlib.suppress(TimeoutError):
                await asyncio.wait_for(stop.wait(), delay)

    async def _session(self, stop: asyncio.Event) -> None:
        reader, writer = await asyncio.wait_for(
            asyncio.open_connection(
                self._host, self._port, ssl=self._tls, server_hostname=self._server_name
            ),
            self._connect_timeout,
        )
        self._writer = writer
        tasks: list[asyncio.Task[None]] = []
        try:
            await self._send(Frame(CONNECT, payload=self._token().encode("ascii")))
            ack = await asyncio.wait_for(read_frame(reader, self._max_frame), self._connect_timeout)
            if ack.type == ERROR:
                raise _error(ack)
            if ack.type != CONNACK or len(ack.payload) != 2:
                raise ProtocolError("expected CONNACK")
            heartbeat = max(1, struct.unpack(">H", ack.payload)[0])
            pending_subs: dict[int, _Sub] = {}
            for s in self._subs:
                sid = self._new_id()
                pending_subs[sid] = s
                flags = FLAG_FROM_EARLIEST if s.from_earliest else 0
                await self._send(Frame(SUBSCRIBE, flags, sid, s.topic, s.durable.encode()))
            for fid in sorted(self._pending):
                p = self._pending[fid]
                if not p.future.done():
                    await self._send(Frame(PUBLISH, 0, fid, p.topic, p.payload))
            self.connected.set()
            tasks.append(asyncio.create_task(self._pinger(heartbeat)))
            stop_task = asyncio.create_task(stop.wait())
            read_task = asyncio.create_task(self._read_loop(reader, heartbeat, pending_subs))
            tasks += [stop_task, read_task]
            done, _ = await asyncio.wait(
                [stop_task, read_task, tasks[0]], return_when=asyncio.FIRST_COMPLETED
            )
            if stop_task in done:
                with contextlib.suppress(Exception):
                    await self._send(Frame(DISCONNECT))
                return
            for t in done:
                t.result()  # re-raise the failure
        finally:
            for t in tasks:
                t.cancel()
            for t in tasks:
                with contextlib.suppress(BaseException):
                    await t
            writer.close()
            with contextlib.suppress(Exception):
                await asyncio.wait_for(writer.wait_closed(), 1)

    async def _pinger(self, heartbeat: int) -> None:
        loop = asyncio.get_running_loop()
        nonce = 0
        while True:
            await asyncio.sleep(heartbeat / 2)
            if loop.time() - self._last_write >= heartbeat:
                nonce += 1
                await self._send(Frame(PING, id=nonce))

    async def _read_loop(
        self, reader: asyncio.StreamReader, heartbeat: int, subs: dict[int, _Sub]
    ) -> None:
        by_topic: dict[str, _Sub] = {}
        while True:
            f = await asyncio.wait_for(read_frame(reader, self._max_frame), 3 * heartbeat)
            if f.type == DELIVER:
                s = by_topic.get(f.topic)
                if s is None:
                    raise ProtocolError(f"delivery for unsubscribed topic {f.topic}")
                msg = Message(f.topic, f.id, f.payload, bool(f.flags & FLAG_REDELIVERY))
                try:
                    await s.handler(msg)
                except Exception:
                    self._log.exception("handler failed", extra={"topic": f.topic, "offset": f.id})
                await self._send(Frame(ACK, 0, f.id, f.topic))
            elif f.type == PUBACK:
                p = self._pending.pop(f.id, None)
                if p is not None and not p.future.done():
                    p.future.set_result(parse_u64(f.payload))
            elif f.type == SUBACK:
                s = subs.pop(f.id, None)
                if s is None:
                    raise ProtocolError("SUBACK for an unknown request")
                by_topic[s.topic] = s
            elif f.type == PING:
                await self._send(Frame(PONG, id=f.id))
            elif f.type == PONG:
                pass
            elif f.type == ERROR:
                err = _error(f)
                if err.fatal:
                    raise err
                p = self._pending.pop(f.id, None)
                if p is not None and not p.future.done():
                    p.future.set_exception(err)
                else:
                    self._log.warning("broker error", extra={"err": str(err)})
            elif f.type == DISCONNECT:
                raise ConnectionError("broker disconnected")
            else:
                raise ProtocolError(f"unexpected frame type {f.type}")


def _error(f: Frame) -> BrokerError:
    if len(f.payload) < 2:
        return BrokerError(0, "malformed ERROR", True)
    code = struct.unpack(">H", f.payload[:2])[0]
    text = f.payload[2:258].decode("utf-8", "replace")
    return BrokerError(code, text, bool(f.flags & FLAG_FATAL))
