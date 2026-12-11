package protocol

import (
	"bytes"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"testing"
)

func mustEncode(t *testing.T, f *Frame) []byte {
	t.Helper()
	b, err := AppendFrame(nil, f)
	if err != nil {
		t.Fatalf("encode %v: %v", f.Type, err)
	}
	return b
}

func TestSpecExample(t *testing.T) {
	want := "0000001c" + "01" + "03" + "0000" + "0000000000000007" + "08" +
		hex.EncodeToString([]byte("readings")) + hex.EncodeToString([]byte(`{"x":1}`))
	got := hex.EncodeToString(mustEncode(t, &Frame{Type: TypePublish, ID: 7, Topic: "readings", Payload: []byte(`{"x":1}`)}))
	if got != want {
		t.Fatalf("encoding mismatch\n got %s\nwant %s", got, want)
	}
}

func TestRoundTripAllTypes(t *testing.T) {
	frames := []Frame{
		{Type: TypeConnect, Payload: []byte("abc.def")},
		{Type: TypeConnAck, Payload: []byte{0, 10}},
		{Type: TypePublish, ID: 1, Topic: "readings", Payload: []byte("hello")},
		{Type: TypePublish, ID: 2, Topic: "a"},
		{Type: TypePubAck, ID: 1, Topic: "readings", Payload: Uint64Payload(42)},
		{Type: TypeSubscribe, ID: 3, Topic: "alerts", Flags: FlagFromEarliest, Payload: []byte("gateway-1")},
		{Type: TypeSubscribe, ID: 4, Topic: "alerts"},
		{Type: TypeSubAck, ID: 3, Topic: "alerts", Payload: Uint64Payload(0)},
		{Type: TypeDeliver, ID: 0, Topic: "alerts", Flags: FlagRedelivery, Payload: []byte("{}")},
		{Type: TypeAck, ID: 9, Topic: "alerts"},
		{Type: TypeUnsubscribe, ID: 5, Topic: "alerts"},
		{Type: TypePing, ID: 77},
		{Type: TypePong, ID: 77},
		*ErrorFrame(ErrCodeRateLimited, 5, false, "slow down"),
		*ErrorFrame(ErrCodeUnauthorized, 0, true, ""),
		{Type: TypeDisconnect},
	}
	for _, f := range frames {
		f := f
		t.Run(f.Type.String(), func(t *testing.T) {
			b := mustEncode(t, &f)
			if len(b) != f.EncodedSize() {
				t.Fatalf("EncodedSize %d, encoded %d", f.EncodedSize(), len(b))
			}
			got, err := Decode(b, DefaultMaxFrame)
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			if got.Type != f.Type || got.Flags != f.Flags || got.ID != f.ID || got.Topic != f.Topic || !bytes.Equal(got.Payload, f.Payload) {
				t.Fatalf("round trip mismatch: got %+v want %+v", got, f)
			}
		})
	}
}

func TestValidateRejects(t *testing.T) {
	long := strings.Repeat("a", MaxTopicLen+1)
	cases := []struct {
		name string
		f    Frame
		want error
	}{
		{"unknown type", Frame{Type: 99}, ErrUnknownType},
		{"zero type", Frame{Type: 0}, ErrUnknownType},
		{"publish no topic", Frame{Type: TypePublish, ID: 1}, ErrBadTopic},
		{"publish zero id", Frame{Type: TypePublish, Topic: "t"}, ErrBadID},
		{"publish flags", Frame{Type: TypePublish, ID: 1, Topic: "t", Flags: 1}, ErrBadFlags},
		{"subscribe unknown flag", Frame{Type: TypeSubscribe, ID: 1, Topic: "t", Flags: 2}, ErrBadFlags},
		{"ping with topic", Frame{Type: TypePing, Topic: "t"}, ErrBadTopic},
		{"topic uppercase", Frame{Type: TypePublish, ID: 1, Topic: "Readings"}, ErrBadTopic},
		{"topic leading dot", Frame{Type: TypePublish, ID: 1, Topic: ".x"}, ErrBadTopic},
		{"topic slash", Frame{Type: TypePublish, ID: 1, Topic: "a/b"}, ErrBadTopic},
		{"topic unicode", Frame{Type: TypePublish, ID: 1, Topic: "é"}, ErrBadTopic},
		{"topic too long", Frame{Type: TypePublish, ID: 1, Topic: long}, ErrBadTopic},
		{"connect empty", Frame{Type: TypeConnect}, ErrBadPayload},
		{"connect space", Frame{Type: TypeConnect, Payload: []byte("a b")}, ErrBadPayload},
		{"connect nonzero id", Frame{Type: TypeConnect, ID: 1, Payload: []byte("a")}, ErrBadID},
		{"connect too long", Frame{Type: TypeConnect, Payload: bytes.Repeat([]byte("a"), MaxTokenLen+1)}, ErrBadPayload},
		{"puback short", Frame{Type: TypePubAck, ID: 1, Topic: "t", Payload: []byte{1}}, ErrBadPayload},
		{"connack long", Frame{Type: TypeConnAck, Payload: []byte{0, 0, 0}}, ErrBadPayload},
		{"durable bad char", Frame{Type: TypeSubscribe, ID: 1, Topic: "t", Payload: []byte("a b")}, ErrBadPayload},
		{"durable too long", Frame{Type: TypeSubscribe, ID: 1, Topic: "t", Payload: bytes.Repeat([]byte("a"), 65)}, ErrBadPayload},
		{"error no code", Frame{Type: TypeError, Payload: []byte{1}}, ErrBadPayload},
		{"error bad utf8", Frame{Type: TypeError, Payload: []byte{0, 1, 0xff}}, ErrBadPayload},
		{"disconnect id", Frame{Type: TypeDisconnect, ID: 3}, ErrBadID},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.f.Validate()
			if !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
			if _, err := AppendFrame(nil, &c.f); err == nil {
				t.Fatal("AppendFrame accepted an invalid frame")
			}
		})
	}
}

func TestDecodeRejectsWireErrors(t *testing.T) {
	good := mustEncode(t, &Frame{Type: TypePublish, ID: 1, Topic: "readings", Payload: []byte("x")})
	mut := func(fn func(b []byte) []byte) []byte {
		c := append([]byte(nil), good...)
		return fn(c)
	}
	cases := []struct {
		name string
		b    []byte
		want error
	}{
		{"empty", nil, ErrFrameTooShort},
		{"length below header", []byte{0, 0, 0, 5, 1, 3, 0, 0, 0}, ErrFrameTooShort},
		{"length too big", []byte{0xff, 0xff, 0xff, 0xff}, ErrFrameTooLarge},
		{"truncated", good[:len(good)-1], ErrTrailing},
		{"extra byte", append(append([]byte(nil), good...), 0), ErrTrailing},
		{"bad version", mut(func(b []byte) []byte { b[4] = 2; return b }), ErrUnsupportedVersion},
		{"topic length past end", mut(func(b []byte) []byte { b[16] = 60; return b }), ErrBadTopic},
		{"topic length over max", mut(func(b []byte) []byte { b[16] = 200; return b }), ErrBadTopic},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := Decode(c.b, DefaultMaxFrame); !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
		})
	}
}

func TestReaderStream(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	for i := uint64(1); i <= 100; i++ {
		if err := w.WriteFrame(&Frame{Type: TypePublish, ID: i, Topic: "readings", Payload: bytes.Repeat([]byte{byte(i)}, int(i))}); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	r := NewReader(&buf, DefaultMaxFrame)
	for i := uint64(1); i <= 100; i++ {
		f, err := r.ReadFrame()
		if err != nil {
			t.Fatalf("frame %d: %v", i, err)
		}
		if f.ID != i || len(f.Payload) != int(i) || f.Payload[0] != byte(i) {
			t.Fatalf("frame %d mismatch: %+v", i, f)
		}
	}
	if _, err := r.ReadFrame(); !errors.Is(err, io.EOF) {
		t.Fatalf("want EOF, got %v", err)
	}
}

// countingReader fails the test if more bytes than allowed are read, proving
// the length check happens before the body is read or allocated.
type countingReader struct {
	r     io.Reader
	read  int
	limit int
	t     *testing.T
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.read += n
	if c.read > c.limit {
		c.t.Fatalf("read %d bytes, limit %d", c.read, c.limit)
	}
	return n, err
}

func TestReaderRejectsOversizeBeforeReadingBody(t *testing.T) {
	// Length claims 1 GiB; only the 4-byte prefix plus bufio's first fill may be read.
	data := append([]byte{0x40, 0, 0, 0}, make([]byte, 64)...)
	cr := &countingReader{r: bytes.NewReader(data), limit: len(data), t: t}
	r := NewReader(cr, DefaultMaxFrame)
	if _, err := r.ReadFrame(); !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("got %v", err)
	}
	if cap(r.buf) != 0 {
		t.Fatalf("allocated %d bytes for an oversize frame", cap(r.buf))
	}
}

func TestReaderTruncatedBody(t *testing.T) {
	good := mustEncode(t, &Frame{Type: TypePing, ID: 1})
	r := NewReader(bytes.NewReader(good[:len(good)-2]), DefaultMaxFrame)
	if _, err := r.ReadFrame(); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("got %v", err)
	}
}

func TestErrorFrameTruncatesAtRuneBoundary(t *testing.T) {
	f := ErrorFrame(ErrCodeInternal, 0, true, strings.Repeat("é", 200))
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
	code, text := ParseError(f.Payload)
	if code != ErrCodeInternal || len(text) > MaxErrorTextLen {
		t.Fatalf("code %d len %d", code, len(text))
	}
}

func TestPayloadUint64(t *testing.T) {
	if PayloadUint64(Uint64Payload(1<<40)) != 1<<40 || PayloadUint64([]byte{1}) != 0 {
		t.Fatal("uint64 payload helpers broken")
	}
}
