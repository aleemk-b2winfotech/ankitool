package exam

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/aleemkin/ankitool/internal/store"
)

// Session errors.
var (
	// ErrNoQuestions means the selection has no questions to ask.
	ErrNoQuestions = errors.New("exam: no questions to ask")
	// ErrNotStarted means Start has not been called.
	ErrNotStarted = errors.New("exam: session not started")
	// ErrDone means the exam is over: every question was answered or the
	// time ran out.
	ErrDone = errors.New("exam: session is over")
	// ErrTimeUp means the time limit passed before the answer was given.
	// The answer is not saved and the exam is finished.
	ErrTimeUp = errors.New("exam: time is up")
)

// Session runs one exam: it hands out questions in order, records each graded
// answer immediately, and keeps time against an optional limit.
//
// The exam is recorded as started by Start, and as finished only when every
// question has been answered or the time ran out. An exam abandoned half way
// stays unfinished, with the answers given so far saved.
//
// A Session is not safe for concurrent use.
type Session struct {
	rec   Recorder
	now   func() time.Time
	sel   Selection
	limit time.Duration

	exam      store.Exam
	started   bool
	finished  bool
	timedOut  bool
	startedAt time.Time
	endedAt   time.Time
	shownAt   time.Time
	results   []store.Result
}

// NewSession prepares an exam over sel's questions. limit is the time
// allowed for the whole exam; zero or less means no limit. now is the clock
// (pass time.Now in production).
func NewSession(rec Recorder, sel Selection, limit time.Duration, now func() time.Time) *Session {
	return &Session{rec: rec, sel: sel, limit: max(limit, 0), now: now}
}

// Start records the exam in the database and starts the clock on the first
// question. Calling it again does nothing.
func (s *Session) Start(ctx context.Context) error {
	if s.started {
		return nil
	}
	if len(s.sel.Questions) == 0 {
		return ErrNoQuestions
	}
	now := s.now()
	e, err := s.rec.StartExam(ctx, s.sel.Query, s.sel.Requested, now)
	if err != nil {
		return fmt.Errorf("start exam: %w", err)
	}
	s.exam, s.started, s.startedAt, s.shownAt = e, true, now, now
	return nil
}

// ExamID is the exam's ID in the database, or 0 before Start.
func (s *Session) ExamID() int64 { return s.exam.ID }

// Len is the number of questions in the exam.
func (s *Session) Len() int { return len(s.sel.Questions) }

// Position is the 1-based position of the current question. After the last
// question it is Len()+1.
func (s *Session) Position() int { return len(s.results) + 1 }

// Current returns the question being asked. ok is false before Start and
// once the exam is over.
func (s *Session) Current() (q Question, ok bool) {
	if !s.started || s.finished {
		return Question{}, false
	}
	return s.sel.Questions[len(s.results)], true
}

// Answer grades the current question, saves the answer and moves on. typed
// is what the user wrote; r is how they graded it (store.Skipped for a
// skipped question). After the last question the exam is finished.
//
// If the time limit has passed, the answer is not saved, the exam is
// finished, and ErrTimeUp is returned. If saving fails, the session stays on
// the same question so the answer can be given again.
func (s *Session) Answer(ctx context.Context, typed string, r store.Result) error {
	switch {
	case !s.started:
		return ErrNotStarted
	case s.finished:
		return ErrDone
	case !r.Valid():
		return fmt.Errorf("exam: invalid result %q", r)
	case s.TimeUp():
		if err := s.Expire(ctx); err != nil {
			return err
		}
		return ErrTimeUp
	}
	now := s.now()
	q := s.sel.Questions[len(s.results)]
	a := store.Answer{
		ExamID:        s.exam.ID,
		Position:      s.Position(),
		CardID:        q.CardID,
		NoteID:        q.NoteID,
		Deck:          q.Deck,
		Tags:          slices.Clone(q.Tags),
		Question:      q.Question,
		CorrectAnswer: q.Answer,
		Typed:         typed,
		Result:        r,
		Duration:      now.Sub(s.shownAt),
		AnsweredAt:    now,
		CardInterval:  q.Interval,
		CardReps:      q.Reps,
		CardLapses:    q.Lapses,
	}
	if err := s.rec.SaveAnswer(ctx, a); err != nil {
		return fmt.Errorf("save answer %d: %w", a.Position, err)
	}
	s.results = append(s.results, r)
	s.shownAt = now
	if len(s.results) == len(s.sel.Questions) {
		return s.finish(ctx, now)
	}
	return nil
}

// Expire ends the exam because the time ran out, and records it as
// finished. It does nothing if the exam has not started or is already over.
func (s *Session) Expire(ctx context.Context) error {
	if !s.started || s.finished {
		return nil
	}
	s.timedOut = true
	return s.finish(ctx, s.now())
}

func (s *Session) finish(ctx context.Context, now time.Time) error {
	s.finished, s.endedAt = true, now
	if err := s.rec.FinishExam(ctx, s.exam.ID, now); err != nil {
		return fmt.Errorf("finish exam: %w", err)
	}
	return nil
}

// Done reports whether the exam is over.
func (s *Session) Done() bool { return s.finished }

// Elapsed is the time since Start, frozen once the exam is over.
func (s *Session) Elapsed() time.Duration {
	switch {
	case !s.started:
		return 0
	case s.finished:
		return s.endedAt.Sub(s.startedAt)
	}
	return s.now().Sub(s.startedAt)
}

// Remaining is the time left. ok is false when there is no time limit.
func (s *Session) Remaining() (left time.Duration, ok bool) {
	if s.limit == 0 {
		return 0, false
	}
	return max(s.limit-s.Elapsed(), 0), true
}

// TimeUp reports whether a running exam has used up its time limit.
func (s *Session) TimeUp() bool {
	return s.limit > 0 && s.started && !s.finished && s.Elapsed() >= s.limit
}

// WeakNotes returns the notes of questions graded wrong or partial, without
// duplicates, in exam order.
func (s *Session) WeakNotes() []int64 {
	var ids []int64
	for i, r := range s.results {
		if r != store.Wrong && r != store.Partial {
			continue
		}
		if id := s.sel.Questions[i].NoteID; !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// Summary describes the exam so far.
func (s *Session) Summary() Summary {
	sum := Summary{
		ExamID:       s.exam.ID,
		Query:        s.sel.Query,
		Questions:    len(s.sel.Questions),
		Answered:     len(s.results),
		Elapsed:      s.Elapsed(),
		Finished:     s.finished,
		TimedOut:     s.timedOut,
		SkippedCards: maps.Clone(s.sel.Skipped),
	}
	for _, r := range s.results {
		switch r {
		case store.Correct:
			sum.Correct++
		case store.Partial:
			sum.Partial++
		case store.Wrong:
			sum.Wrong++
		case store.Skipped:
			sum.Skipped++
		}
	}
	return sum
}

// Summary is the outcome of an exam.
type Summary struct {
	ExamID int64
	Query  string
	// Questions is how many questions the exam had.
	Questions int
	// Answered counts questions graded or skipped.
	Answered int
	Correct  int
	Partial  int
	Wrong    int
	// Skipped counts questions skipped during the exam.
	Skipped int
	Elapsed time.Duration
	// Finished is true when every question was answered or the time ran out.
	Finished bool
	// TimedOut is true when the time limit ended the exam.
	TimedOut bool
	// SkippedCards counts cards left out of the exam because a terminal
	// cannot show them, by reason (see Selection.Skipped).
	SkippedCards map[string]int
}

// Graded is the number of questions graded correct, partial or wrong.
func (s Summary) Graded() int { return s.Correct + s.Partial + s.Wrong }

// Score is (correct + 0.5·partial) / graded, between 0 and 1. Skipped
// questions do not count. ok is false when nothing was graded.
func (s Summary) Score() (score float64, ok bool) {
	g := s.Graded()
	if g == 0 {
		return 0, false
	}
	return (float64(s.Correct) + 0.5*float64(s.Partial)) / float64(g), true
}
