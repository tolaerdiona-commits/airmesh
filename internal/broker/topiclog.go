package broker

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"sync"
	"time"
)

// Record layout on disk (big-endian):
//
//	payload length uint32 | crc32c uint32 | offset uint64 | unix nanos int64 | payload
//
// The CRC covers offset, timestamp and payload. Offsets start at 0 and are
// dense, so record n has offset n.
const recordHeader = 24

var crcTable = crc32.MakeTable(crc32.Castagnoli)

// ErrOffsetOutOfRange is returned when reading an offset not yet written.
var ErrOffsetOutOfRange = errors.New("broker: offset out of range")

// TopicLog is an append-only log for one topic. Appends and reads are safe
// for concurrent use.
type TopicLog struct {
	mu       sync.RWMutex
	f        *os.File
	path     string
	index    []int64 // file position of each record
	size     int64
	dirty    bool
	maxMsg   int
	notify   chan struct{}
	syncEach bool
	closed   bool
}

// OpenTopicLog opens or creates the log at path and rebuilds its index. A
// torn or corrupt tail (from a crash mid-write) is truncated.
func OpenTopicLog(path string, maxMsg int, syncEach bool) (*TopicLog, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // path built from a validated topic name
	if err != nil {
		return nil, err
	}
	l := &TopicLog{f: f, path: path, maxMsg: maxMsg, notify: make(chan struct{}), syncEach: syncEach}
	if err := l.recover(); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("broker: recover %s: %w", path, err)
	}
	return l, nil
}

func (l *TopicLog) recover() error {
	if _, err := l.f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	r := bufio.NewReaderSize(l.f, 256<<10)
	var pos int64
	var hdr [recordHeader]byte
	buf := make([]byte, 0, 4096)
	for {
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			break // clean EOF or torn header
		}
		n := binary.BigEndian.Uint32(hdr[0:4])
		sum := binary.BigEndian.Uint32(hdr[4:8])
		off := binary.BigEndian.Uint64(hdr[8:16])
		if int64(n) > int64(l.maxMsg) || off != uint64(len(l.index)) {
			break
		}
		if cap(buf) < int(n) {
			buf = make([]byte, n)
		}
		p := buf[:n]
		if _, err := io.ReadFull(r, p); err != nil {
			break
		}
		c := crc32.Update(crc32.Checksum(hdr[8:], crcTable), crcTable, p)
		if c != sum {
			break
		}
		l.index = append(l.index, pos)
		pos += recordHeader + int64(n)
	}
	// Drop anything after the last good record.
	if err := l.f.Truncate(pos); err != nil {
		return err
	}
	if _, err := l.f.Seek(pos, io.SeekStart); err != nil {
		return err
	}
	l.size = pos
	return nil
}

// Append writes payload and returns its offset. The record is in the OS page
// cache when Append returns; it is fsynced before returning if the log was
// opened with syncEach, otherwise by the next Sync.
func (l *TopicLog) Append(payload []byte, ts time.Time) (uint64, error) {
	if len(payload) > l.maxMsg {
		return 0, fmt.Errorf("broker: message of %d bytes exceeds %d", len(payload), l.maxMsg)
	}
	rec := make([]byte, recordHeader+len(payload))
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return 0, os.ErrClosed
	}
	off := uint64(len(l.index))
	binary.BigEndian.PutUint32(rec[0:4], uint32(len(payload))) //nolint:gosec // bounded by maxMsg
	binary.BigEndian.PutUint64(rec[8:16], off)
	binary.BigEndian.PutUint64(rec[16:24], uint64(ts.UnixNano())) //nolint:gosec // bit pattern stored as is
	copy(rec[recordHeader:], payload)
	binary.BigEndian.PutUint32(rec[4:8], crc32.Checksum(rec[8:], crcTable))
	if _, err := l.f.WriteAt(rec, l.size); err != nil {
		// Undo a partial write so the next append starts at a record boundary.
		_ = l.f.Truncate(l.size)
		return 0, err
	}
	if l.syncEach {
		if err := l.f.Sync(); err != nil {
			return 0, err
		}
	} else {
		l.dirty = true
	}
	l.index = append(l.index, l.size)
	l.size += int64(len(rec))
	close(l.notify)
	l.notify = make(chan struct{})
	return off, nil
}

// Read returns the payload and timestamp at offset.
func (l *TopicLog) Read(off uint64) ([]byte, time.Time, error) {
	l.mu.RLock()
	if off >= uint64(len(l.index)) {
		l.mu.RUnlock()
		return nil, time.Time{}, ErrOffsetOutOfRange
	}
	pos := l.index[off]
	end := l.size
	if off+1 < uint64(len(l.index)) {
		end = l.index[off+1]
	}
	f := l.f
	l.mu.RUnlock()
	rec := make([]byte, end-pos)
	if _, err := f.ReadAt(rec, pos); err != nil {
		return nil, time.Time{}, err
	}
	if crc32.Checksum(rec[8:], crcTable) != binary.BigEndian.Uint32(rec[4:8]) {
		return nil, time.Time{}, fmt.Errorf("broker: checksum mismatch at offset %d", off)
	}
	ts := time.Unix(0, int64(binary.BigEndian.Uint64(rec[16:24]))) //nolint:gosec // bit pattern stored as is
	return rec[recordHeader:], ts, nil
}

// Next returns the offset the next append will get.
func (l *TopicLog) Next() uint64 {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return uint64(len(l.index))
}

// Changed returns a channel closed by the next Append.
func (l *TopicLog) Changed() <-chan struct{} {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.notify
}

// Size returns the log size in bytes.
func (l *TopicLog) Size() int64 {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.size
}

// Sync flushes appended records to stable storage if any are pending.
func (l *TopicLog) Sync() error {
	l.mu.Lock()
	if !l.dirty || l.closed {
		l.mu.Unlock()
		return nil
	}
	l.dirty = false
	f := l.f
	l.mu.Unlock()
	return f.Sync()
}

// Close syncs and closes the log.
func (l *TopicLog) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil
	}
	l.closed = true
	err := l.f.Sync()
	if cerr := l.f.Close(); err == nil {
		err = cerr
	}
	return err
}
