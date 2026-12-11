package broker

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTopicLogAppendReadReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "readings.log")
	l, err := OpenTopicLog(path, 1024, false)
	if err != nil {
		t.Fatal(err)
	}
	ts := time.Unix(1_700_000_000, 123)
	for i := 0; i < 100; i++ {
		off, err := l.Append([]byte(fmt.Sprintf("msg-%d", i)), ts)
		if err != nil || off != uint64(i) {
			t.Fatalf("append %d: off %d err %v", i, off, err)
		}
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	l, err = OpenTopicLog(path, 1024, false)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if l.Next() != 100 {
		t.Fatalf("next after reopen %d", l.Next())
	}
	for i := 0; i < 100; i++ {
		p, got, err := l.Read(uint64(i))
		if err != nil || string(p) != fmt.Sprintf("msg-%d", i) || !got.Equal(ts) {
			t.Fatalf("read %d: %q %v %v", i, p, got, err)
		}
	}
	if _, _, err := l.Read(100); !errors.Is(err, ErrOffsetOutOfRange) {
		t.Fatalf("read past end: %v", err)
	}
	if off, _ := l.Append([]byte("after"), ts); off != 100 {
		t.Fatalf("append after reopen got offset %d", off)
	}
}

func TestTopicLogTruncatesTornTail(t *testing.T) {
	for _, tc := range []struct {
		name string
		hurt func(path string, size int64)
	}{
		{"partial record", func(path string, size int64) {
			f, _ := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
			_, _ = f.Write([]byte{0, 0, 0, 50, 1, 2, 3})
			_ = f.Close()
		}},
		{"corrupt last payload", func(path string, size int64) {
			f, _ := os.OpenFile(path, os.O_WRONLY, 0)
			_, _ = f.WriteAt([]byte("X"), size-1)
			_ = f.Close()
		}},
		{"garbage tail", func(path string, size int64) {
			f, _ := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
			_, _ = f.Write(bytes.Repeat([]byte{0xff}, 100))
			_ = f.Close()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "t.log")
			l, _ := OpenTopicLog(path, 1024, false)
			for i := 0; i < 10; i++ {
				_, _ = l.Append([]byte("payload"), time.Now())
			}
			size := l.Size()
			_ = l.Close()
			tc.hurt(path, size)
			l, err := OpenTopicLog(path, 1024, false)
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			want := uint64(10)
			if tc.name == "corrupt last payload" {
				want = 9
			}
			if l.Next() != want {
				t.Fatalf("records after recovery %d, want %d", l.Next(), want)
			}
			off, err := l.Append([]byte("new"), time.Now())
			if err != nil || off != want {
				t.Fatalf("append after recovery: %d %v", off, err)
			}
			if p, _, err := l.Read(off); err != nil || string(p) != "new" {
				t.Fatalf("read after recovery: %q %v", p, err)
			}
		})
	}
}

func TestTopicLogRejectsOversize(t *testing.T) {
	l, _ := OpenTopicLog(filepath.Join(t.TempDir(), "t.log"), 8, true)
	defer l.Close()
	if _, err := l.Append(make([]byte, 9), time.Now()); err == nil {
		t.Fatal("oversize message accepted")
	}
}

func TestTopicLogNotify(t *testing.T) {
	l, _ := OpenTopicLog(filepath.Join(t.TempDir(), "t.log"), 64, false)
	defer l.Close()
	ch := l.Changed()
	select {
	case <-ch:
		t.Fatal("notified before append")
	default:
	}
	_, _ = l.Append([]byte("x"), time.Now())
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("no notification")
	}
}
