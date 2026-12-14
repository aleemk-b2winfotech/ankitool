package exam

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/aleemkin/ankitool/internal/store"
)

// fakeClock is a manually advanced clock.
type fakeClock struct{ t time.Time }

func newClock() *fakeClock { return &fakeClock{t: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)} }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func openStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func testSelection() Selection {
	return Selection{
		Query:     `deck:"Redis"`,
		Requested: 5,
		Matched:   4,
		Inspected: 4,
		Skipped:   map[string]int{"cloze": 1},
		Questions: []Question{
			{CardID: 11, NoteID: 1, Deck: "Redis", Tags: []string{"aof"}, Question: "What is AOF?", Answer: "Append-only file", Interval: 30, Reps: 7, Lapses: 1},
			{CardID: 12, NoteID: 2, Deck: "Redis::Cluster", Question: "Hash slots?", Answer: "16384"},
			{CardID: 13, NoteID: 2, Deck: "Redis::Cluster", Question: "Reversed", Answer: "16384 slots"},
		},
	}
}

func TestSessionFullRun(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	clk := newClock()
	s := NewSession(st, testSelection(), 0, clk.now)

	if _, ok := s.Current(); ok {
		t.Fatal("Current before Start returned a question")
	}
	if err := s.Answer(ctx, "x", store.Correct); !errors.Is(err, ErrNotStarted) {
		t.Fatalf("Answer before Start: %v", err)
	}
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Start(ctx); err != nil { // idempotent
		t.Fatal(err)
	}
	e, err := st.Exam(ctx, s.ExamID())
	if err != nil {
		t.Fatal(err)
	}
	if e.Query != `deck:"Redis"` || e.Requested != 5 || e.Finished() || !e.StartedAt.Equal(clk.t) {
		t.Fatalf("started exam = %+v", e)
	}

	steps := []struct {
		wait  time.Duration
		typed string
		res   store.Result
	}{
		{40 * time.Second, "a log of writes", store.Correct},
		{25 * time.Second, "16k", store.Partial},
		{5 * time.Second, "", store.Skipped},
	}
	for i, step := range steps {
		q, ok := s.Current()
		if !ok || q.CardID != int64(11+i) || s.Position() != i+1 {
			t.Fatalf("step %d: current = %+v, %v, position %d", i, q, ok, s.Position())
		}
		clk.advance(step.wait)
		if err := s.Answer(ctx, step.typed, step.res); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
	if !s.Done() {
		t.Fatal("not done after the last question")
	}
	if err := s.Answer(ctx, "late", store.Correct); !errors.Is(err, ErrDone) {
		t.Fatalf("Answer after the end: %v", err)
	}

	e, _ = st.Exam(ctx, s.ExamID())
	if !e.Finished() || !e.FinishedAt.Equal(clk.t) {
		t.Fatalf("exam not finished at the end: %+v", e)
	}
	answers, err := st.Answers(ctx, store.AnswerFilter{ExamIDs: []int64{s.ExamID()}})
	if err != nil {
		t.Fatal(err)
	}
	if len(answers) != 3 {
		t.Fatalf("saved %d answers; want 3", len(answers))
	}
	a := answers[0]
	if a.Position != 1 || a.CardID != 11 || a.NoteID != 1 || a.Deck != "Redis" || !slices.Equal(a.Tags, []string{"aof"}) ||
		a.Question != "What is AOF?" || a.CorrectAnswer != "Append-only file" || a.Typed != "a log of writes" ||
		a.Result != store.Correct || a.Duration != 40*time.Second || a.CardInterval != 30 || a.CardReps != 7 || a.CardLapses != 1 {
		t.Fatalf("first answer = %+v", a)
	}
	if answers[1].Duration != 25*time.Second || answers[1].Result != store.Partial || answers[2].Result != store.Skipped {
		t.Fatalf("later answers = %+v", answers[1:])
	}

	sum := s.Summary()
	if sum.Correct != 1 || sum.Partial != 1 || sum.Skipped != 1 || sum.Wrong != 0 || sum.Answered != 3 ||
		sum.Questions != 3 || !sum.Finished || sum.TimedOut || sum.Elapsed != 70*time.Second || sum.SkippedCards["cloze"] != 1 {
		t.Fatalf("summary = %+v", sum)
	}
	if score, ok := sum.Score(); !ok || score != 0.75 {
		t.Fatalf("score = %v, %v; want 0.75", score, ok)
	}
	clk.advance(time.Hour)
	if s.Elapsed() != 70*time.Second {
		t.Fatalf("elapsed kept running after the end: %v", s.Elapsed())
	}
}

func TestSessionQuitEarlyLeavesExamUnfinished(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	clk := newClock()
	s := NewSession(st, testSelection(), 0, clk.now)
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Answer(ctx, "wrong guess", store.Wrong); err != nil {
		t.Fatal(err)
	}
	// The user quits here: nothing else is called.
	e, _ := st.Exam(ctx, s.ExamID())
	if e.Finished() {
		t.Fatal("exam finished although the user quit early")
	}
	answers, _ := st.Answers(ctx, store.AnswerFilter{ExamIDs: []int64{s.ExamID()}})
	if len(answers) != 1 || answers[0].Result != store.Wrong {
		t.Fatalf("answers = %+v", answers)
	}
}

func TestSessionTimeLimit(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	clk := newClock()
	s := NewSession(st, testSelection(), time.Minute, clk.now)

	if left, ok := s.Remaining(); !ok || left != time.Minute {
		t.Fatalf("remaining before start = %v, %v", left, ok)
	}
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	clk.advance(50 * time.Second)
	if s.TimeUp() {
		t.Fatal("time up too early")
	}
	if err := s.Answer(ctx, "in time", store.Correct); err != nil {
		t.Fatal(err)
	}
	clk.advance(15 * time.Second)
	if !s.TimeUp() {
		t.Fatal("time not up after 65s of a 1m exam")
	}
	if left, _ := s.Remaining(); left != 0 {
		t.Fatalf("remaining = %v; want 0", left)
	}
	if err := s.Answer(ctx, "too late", store.Correct); !errors.Is(err, ErrTimeUp) {
		t.Fatalf("late answer: err = %v; want ErrTimeUp", err)
	}
	if !s.Done() || s.TimeUp() {
		t.Fatal("exam not over after the time ran out")
	}
	if err := s.Expire(ctx); err != nil { // no-op once over
		t.Fatal(err)
	}

	e, _ := st.Exam(ctx, s.ExamID())
	if !e.Finished() {
		t.Fatal("timed-out exam not recorded as finished")
	}
	answers, _ := st.Answers(ctx, store.AnswerFilter{ExamIDs: []int64{s.ExamID()}})
	if len(answers) != 1 {
		t.Fatalf("saved %d answers; want only the one given in time", len(answers))
	}
	sum := s.Summary()
	if !sum.TimedOut || !sum.Finished || sum.Answered != 1 || sum.Elapsed != 65*time.Second {
		t.Fatalf("summary = %+v", sum)
	}
}

func TestSessionNoQuestions(t *testing.T) {
	s := NewSession(openStore(t), Selection{Query: "deck:Empty"}, 0, newClock().now)
	if err := s.Start(context.Background()); !errors.Is(err, ErrNoQuestions) {
		t.Fatalf("Start = %v; want ErrNoQuestions", err)
	}
}

func TestSessionInvalidResult(t *testing.T) {
	ctx := context.Background()
	s := NewSession(openStore(t), testSelection(), 0, newClock().now)
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Answer(ctx, "x", store.Result("great")); err == nil {
		t.Fatal("invalid result accepted")
	}
	if s.Position() != 1 {
		t.Fatalf("position moved to %d after an invalid result", s.Position())
	}
}

// failingRecorder fails SaveAnswer until healed.
type failingRecorder struct {
	*store.Store
	fail bool
}

func (r *failingRecorder) SaveAnswer(ctx context.Context, a store.Answer) error {
	if r.fail {
		return errors.New("disk full")
	}
	return r.Store.SaveAnswer(ctx, a)
}

func TestSessionSaveFailureKeepsQuestion(t *testing.T) {
	ctx := context.Background()
	rec := &failingRecorder{Store: openStore(t), fail: true}
	s := NewSession(rec, testSelection(), 0, newClock().now)
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Answer(ctx, "x", store.Correct); err == nil {
		t.Fatal("save failure not reported")
	}
	if q, _ := s.Current(); q.CardID != 11 || s.Position() != 1 {
		t.Fatalf("moved on after a failed save: %+v", q)
	}
	rec.fail = false
	if err := s.Answer(ctx, "x", store.Correct); err != nil {
		t.Fatal(err)
	}
	if s.Position() != 2 {
		t.Fatalf("position = %d; want 2", s.Position())
	}
}

func TestSessionWeakNotes(t *testing.T) {
	ctx := context.Background()
	sel := testSelection()
	sel.Questions = append(sel.Questions, Question{CardID: 14, NoteID: 4, Question: "q4", Answer: "a4"})
	s := NewSession(openStore(t), sel, 0, newClock().now)
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	for _, r := range []store.Result{store.Correct, store.Wrong, store.Partial, store.Skipped} {
		if err := s.Answer(ctx, "", r); err != nil {
			t.Fatal(err)
		}
	}
	// Questions 2 and 3 share note 2; it must appear once.
	if got := s.WeakNotes(); !slices.Equal(got, []int64{2}) {
		t.Fatalf("WeakNotes = %v; want [2]", got)
	}
}

func TestSummaryScore(t *testing.T) {
	tests := []struct {
		name string
		sum  Summary
		want float64
		ok   bool
	}{
		{"nothing graded", Summary{Skipped: 3}, 0, false},
		{"all correct", Summary{Correct: 4}, 1, true},
		{"all wrong", Summary{Wrong: 2}, 0, true},
		{"partial counts half", Summary{Partial: 2}, 0.5, true},
		{"skipped excluded", Summary{Correct: 1, Partial: 1, Wrong: 2, Skipped: 10}, 0.375, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := tt.sum.Score()
			if got != tt.want || ok != tt.ok {
				t.Fatalf("Score() = %v, %v; want %v, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}
