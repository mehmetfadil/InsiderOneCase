package provider

import (
	"errors"
	"io"
	"maps"
	"os"
	"strings"
	"sync"
)

// Store remembers the accepted idempotency keys in a file with one key per line.
type Store struct {
	mu       sync.Mutex
	file     *os.File
	size     int64
	accepted map[string]int
}

// OpenStore reads the keys that were accepted before. A last line without a
// line end comes from a write that was cut off before its key counted as
// accepted, so it is removed.
func OpenStore(path string) (*Store, error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	content, err := io.ReadAll(file)
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	s := &Store{file: file, accepted: map[string]int{}}
	for line := range strings.Lines(string(content)) {
		if key, complete := strings.CutSuffix(line, "\n"); complete {
			s.accepted[key]++
			s.size += int64(len(line))
		}
	}
	if err := file.Truncate(s.size); err != nil {
		return nil, errors.Join(err, file.Close())
	}
	return s, nil
}

// Accept saves the key and reports whether it is new. When it returns without
// an error, the key is on disk.
func (s *Store) Accept(key string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.accepted[key] > 0 {
		return false, nil
	}
	line := key + "\n"
	// Always at the end of the last complete line, so a failed write is overwritten.
	if _, err := s.file.WriteAt([]byte(line), s.size); err != nil {
		return false, errors.Join(err, s.file.Truncate(s.size))
	}
	if err := s.file.Sync(); err != nil {
		return false, errors.Join(err, s.file.Truncate(s.size))
	}
	s.size += int64(len(line))
	s.accepted[key]++
	return true, nil
}

// Known reports whether the key was accepted before.
func (s *Store) Known(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.accepted[key] > 0
}

// Accepted returns how often each key was accepted.
func (s *Store) Accepted() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.accepted)
}

// Close closes the file.
func (s *Store) Close() error { return s.file.Close() }
