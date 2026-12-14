package store_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/aleemkin/ankitool/internal/store"
)

func open(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "sub", "exams.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestExamLifecycle(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	t0 := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)

	e, err := s.StartExam(ctx, "deck:Redis", 2, t0)
	if err != nil {
		t.Fatal(err)
	}
	a := store.Answer{
		ExamID: e.ID, Position: 1, CardID: 11, NoteID: 10, Deck: "Redis::AOF", Tags: []string{"redis", "persistence"},
		Question: "What is AOF?", CorrectAnswer: "Append-only file", Typed: "append only file",
		Result: store.Correct, Duration: 42 * time.Second, AnsweredAt: t0.Add(time.Minute),
		CardInterval: 30, CardReps: 5, CardLapses: 1,
	}
	if err := s.SaveAnswer(ctx, a); err != nil {
		t.Fatal(err)
	}

	got, err := s.Exam(ctx, e.ID)
	if err != nil || got.Finished() {
		t.Fatalf("Exam() = %+v, %v; want unfinished", got, err)
	}
	if err := s.FinishExam(ctx, e.ID, t0.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.Exam(ctx, e.ID); !got.Finished() {
		t.Fatal("exam not finished after FinishExam")
	}

	answers, err := s.Answers(ctx, store.AnswerFilter{Deck: "Redis"})
	if err != nil || len(answers) != 1 {
		t.Fatalf("Answers(deck Redis) = %d answers, %v; want 1 (subdeck match)", len(answers), err)
	}
	b := answers[0]
	if b.Typed != a.Typed || b.Duration != a.Duration || !b.AnsweredAt.Equal(a.AnsweredAt) || len(b.Tags) != 2 {
		t.Errorf("round trip mismatch:\n got %+v\nwant %+v", b, a)
	}
}

func TestDeckFilterIsExact(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	e, _ := s.StartExam(ctx, "q", 2, time.Now())
	for i, deck := range []string{"Redis", "Redis2", "Redis::Sub"} {
		_ = s.SaveAnswer(ctx, store.Answer{ExamID: e.ID, Position: i + 1, Deck: deck, Result: store.Wrong, AnsweredAt: time.Now()})
	}
	got, _ := s.Answers(ctx, store.AnswerFilter{Deck: "Redis"})
	if len(got) != 2 {
		t.Fatalf("got %d answers; want 2 (Redis and Redis::Sub, not Redis2)", len(got))
	}
}

func TestRejectsInvalidResult(t *testing.T) {
	s := open(t)
	e, _ := s.StartExam(context.Background(), "q", 1, time.Now())
	err := s.SaveAnswer(context.Background(), store.Answer{ExamID: e.ID, Position: 1, Result: "maybe"})
	if err == nil {
		t.Fatal("SaveAnswer accepted an invalid result")
	}
}

func TestRecentExamsNewestFirst(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	t0 := time.Now()
	for i := range 3 {
		_, _ = s.StartExam(ctx, "q", 1, t0.Add(time.Duration(i)*time.Hour))
	}
	got, err := s.RecentExams(ctx, 2)
	if err != nil || len(got) != 2 || !got[0].StartedAt.After(got[1].StartedAt) {
		t.Fatalf("RecentExams(2) = %+v, %v", got, err)
	}
}

func TestMissingExam(t *testing.T) {
	s := open(t)
	if _, err := s.Exam(context.Background(), 99); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("err = %v; want ErrNotFound", err)
	}
}

func TestReopenKeepsData(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "exams.db")
	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = s.StartExam(ctx, "q", 1, time.Now())
	_ = s.Close()

	s, err = store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, _ := s.RecentExams(ctx, 0); len(got) != 1 {
		t.Fatalf("after reopen: %d exams; want 1", len(got))
	}
}
