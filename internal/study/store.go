package study

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ErrBusy means another nightly is already running against the same state.
var ErrBusy = errors.New("nightly is already running in another terminal")

// Store saves state to a JSON file. It holds a lock for as long as it is
// open, so two copies of nightly can't overwrite each other's tasks.
type Store struct {
	path   string
	unlock func()
}

// DefaultDir is where nightly keeps its state: $NIGHTLY_HOME if set, else
// $XDG_STATE_HOME/nightly, else ~/.local/state/nightly.
func DefaultDir() (string, error) {
	if d := os.Getenv("NIGHTLY_HOME"); d != "" {
		return d, nil
	}
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "nightly"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "nightly"), nil
}

// Open locks the state in dir and loads it. A missing state file is a fresh
// start; an unreadable one is an error, so nothing gets overwritten by
// accident. The folder and file are made private to you, since they hold
// your tasks and your room key.
func Open(dir string) (*Store, *State, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, err
	}
	os.Chmod(dir, 0o700) // in case an older version made it readable
	os.Chmod(filepath.Join(dir, "state.json"), 0o600)
	unlock, err := lock(filepath.Join(dir, "lock"))
	if err != nil {
		return nil, nil, err
	}
	s := &Store{path: filepath.Join(dir, "state.json"), unlock: unlock}
	st := &State{}
	data, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		s.Close()
		return nil, nil, err
	default:
		if err := json.Unmarshal(data, st); err != nil {
			s.Close()
			return nil, nil, fmt.Errorf("can't read %s (move it aside to start fresh): %w", s.path, err)
		}
		st.tidy()
	}
	return s, st, nil
}

// Path is the state file's location.
func (s *Store) Path() string { return s.path }

// Save writes the state atomically: to a new private temporary file first,
// flushed to disk, then renamed over the old one, so neither a crash nor a
// power cut can leave a half-written or empty file. The temporary file has
// a fresh random name, so a leftover or planted file can't change where the
// state goes or who can read it.
func (s *Store) Save(st *State) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.path), "state-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(append(data, '\n'))
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, s.path)
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	// Make the rename itself durable.
	if dir, err := os.Open(filepath.Dir(s.path)); err == nil {
		dir.Sync()
		dir.Close()
	}
	return nil
}

// Close releases the lock.
func (s *Store) Close() {
	if s.unlock != nil {
		s.unlock()
		s.unlock = nil
	}
}
