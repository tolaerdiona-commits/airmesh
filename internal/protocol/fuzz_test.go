package protocol

import (
	"bytes"
	"testing"
)

func seedFrames(f *testing.F) {
	seeds := []Frame{
		{Type: TypeConnect, Payload: []byte("token.sig")},
		{Type: TypePublish, ID: 7, Topic: "readings", Payload: []byte(`{"pm25":12.5}`)},
		{Type: TypeSubscribe, ID: 1, Topic: "alerts", Flags: FlagFromEarliest, Payload: []byte("ai")},
		{Type: TypeDeliver, ID: 3, Topic: "alerts", Payload: []byte("x")},
		*ErrorFrame(ErrCodeProtocol, 0, true, "bad"),
	}
	for i := range seeds {
		b, err := AppendFrame(nil, &seeds[i])
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Add([]byte{})
	f.Add([]byte{0, 0, 0, 13, 1, 10, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	f.Add([]byte{0xff, 0xff, 0xff, 0xff, 1})
}

// FuzzDecode checks that Decode never panics, and that every frame it accepts
// is valid and re-encodes to the same bytes.
func FuzzDecode(f *testing.F) {
	seedFrames(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		fr, err := Decode(data, DefaultMaxFrame)
		if err != nil {
			return
		}
		if err := fr.Validate(); err != nil {
			t.Fatalf("decoded frame fails validation: %v", err)
		}
		out, err := AppendFrame(nil, &fr)
		if err != nil {
			t.Fatalf("re-encode: %v", err)
		}
		if !bytes.Equal(out, data) {
			t.Fatalf("round trip changed bytes\n in %x\nout %x", data, out)
		}
	})
}

// FuzzReader feeds arbitrary streams to the Reader, which must never panic
// and must stop at the first error.
func FuzzReader(f *testing.F) {
	seedFrames(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		r := NewReader(bytes.NewReader(data), MinMaxFrame)
		for i := 0; i < 1000; i++ {
			fr, err := r.ReadFrame()
			if err != nil {
				return
			}
			if err := fr.Validate(); err != nil {
				t.Fatalf("reader returned invalid frame: %v", err)
			}
		}
	})
}
