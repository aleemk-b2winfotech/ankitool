package store_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aleemkin/ankitool/internal/store"
)

func TestReader(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sub", "exams.db")
	r := store.NewReader(path)
	t.Cleanup(func() { _ = r.Close() })

	exams, err := r.RecentExams(ctx, 5)
	if err != nil || len(exams) != 0 {
		t.Fatalf("missing database: %v, %v; want no exams", exams, err)
	}
	if answers, err := r.Answers(ctx, store.AnswerFilter{}); err != nil || len(answers) != 0 {
		t.Fatalf("missing database: %v, %v; want no answers", answers, err)
	}
	if _, err := r.Exam(ctx, 1); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing database: Exam(1) error %v; want ErrNotFound", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("database was created: %v", err)
	}

	// An exam taken while the reader is open shows up on the next call.
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	e, err := st.StartExam(ctx, "deck:Redis", 3, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	exams, err = r.RecentExams(ctx, 5)
	if err != nil || len(exams) != 1 || exams[0].Query != "deck:Redis" {
		t.Fatalf("got %v, %v; want the new exam", exams, err)
	}
	if got, err := r.Exam(ctx, e.ID); err != nil || got.ID != e.ID {
		t.Fatalf("Exam(%d) = %v, %v; want the new exam", e.ID, got, err)
	}

	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
}

func TestReaderMemory(t *testing.T) {
	r := store.NewReader(":memory:")
	t.Cleanup(func() { _ = r.Close() })
	exams, err := r.RecentExams(context.Background(), 0)
	if err != nil || len(exams) != 0 {
		t.Fatalf("got %v, %v; want an empty in-memory database", exams, err)
	}
}
