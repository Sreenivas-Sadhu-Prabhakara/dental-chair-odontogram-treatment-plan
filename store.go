package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/dental-chair-odontogram-treatment-plan/internal/chart"
)

// Settings are the clinic's own choices. They are not part of the hashed log:
// none of them changes what a past entry means. Fees and due dates, which do,
// are written into the entries themselves.
type Settings struct {
	Clinic   string         `json:"clinic"`
	Currency chart.Currency `json:"currency"`
	WaitDays int            `json:"waitDays"`
}

// File is the whole data file.
type File struct {
	Settings Settings `json:"settings"`
	chart.Log
}

// Store keeps the record in memory and in one JSON file, written atomically:
// a temporary file beside it, flushed, then renamed over the old one.
type Store struct {
	mu   sync.RWMutex
	path string
	file *File
}

func defaultFile() *File {
	return &File{Settings: Settings{Currency: chart.INR, WaitDays: chart.DefaultWaitDays}, Log: chart.Log{Entries: []chart.Entry{}}}
}

// OpenStore loads the data file, or starts empty if there is none. It refuses
// an empty or unreadable file rather than opening it as a new, empty record.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute, file: defaultFile()}
	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("the data file %s is empty: put your backup copy in its place, or delete the file to start a new record", absolute)
	}
	loaded := defaultFile()
	loaded.Entries = nil // so a file with no entries list is told apart from an empty one
	if err := json.Unmarshal(raw, loaded); err != nil {
		return nil, fmt.Errorf("the data file %s is not valid JSON, perhaps cut off: put your backup copy in its place (%w)", absolute, err)
	}
	if loaded.Entries == nil {
		return nil, fmt.Errorf("the data file %s has no entries list, so it is not this tool's file: put your backup copy in its place", absolute)
	}
	s.file = loaded
	return s, nil
}

// Path is the data file's location, shown in the interface.
func (s *Store) Path() string { return s.path }

// Read runs fn under a read lock. fn must not keep or change what it is given.
func (s *Store) Read(fn func(f *File)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.file)
}

// Write runs fn on a copy, saves the copy, and only then makes it current. If
// fn or the save fails, memory and disk both keep what they had.
func (s *Store) Write(fn func(f *File) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := json.Marshal(s.file)
	if err != nil {
		return fmt.Errorf("could not copy the record: %w", err)
	}
	next := defaultFile()
	if err := json.Unmarshal(raw, next); err != nil {
		return fmt.Errorf("could not copy the record: %w", err)
	}
	if err := fn(next); err != nil {
		return err
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.file = next
	return nil
}

func (s *Store) save(f *File) error {
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the record: %w", err)
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	// Patient health records: readable by the owner of the file and nobody else.
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", tmpName, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}
