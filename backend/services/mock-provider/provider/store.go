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
	saving sync.Mutex // held while a batch is written, always taken before mu
	file   *os.File
	size   int64 // of the complete lines, guarded by saving

	mu       sync.Mutex // never held during a write
	accepted map[string]int
	pending  map[string]*batch // the batch of each key that is not on disk yet
	next     *batch            // takes new keys until its write starts
}

// batch is a group of keys that share one write and one sync, because a sync for
// each key is slower than the keys arrive.
type batch struct {
	save sync.Once
	keys []string
	err  error // set by save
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
	s := &Store{file: file, accepted: map[string]int{}, pending: map[string]*batch{}, next: &batch{}}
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
	if s.accepted[key] > 0 {
		s.mu.Unlock()
		return false, nil
	}
	b, isPending := s.pending[key]
	if !isPending {
		b = s.next
		b.keys = append(b.keys, key)
		s.pending[key] = b
	}
	s.mu.Unlock()

	// The first caller saves the batch, the others wait until it is done.
	b.save.Do(func() { s.save(b) })
	return !isPending && b.err == nil, b.err
}

// save writes the batch. While it waits for the batch before, more keys can join.
func (s *Store) save(b *batch) {
	s.saving.Lock()
	defer s.saving.Unlock()
	s.mu.Lock()
	s.next = &batch{}
	s.mu.Unlock()

	b.err = s.write(strings.Join(b.keys, "\n") + "\n")

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, key := range b.keys {
		delete(s.pending, key)
		if b.err == nil {
			s.accepted[key]++
		}
	}
}

// write adds complete lines to the file and syncs it.
func (s *Store) write(lines string) error {
	// Always at the end of the last complete line, so a failed write is overwritten.
	_, err := s.file.WriteAt([]byte(lines), s.size)
	if err == nil {
		err = s.file.Sync()
	}
	if err != nil {
		return errors.Join(err, s.file.Truncate(s.size))
	}
	s.size += int64(len(lines))
	return nil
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
