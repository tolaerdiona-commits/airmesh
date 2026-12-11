package protocol

import (
	"bufio"
	"encoding/binary"
	"io"
)

// Reader reads frames from a byte stream, enforcing a maximum frame size
// before allocating a buffer for the frame body.
type Reader struct {
	r        *bufio.Reader
	maxFrame int
	buf      []byte
}

// NewReader returns a Reader. maxFrame is the largest total frame size
// accepted; values below MinMaxFrame are raised to it.
func NewReader(r io.Reader, maxFrame int) *Reader {
	if maxFrame < MinMaxFrame {
		maxFrame = MinMaxFrame
	}
	return &Reader{r: bufio.NewReaderSize(r, 16<<10), maxFrame: maxFrame}
}

// ReadFrame reads and validates the next frame. The returned payload is only
// valid until the next call to ReadFrame.
func (r *Reader) ReadFrame() (Frame, error) {
	var lb [LengthSize]byte
	if _, err := io.ReadFull(r.r, lb[:]); err != nil {
		return Frame{}, err
	}
	n := binary.BigEndian.Uint32(lb[:])
	if err := checkLength(n, r.maxFrame); err != nil {
		return Frame{}, err
	}
	if cap(r.buf) < int(n) {
		r.buf = make([]byte, n)
	}
	body := r.buf[:n]
	if _, err := io.ReadFull(r.r, body); err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return Frame{}, err
	}
	return decodeBody(body)
}

// Writer encodes frames into a buffered writer. It is not safe for
// concurrent use.
type Writer struct {
	w   *bufio.Writer
	buf []byte
}

// NewWriter returns a Writer.
func NewWriter(w io.Writer) *Writer {
	return &Writer{w: bufio.NewWriterSize(w, 32<<10)}
}

// WriteFrame validates and buffers f. Call Flush to send buffered frames.
func (w *Writer) WriteFrame(f *Frame) error {
	var err error
	w.buf, err = AppendFrame(w.buf[:0], f)
	if err != nil {
		return err
	}
	_, err = w.w.Write(w.buf)
	return err
}

// Flush sends buffered frames.
func (w *Writer) Flush() error { return w.w.Flush() }

// Buffered returns the number of bytes waiting to be flushed.
func (w *Writer) Buffered() int { return w.w.Buffered() }
