package broker

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// cursorStore persists, per durable subscription, the offset after the
// highest acknowledged message. It is written atomically (temp file, fsync,
// rename). A cursor lost in a crash only causes redelivery, never loss.
type cursorStore struct {
	mu    sync.Mutex
	path  string
	m     map[string]uint64
	dirty bool
}

func openCursorStore(path string) (*cursorStore, error) {
	cs := &cursorStore{path: path, m: map[string]uint64{}}
	b, err := os.ReadFile(path) //nolint:gosec // path inside the configured data dir
	if errors.Is(err, os.ErrNotExist) {
		return cs, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &cs.m); err != nil {
		return nil, err
	}
	return cs, nil
}

func (cs *cursorStore) get(key string) (uint64, bool) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	v, ok := cs.m[key]
	return v, ok
}

// advance moves the cursor forward; it never moves it back.
func (cs *cursorStore) advance(key string, v uint64) {
	cs.mu.Lock()
	if cur, ok := cs.m[key]; !ok || v > cur {
		cs.m[key] = v
		cs.dirty = true
	}
	cs.mu.Unlock()
}

// init records a starting cursor if the key has none.
func (cs *cursorStore) init(key string, v uint64) {
	cs.mu.Lock()
	if _, ok := cs.m[key]; !ok {
		cs.m[key] = v
		cs.dirty = true
	}
	cs.mu.Unlock()
}

func (cs *cursorStore) flush() error {
	cs.mu.Lock()
	if !cs.dirty {
		cs.mu.Unlock()
		return nil
	}
	b, err := json.Marshal(cs.m)
	cs.dirty = false
	cs.mu.Unlock()
	if err != nil {
		return err
	}
	tmp := cs.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) //nolint:gosec // inside data dir
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, cs.path); err != nil {
		return err
	}
	if d, err := os.Open(filepath.Dir(cs.path)); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}
