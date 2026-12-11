# AMP: the AirMesh protocol, version 1

AMP is a length-prefixed binary protocol over TLS 1.3 on TCP. Every message in
either direction is one frame. All integers are big-endian (network order).

## Frame layout

```
 0                   1                   2                   3
 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
+---------------------------------------------------------------+
|                    length (uint32, bytes after this field)    |
+---------------+---------------+-------------------------------+
| version (=1)  |     type      |            flags              |
+---------------+---------------+-------------------------------+
|                                                               |
+                          id (uint64)                          +
|                                                               |
+---------------+-----------------------------------------------+
| topic length  |  topic (0..64 bytes) ...                      |
+---------------+-----------------------------------------------+
|  payload (length - 13 - topic length bytes) ...               |
+---------------------------------------------------------------+
```

| Field        | Size | Notes |
|--------------|------|-------|
| length       | 4    | Bytes that follow. Minimum 13. Maximum is the receiver's limit minus 4 (broker default: frame of 64 KiB total). Checked **before** any allocation. |
| version      | 1    | Must be `1`. Anything else: `ERROR unsupported_version`, close. |
| type         | 1    | See table below. Unknown type: protocol error, close. |
| flags        | 2    | Only bits defined for the type may be set. |
| id           | 8    | Meaning depends on type. |
| topic length | 1    | 0..64. |
| topic        | n    | Lowercase ASCII: first char `[a-z0-9]`, rest `[a-z0-9._-]`. Required for topic frames, must be empty otherwise. |
| payload      | rest | Type-specific limits below. |

## Frame types

| Code | Name        | Dir | Topic | id                      | Payload |
|------|-------------|-----|-------|-------------------------|---------|
| 1    | CONNECT     | C→S | no    | 0                       | auth token, printable ASCII, 1..2048 bytes |
| 2    | CONNACK     | S→C | no    | 0                       | uint16 heartbeat interval in seconds |
| 3    | PUBLISH     | C→S | yes   | client publish id, ≠ 0  | message bytes |
| 4    | PUBACK      | S→C | yes   | the publish id          | uint64 log offset assigned |
| 5    | SUBSCRIBE   | C→S | yes   | client request id, ≠ 0  | durable name, 0..64 bytes of `[A-Za-z0-9._-]`; empty means ephemeral |
| 6    | SUBACK      | S→C | yes   | the request id          | uint64 offset of the first message that will be delivered |
| 7    | DELIVER     | S→C | yes   | log offset              | message bytes |
| 8    | ACK         | C→S | yes   | log offset              | empty |
| 9    | UNSUBSCRIBE | C→S | yes   | client request id       | empty |
| 10   | PING        | both| no    | nonce                   | empty |
| 11   | PONG        | both| no    | nonce echoed            | empty |
| 12   | ERROR       | S→C | no    | related id or 0         | uint16 code, then UTF-8 text (0..256 bytes) |
| 13   | DISCONNECT  | both| no    | 0                       | empty |

Flags:

| Type      | Bit | Name           | Meaning |
|-----------|-----|----------------|---------|
| SUBSCRIBE | 0   | `FromEarliest` | A new durable subscription starts at the first retained message instead of the end of the log. Ignored if the durable name already has a cursor. |
| DELIVER   | 0   | `Redelivery`   | The message was delivered before and not acknowledged. |
| ERROR     | 0   | `Fatal`        | The sender closes the connection after this frame. |

## Session

1. Client opens TLS 1.3 and sends `CONNECT` with its token within 5 seconds.
   Any other first frame, a bad token or a timeout closes the connection.
2. Server replies `CONNACK` with the heartbeat interval `h`. Either side sends
   `PING` when it has sent nothing for `h` seconds. A side that receives nothing
   for `3h` seconds closes the connection.
3. Publish: client sends `PUBLISH` with a unique non-zero id. Once the message
   is written to the topic log, the server replies `PUBACK` with the same id and
   the offset. A client that did not see the `PUBACK` resends after reconnect,
   so a message can be stored twice (at-least-once). Payloads carry their own
   id so consumers can drop duplicates.
4. Subscribe: client sends `SUBSCRIBE`. A **durable** subscription (non-empty
   name) has a cursor stored by the broker: the offset after the highest
   acknowledged message. On every new subscribe with that name, delivery
   resumes at the cursor, so anything delivered but not acknowledged is
   delivered again. An **ephemeral** subscription starts at the end of the log
   and keeps no cursor.
5. `DELIVER` frames for one subscription arrive in offset order. `ACK` is
   cumulative: acknowledging offset `n` acknowledges every earlier offset of
   that subscription. At most 256 messages per subscription are in flight
   without an ACK; delivery pauses until ACKs arrive.
6. `DISCONNECT` asks for a clean close. The server also sends it on shutdown.

## Error codes

| Code | Name                 | Fatal |
|------|----------------------|-------|
| 1    | `protocol`           | yes   |
| 2    | `unsupported_version`| yes   |
| 3    | `unauthorized`       | yes   |
| 4    | `forbidden_topic`    | no    |
| 5    | `rate_limited`       | no    |
| 6    | `slow_consumer`      | yes   |
| 7    | `too_large`          | yes   |
| 8    | `internal`           | yes   |
| 9    | `shutting_down`      | yes   |

## Limits enforced by the broker

- Frame size: 64 KiB by default, checked from the length prefix before reading.
- `CONNECT` must arrive within 5 seconds of the TLS handshake.
- Connections per IP (default 64), publishes per second per connection (token
  bucket, default 500/s with burst 1000), subscriptions per connection (16).
- Every read and write has a deadline.
- Messages above the rate limit are rejected with `ERROR rate_limited` and no
  `PUBACK`; a client that keeps sending past the limit for 10 more frames is
  disconnected.

## Tokens

The token in `CONNECT` is `base64url(claims) "." base64url(HMAC-SHA256(key, claims))`
where `claims` is JSON:

```json
{"sub":"sensor-0042","pub":["readings"],"sub_topics":[],"exp":1765500000}
```

`pub` and `sub_topics` list topic names the client may publish to and subscribe
to; a trailing `*` matches any suffix (`readings*`). `exp` is a Unix time; the
broker rejects tokens that are expired or valid for more than 24 hours. The
signing key comes from the `AIRMESH_TOKEN_KEY` environment variable and the MAC
is compared in constant time.

## Example

`PUBLISH` of `{"x":1}` to topic `readings` with id 7:

```
00 00 00 1c                 length = 28
01                          version
03                          type PUBLISH
00 00                       flags
00 00 00 00 00 00 00 07     id
08                          topic length
72 65 61 64 69 6e 67 73     "readings"
7b 22 78 22 3a 31 7d        payload
```
