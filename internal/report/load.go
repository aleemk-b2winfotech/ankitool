package report

import (
	"context"
	"fmt"
	"time"

	"github.com/aleemkin/ankitool/internal/store"
)

// DefaultLast is how many recent exams a report covers by default.
const DefaultLast = 10

// Source is what Load needs from the exam database. *store.Store
// implements it.
type Source interface {
	// RecentExams returns up to limit exams, newest first; limit <= 0 means all.
	RecentExams(ctx context.Context, limit int) ([]store.Exam, error)
	// Answers returns the answers matching f.
	Answers(ctx context.Context, f store.AnswerFilter) ([]store.Answer, error)
	// Exam returns one exam, or an error wrapping store.ErrNotFound.
	Exam(ctx context.Context, id int64) (store.Exam, error)
}

var _ Source = (*store.Store)(nil)

// Query selects the exams a report covers.
type Query struct {
	// Last is how many of the most recent exams to cover; zero or negative
	// means all of them. Ignored when ExamID is set.
	Last int
	// Deck limits the report to answers in this deck and its subdecks, and
	// to exams with at least one such answer. Empty means every deck.
	Deck string
	// ExamID selects the single-exam view: that exam only, with every
	// question listed in Report.Questions. Zero means the summary view.
	ExamID int64
	// Options tune the analysis. A zero Now is replaced by the current time,
	// to the second.
	Options Options
}

// Load reads the exams and answers q selects from src and builds a report.
// For an unknown ExamID the error wraps store.ErrNotFound.
func Load(ctx context.Context, src Source, q Query) (Report, error) {
	opts := q.Options
	if opts.Now.IsZero() {
		opts.Now = time.Now().Truncate(time.Second)
	}
	var (
		exams   []store.Exam
		answers []store.Answer
		err     error
	)
	switch {
	case q.ExamID != 0:
		exams, answers, err = loadExam(ctx, src, q.ExamID, q.Deck)
		opts.Questions = true
	case q.Deck != "":
		exams, answers, err = loadDeck(ctx, src, q.Deck, q.Last)
	default:
		exams, answers, err = loadRecent(ctx, src, q.Last)
	}
	if err != nil {
		return Report{}, fmt.Errorf("report: %w", err)
	}

	r := Build(exams, answers, opts)
	r.Filter = Filter{Last: max(q.Last, 0), Deck: q.Deck, ExamID: q.ExamID}
	if q.ExamID != 0 {
		r.Filter.Last = 0
	}
	return r, nil
}

func loadExam(ctx context.Context, src Source, id int64, deck string) ([]store.Exam, []store.Answer, error) {
	e, err := src.Exam(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	answers, err := src.Answers(ctx, store.AnswerFilter{ExamIDs: []int64{e.ID}, Deck: deck})
	if err != nil {
		return nil, nil, err
	}
	return []store.Exam{e}, answers, nil
}

// loadDeck returns the most recent last exams with answers in deck. Which
// exams touched the deck is only known from the answers, so it reads them
// all first.
func loadDeck(ctx context.Context, src Source, deck string, last int) ([]store.Exam, []store.Answer, error) {
	all, err := src.RecentExams(ctx, 0)
	if err != nil {
		return nil, nil, err
	}
	answers, err := src.Answers(ctx, store.AnswerFilter{Deck: deck})
	if err != nil {
		return nil, nil, err
	}
	return examsWithAnswers(all, answers, last), answers, nil
}

func loadRecent(ctx context.Context, src Source, last int) ([]store.Exam, []store.Answer, error) {
	exams, err := src.RecentExams(ctx, last)
	if err != nil || len(exams) == 0 {
		return nil, nil, err
	}
	ids := make([]int64, len(exams))
	for i, e := range exams {
		ids[i] = e.ID
	}
	answers, err := src.Answers(ctx, store.AnswerFilter{ExamIDs: ids})
	if err != nil {
		return nil, nil, err
	}
	return exams, answers, nil
}

// examsWithAnswers keeps the exams (newest first, as given) that have at
// least one of answers, at most last of them; last <= 0 means no limit.
func examsWithAnswers(exams []store.Exam, answers []store.Answer, last int) []store.Exam {
	has := make(map[int64]bool)
	for _, a := range answers {
		has[a.ExamID] = true
	}
	var out []store.Exam
	for _, e := range exams {
		if last > 0 && len(out) == last {
			break
		}
		if has[e.ID] {
			out = append(out, e)
		}
	}
	return out
}
