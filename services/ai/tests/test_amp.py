import asyncio
import struct

import pytest

from airmesh_ai import amp


def test_round_trip():
    f = amp.Frame(amp.PUBLISH, 0, 42, "readings", b'{"x":1}')
    data = amp.encode(f)
    assert struct.unpack(">I", data[:4])[0] == len(data) - 4
    assert amp.decode_body(data[4:]) == f


def test_header_layout_matches_protocol_doc():
    data = amp.encode(amp.Frame(amp.SUBSCRIBE, amp.FLAG_FROM_EARLIEST, 7, "ab", b"d"))
    # length, version 1, type 5, flags 1, id 7, topic length 2, topic, payload
    assert data == bytes.fromhex("0000001001050001000000000000000702") + b"abd"


@pytest.mark.parametrize(
    "frame",
    [
        amp.Frame(amp.PUBLISH, topic="Bad Topic"),
        amp.Frame(amp.PUBLISH),  # topic missing
        amp.Frame(amp.PING, topic="readings"),  # topic not allowed
        amp.Frame(amp.PUBLISH, topic="a" * 65),
    ],
)
def test_encode_rejects(frame):
    with pytest.raises(ValueError):
        amp.encode(frame)


def _body(version=1, ftype=amp.PING, tlen=0, rest=b""):
    return amp.HEADER.pack(version, ftype, 0, 0, tlen) + rest


@pytest.mark.parametrize(
    "body",
    [
        b"\x01\x0a",  # too short
        _body(version=2),
        _body(ftype=0),
        _body(ftype=99),
        _body(ftype=amp.PUBLISH, tlen=5, rest=b"ab"),  # topic runs past the end
        _body(ftype=amp.PUBLISH, tlen=2, rest=b"\xff\xfe"),  # not ASCII
        _body(ftype=amp.PUBLISH, tlen=2, rest=b"A!"),  # bad topic
        _body(ftype=amp.PING, tlen=1, rest=b"a"),  # topic on a non-topic frame
    ],
)
def test_decode_rejects(body):
    with pytest.raises(amp.ProtocolError):
        amp.decode_body(body)


async def test_read_frame_checks_length_before_reading():
    r = asyncio.StreamReader()
    r.feed_data(struct.pack(">I", 1 << 30))  # claims 1 GiB, no body follows
    with pytest.raises(amp.ProtocolError, match="out of range"):
        await amp.read_frame(r)


async def test_read_frame_reads_one_frame():
    r = asyncio.StreamReader()
    r.feed_data(amp.encode(amp.Frame(amp.PONG, id=3)) + amp.encode(amp.Frame(amp.PING, id=4)))
    assert (await amp.read_frame(r)).id == 3
    assert (await amp.read_frame(r)).id == 4


def test_u64():
    assert amp.parse_u64(amp.u64(2**64 - 1)) == 2**64 - 1
    with pytest.raises(amp.ProtocolError):
        amp.parse_u64(b"\x00")


def test_error_parsing():
    f = amp.Frame(amp.ERROR, amp.FLAG_FATAL, 0, "", struct.pack(">H", 3) + b"bad token")
    e = amp._error(f)
    assert e.code == 3 and e.fatal and "unauthorized" in str(e)
    assert amp._error(amp.Frame(amp.ERROR, payload=b"")).fatal


def test_client_rejects_bad_subscription():
    c = amp.Client("127.0.0.1", 1, None, "localhost", lambda: "t")  # type: ignore[arg-type]
    with pytest.raises(ValueError):
        c.subscribe("Bad", "", False, lambda m: None)  # type: ignore[arg-type,return-value]
