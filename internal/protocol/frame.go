// Package protocol implements AMP, the AirMesh length-prefixed binary framing
// protocol described in docs/PROTOCOL.md.
//
// Every field read from the network is validated here: lengths are checked
// before allocation, unknown types, versions and flags are rejected, and
// topics and text payloads are checked for allowed characters.
package protocol

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"unicode/utf8"
)

// Version is the only protocol version this package speaks.
const Version uint8 = 1

const (
	// HeaderSize is the fixed part after the length prefix:
	// version(1) + type(1) + flags(2) + id(8) + topic length(1).
	HeaderSize = 13
	// LengthSize is the size of the length prefix.
	LengthSize = 4
	// MaxTopicLen is the longest allowed topic name.
	MaxTopicLen = 64
	// MaxDurableNameLen is the longest durable subscription name.
	MaxDurableNameLen = 64
	// MaxTokenLen is the longest token accepted in CONNECT.
	MaxTokenLen = 2048
	// MaxErrorTextLen is the longest error text.
	MaxErrorTextLen = 256
	// DefaultMaxFrame is the default maximum total frame size, length prefix included.
	DefaultMaxFrame = 64 << 10
	// MinMaxFrame is the smallest frame limit a reader may be configured with.
	MinMaxFrame = LengthSize + HeaderSize + MaxTopicLen + MaxTokenLen
)

// Type identifies a frame type.
type Type uint8

// Frame types.
const (
	TypeConnect     Type = 1
	TypeConnAck     Type = 2
	TypePublish     Type = 3
	TypePubAck      Type = 4
	TypeSubscribe   Type = 5
	TypeSubAck      Type = 6
	TypeDeliver     Type = 7
	TypeAck         Type = 8
	TypeUnsubscribe Type = 9
	TypePing        Type = 10
	TypePong        Type = 11
	TypeError       Type = 12
	TypeDisconnect  Type = 13
)

// Flags.
const (
	FlagFromEarliest uint16 = 1 << 0 // SUBSCRIBE
	FlagRedelivery   uint16 = 1 << 0 // DELIVER
	FlagFatal        uint16 = 1 << 0 // ERROR
)

// ErrorCode is carried in ERROR frames.
type ErrorCode uint16

// Error codes.
const (
	ErrCodeProtocol           ErrorCode = 1
	ErrCodeUnsupportedVersion ErrorCode = 2
	ErrCodeUnauthorized       ErrorCode = 3
	ErrCodeForbiddenTopic     ErrorCode = 4
	ErrCodeRateLimited        ErrorCode = 5
	ErrCodeSlowConsumer       ErrorCode = 6
	ErrCodeTooLarge           ErrorCode = 7
	ErrCodeInternal           ErrorCode = 8
	ErrCodeShuttingDown       ErrorCode = 9
)

var typeNames = map[Type]string{
	TypeConnect: "CONNECT", TypeConnAck: "CONNACK", TypePublish: "PUBLISH",
	TypePubAck: "PUBACK", TypeSubscribe: "SUBSCRIBE", TypeSubAck: "SUBACK",
	TypeDeliver: "DELIVER", TypeAck: "ACK", TypeUnsubscribe: "UNSUBSCRIBE",
	TypePing: "PING", TypePong: "PONG", TypeError: "ERROR", TypeDisconnect: "DISCONNECT",
}

func (t Type) String() string {
	if n, ok := typeNames[t]; ok {
		return n
	}
	return fmt.Sprintf("Type(%d)", uint8(t))
}

// Errors returned by the codec. They can be matched with errors.Is.
var (
	ErrFrameTooLarge      = errors.New("protocol: frame too large")
	ErrFrameTooShort      = errors.New("protocol: frame too short")
	ErrUnsupportedVersion = errors.New("protocol: unsupported version")
	ErrUnknownType        = errors.New("protocol: unknown frame type")
	ErrBadFlags           = errors.New("protocol: flags not allowed for type")
	ErrBadTopic           = errors.New("protocol: invalid topic")
	ErrBadPayload         = errors.New("protocol: invalid payload")
	ErrBadID              = errors.New("protocol: invalid id")
	ErrTrailing           = errors.New("protocol: length does not match content")
)

// Frame is one decoded protocol message.
type Frame struct {
	Type    Type
	Flags   uint16
	ID      uint64
	Topic   string
	Payload []byte
}

type rule struct {
	topic      bool   // topic required (true) or forbidden (false)
	flags      uint16 // allowed flag bits
	idNonZero  bool
	idZero     bool
	payloadMin int
	payloadMax int // -1: limited only by frame size
	check      func([]byte) error
}

var rules = map[Type]rule{
	TypeConnect:     {payloadMin: 1, payloadMax: MaxTokenLen, idZero: true, check: printableASCII},
	TypeConnAck:     {payloadMin: 2, payloadMax: 2, idZero: true},
	TypePublish:     {topic: true, idNonZero: true, payloadMax: -1},
	TypePubAck:      {topic: true, idNonZero: true, payloadMin: 8, payloadMax: 8},
	TypeSubscribe:   {topic: true, flags: FlagFromEarliest, idNonZero: true, payloadMax: MaxDurableNameLen, check: durableName},
	TypeSubAck:      {topic: true, idNonZero: true, payloadMin: 8, payloadMax: 8},
	TypeDeliver:     {topic: true, flags: FlagRedelivery, payloadMax: -1},
	TypeAck:         {topic: true},
	TypeUnsubscribe: {topic: true, idNonZero: true},
	TypePing:        {},
	TypePong:        {},
	TypeError:       {flags: FlagFatal, payloadMin: 2, payloadMax: 2 + MaxErrorTextLen, check: errorPayload},
	TypeDisconnect:  {idZero: true},
}

// Validate checks every field of f against the rules for its type.
func (f *Frame) Validate() error {
	r, ok := rules[f.Type]
	if !ok {
		return fmt.Errorf("%w: %d", ErrUnknownType, uint8(f.Type))
	}
	if f.Flags&^r.flags != 0 {
		return fmt.Errorf("%w: %s flags %#04x", ErrBadFlags, f.Type, f.Flags)
	}
	if r.idNonZero && f.ID == 0 {
		return fmt.Errorf("%w: %s requires non-zero id", ErrBadID, f.Type)
	}
	if r.idZero && f.ID != 0 {
		return fmt.Errorf("%w: %s requires zero id", ErrBadID, f.Type)
	}
	if r.topic {
		if err := ValidateTopic(f.Topic); err != nil {
			return err
		}
	} else if f.Topic != "" {
		return fmt.Errorf("%w: %s must not carry a topic", ErrBadTopic, f.Type)
	}
	n := len(f.Payload)
	if n < r.payloadMin || (r.payloadMax >= 0 && n > r.payloadMax) {
		return fmt.Errorf("%w: %s payload length %d", ErrBadPayload, f.Type, n)
	}
	if r.check != nil {
		if err := r.check(f.Payload); err != nil {
			return fmt.Errorf("%w: %s: %w", ErrBadPayload, f.Type, err)
		}
	}
	return nil
}

// ValidateTopic reports whether s is a legal topic name.
func ValidateTopic(s string) error {
	if len(s) == 0 || len(s) > MaxTopicLen {
		return fmt.Errorf("%w: length %d", ErrBadTopic, len(s))
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case i > 0 && (c == '.' || c == '_' || c == '-'):
		default:
			return fmt.Errorf("%w: byte %#02x at %d", ErrBadTopic, c, i)
		}
	}
	return nil
}

// ValidDurableName reports whether s is a legal durable subscription name.
func ValidDurableName(s string) bool { return durableName([]byte(s)) == nil }

func durableName(b []byte) error {
	if len(b) > MaxDurableNameLen {
		return errors.New("durable name too long")
	}
	for _, c := range b {
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-'
		if !ok {
			return errors.New("durable name has a forbidden byte")
		}
	}
	return nil
}

func printableASCII(b []byte) error {
	for _, c := range b {
		if c < 0x21 || c > 0x7e {
			return errors.New("non-printable byte")
		}
	}
	return nil
}

func errorPayload(b []byte) error {
	if !utf8.Valid(b[2:]) {
		return errors.New("error text is not UTF-8")
	}
	return nil
}

// EncodedSize returns the total size of f on the wire, length prefix included.
func (f *Frame) EncodedSize() int {
	return LengthSize + HeaderSize + len(f.Topic) + len(f.Payload)
}

// AppendFrame validates f and appends its wire form to dst.
func AppendFrame(dst []byte, f *Frame) ([]byte, error) {
	if err := f.Validate(); err != nil {
		return dst, err
	}
	body := HeaderSize + len(f.Topic) + len(f.Payload)
	if int64(body) > math.MaxUint32 {
		return dst, ErrFrameTooLarge
	}
	dst = binary.BigEndian.AppendUint32(dst, uint32(body)) //nolint:gosec // bounded by the check above
	dst = append(dst, Version, byte(f.Type))
	dst = binary.BigEndian.AppendUint16(dst, f.Flags)
	dst = binary.BigEndian.AppendUint64(dst, f.ID)
	dst = append(dst, byte(len(f.Topic))) //nolint:gosec // Validate caps topics at MaxTopicLen
	dst = append(dst, f.Topic...)
	dst = append(dst, f.Payload...)
	return dst, nil
}

// Decode parses exactly one complete frame, length prefix included, from b.
// maxFrame limits the total frame size. The returned payload aliases b.
func Decode(b []byte, maxFrame int) (Frame, error) {
	if len(b) < LengthSize {
		return Frame{}, ErrFrameTooShort
	}
	n := binary.BigEndian.Uint32(b)
	if err := checkLength(n, maxFrame); err != nil {
		return Frame{}, err
	}
	if int64(len(b)-LengthSize) != int64(n) {
		return Frame{}, ErrTrailing
	}
	return decodeBody(b[LengthSize:])
}

func checkLength(n uint32, maxFrame int) error {
	if n < HeaderSize {
		return ErrFrameTooShort
	}
	if int64(n)+LengthSize > int64(maxFrame) {
		return fmt.Errorf("%w: %d bytes, limit %d", ErrFrameTooLarge, int64(n)+LengthSize, maxFrame)
	}
	return nil
}

func decodeBody(b []byte) (Frame, error) {
	if b[0] != Version {
		return Frame{}, fmt.Errorf("%w: %d", ErrUnsupportedVersion, b[0])
	}
	f := Frame{
		Type:  Type(b[1]),
		Flags: binary.BigEndian.Uint16(b[2:4]),
		ID:    binary.BigEndian.Uint64(b[4:12]),
	}
	tl := int(b[12])
	if tl > MaxTopicLen || HeaderSize+tl > len(b) {
		return Frame{}, fmt.Errorf("%w: topic length %d", ErrBadTopic, tl)
	}
	f.Topic = string(b[HeaderSize : HeaderSize+tl])
	if p := b[HeaderSize+tl:]; len(p) > 0 {
		f.Payload = p
	}
	if err := f.Validate(); err != nil {
		return Frame{}, err
	}
	return f, nil
}

// Uint64Payload encodes v as an 8-byte payload (PUBACK, SUBACK).
func Uint64Payload(v uint64) []byte { return binary.BigEndian.AppendUint64(nil, v) }

// PayloadUint64 decodes an 8-byte payload. It returns 0 for other lengths.
func PayloadUint64(p []byte) uint64 {
	if len(p) != 8 {
		return 0
	}
	return binary.BigEndian.Uint64(p)
}

// ErrorFrame builds an ERROR frame. Text longer than the limit is cut at a
// UTF-8 boundary.
func ErrorFrame(code ErrorCode, related uint64, fatal bool, text string) *Frame {
	for len(text) > MaxErrorTextLen {
		_, size := utf8.DecodeLastRuneInString(text)
		text = text[:len(text)-size]
	}
	if !utf8.ValidString(text) {
		text = "invalid error text"
	}
	p := binary.BigEndian.AppendUint16(nil, uint16(code))
	p = append(p, text...)
	f := &Frame{Type: TypeError, ID: related, Payload: p}
	if fatal {
		f.Flags = FlagFatal
	}
	return f
}

// ParseError returns the code and text of an ERROR frame payload.
func ParseError(p []byte) (ErrorCode, string) {
	if len(p) < 2 {
		return 0, ""
	}
	return ErrorCode(binary.BigEndian.Uint16(p)), string(p[2:])
}
