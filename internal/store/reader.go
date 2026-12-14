package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"
)

// Reader reads an exam database that may not exist yet. It is how commands
// that only look at past exams (`ankitool report`, the MCP server) open the
// database, so they agree on what a missing one means:
//
//   - A database that does not exist reads as empty and is not created, so
//     reading leaves no files behind.
//   - The database is opened on first use, not by [NewReader]. Until it
//     exists, every call checks again, so an exam taken meanwhile shows up.
//
// A Reader is safe for concurrent use.
type Reader struct {
	path string

	mu sync.Mutex
	st *Store
}

// NewReader returns a Reader for the database at path. It does not touch
// the file system.
func NewReader(path string) *Reader { return &Reader{path: path} }

// open returns the store, or nil if the database does not exist yet.
func (r *Reader) open() (*Store, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.st != nil {
		return r.st, nil
	}
	if r.path != ":memory:" {
		if _, err := os.Stat(r.path); errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
	}
	st, err := Open(r.path)
	if err != nil {
		return nil, err
	}
	r.st = st
	return st, nil
}

// RecentExams is [Store.RecentExams]; a missing database has no exams.
func (r *Reader) RecentExams(ctx context.Context, limit int) ([]Exam, error) {
	st, err := r.open()
	if st == nil {
		return nil, err
	}
	return st.RecentExams(ctx, limit)
}

// Answers is [Store.Answers]; a missing database has no answers.
func (r *Reader) Answers(ctx context.Context, f AnswerFilter) ([]Answer, error) {
	st, err := r.open()
	if st == nil {
		return nil, err
	}
	return st.Answers(ctx, f)
}

// Exam is [Store.Exam]; in a missing database every exam is [ErrNotFound].
func (r *Reader) Exam(ctx context.Context, id int64) (Exam, error) {
	st, err := r.open()
	if err != nil {
		return Exam{}, err
	}
	if st == nil {
		return Exam{}, fmt.Errorf("store: exam %d: %w", id, ErrNotFound)
	}
	return st.Exam(ctx, id)
}

// Close closes the database if it was opened. Closing twice is harmless.
func (r *Reader) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.st == nil {
		return nil
	}
	err := r.st.Close()
	r.st = nil
	return err
}
