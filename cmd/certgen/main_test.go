package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tolaerdiona-commits/airmesh/internal/tlsutil"
)

func TestRemaining(t *testing.T) {
	dir := t.TempDir()
	if _, err := remaining(filepath.Join(dir, "server.crt"), time.Now()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file: got %v", err)
	}
	certs, err := tlsutil.GenerateDev([]string{"localhost"}, 48*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := certs.WriteDir(dir); err != nil {
		t.Fatal(err)
	}
	left, err := remaining(filepath.Join(dir, "server.crt"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if left < 47*time.Hour || left > 49*time.Hour {
		t.Fatalf("remaining = %v, want about 48h", left)
	}
	bad := filepath.Join(dir, "bad.crt")
	if err := os.WriteFile(bad, []byte("not pem"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := remaining(bad, time.Now()); err == nil {
		t.Fatal("garbage should be rejected")
	}
}
