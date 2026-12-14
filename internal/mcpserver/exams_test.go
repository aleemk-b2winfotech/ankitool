package mcpserver

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aleemkin/ankitool/internal/store"
)

// examSpec describes one seeded exam: the deck and result of each answer.
type examSpec struct {
	query    string
	finished bool
	answers  []answerSpec
}

type answerSpec struct {
	deck   string
	result store.Result
}

// seedExams writes exams to a fresh store, oldest first, one day apart.
func seedExams(t *testing.T, specs ...examSpec) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "exams.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	for i, sp := range specs {
		now := start.AddDate(0, 0, i)
		e, err := st.StartExam(ctx, sp.query, len(sp.answers), now)
		if err != nil {
			t.Fatal(err)
		}
		for j, a := range sp.answers {
			err := st.SaveAnswer(ctx, store.Answer{
				ExamID: e.ID, Position: j + 1, CardID: int64(100 + j), NoteID: int64(200 + j), Deck: a.deck,
				Question: "Question " + string(rune('A'+j)) + "\n" + strings.Repeat("long ", 60),
				Typed:    "typed " + string(a.result), Result: a.result, AnsweredAt: now,
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		if sp.finished {
			if err := st.FinishExam(ctx, e.ID, now.Add(time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
	}
	return st
}

func TestExamResults(t *testing.T) {
	st := seedExams(t,
		examSpec{query: "deck:Redis", finished: true, answers: []answerSpec{
			{"Redis", store.Correct}, {"Redis::AOF", store.Wrong}, {"Redis", store.Partial}, {"Redis", store.Skipped},
		}},
		examSpec{query: "deck:Go", finished: false, answers: []answerSpec{{"Go", store.Correct}}},
		examSpec{query: "deck:Redis OR deck:Go", finished: true, answers: []answerSpec{
			{"Go", store.Wrong}, {"Redis", store.Correct},
		}},
	)
	_, cs := newFake(t, st)

	t.Run("all", func(t *testing.T) {
		out := callOK[examResultsOutput](t, cs, "exam_results", nil)
		if len(out.Exams) != 3 {
			t.Fatalf("got %d exams; want 3", len(out.Exams))
		}
		if q := []string{out.Exams[0].Query, out.Exams[1].Query, out.Exams[2].Query}; q[0] != "deck:Redis OR deck:Go" || q[2] != "deck:Redis" {
			t.Errorf("exams not newest first: %v", q)
		}
		redis := out.Exams[2]
		if redis.Date != "2026-03-01T09:00:00Z" || !redis.Finished || redis.Graded != 3 || redis.Correct != 1 ||
			redis.Partial != 1 || redis.Wrong != 1 || redis.Skipped != 1 || redis.Score == nil || *redis.Score != 0.5 {
			t.Errorf("redis exam = %+v", redis)
		}
		if len(redis.Mistakes) != 2 {
			t.Fatalf("mistakes = %+v", redis.Mistakes)
		}
		m := redis.Mistakes[0]
		if m.Position != 2 || m.Result != "wrong" || m.Deck != "Redis::AOF" || m.Typed != "typed wrong" || m.CardID != 101 {
			t.Errorf("first mistake = %+v", m)
		}
		if !strings.HasPrefix(m.Question, "Question B long") || len([]rune(m.Question)) > previewLen {
			t.Errorf("question preview = %q", m.Question)
		}
		if out.Exams[1].Finished || out.Exams[1].Score == nil || *out.Exams[1].Score != 1 {
			t.Errorf("go exam = %+v", out.Exams[1])
		}
	})

	t.Run("last", func(t *testing.T) {
		out := callOK[examResultsOutput](t, cs, "exam_results", map[string]any{"last": 1})
		if len(out.Exams) != 1 || out.Exams[0].Query != "deck:Redis OR deck:Go" {
			t.Errorf("exams = %+v", out.Exams)
		}
	})

	t.Run("deck", func(t *testing.T) {
		out := callOK[examResultsOutput](t, cs, "exam_results", map[string]any{"deck": "Go"})
		if len(out.Exams) != 2 {
			t.Fatalf("got %d exams; want 2", len(out.Exams))
		}
		mixed := out.Exams[0]
		if mixed.Graded != 1 || mixed.Wrong != 1 || mixed.Score == nil || *mixed.Score != 0 || len(mixed.Mistakes) != 1 {
			t.Errorf("mixed exam counted other decks: %+v", mixed)
		}
		out = callOK[examResultsOutput](t, cs, "exam_results", map[string]any{"deck": "Redis", "last": 1})
		if len(out.Exams) != 1 || out.Exams[0].Correct != 1 || out.Exams[0].Wrong != 0 {
			t.Errorf("redis, last 1 = %+v", out.Exams)
		}
	})

	t.Run("limits", func(t *testing.T) {
		for _, last := range []int{-1, 51} {
			if got := callErr(t, cs, "exam_results", map[string]any{"last": last}); !strings.Contains(got, "between 1 and 50") {
				t.Errorf("last %d: error = %q", last, got)
			}
		}
	})
}

func TestExamResultsManyMistakes(t *testing.T) {
	answers := make([]answerSpec, maxMistakes+5)
	for i := range answers {
		answers[i] = answerSpec{"Redis", store.Wrong}
	}
	_, cs := newFake(t, seedExams(t, examSpec{query: "deck:Redis", answers: answers}))
	out := callOK[examResultsOutput](t, cs, "exam_results", nil)
	if e := out.Exams[0]; len(e.Mistakes) != maxMistakes || e.MoreMistakes != 5 || e.Wrong != maxMistakes+5 {
		t.Errorf("got %d mistakes, %d more, %d wrong", len(e.Mistakes), e.MoreMistakes, e.Wrong)
	}
}

type failingExams struct{}

func (failingExams) RecentExams(context.Context, int) ([]store.Exam, error) {
	return nil, errors.New("disk on fire")
}

func (failingExams) Answers(context.Context, store.AnswerFilter) ([]store.Answer, error) {
	return nil, errors.New("disk on fire")
}

func TestExamResultsEmptyAndErrors(t *testing.T) {
	tests := []struct {
		name    string
		exams   ExamSource
		wantErr string
	}{
		{name: "no exams", exams: seedExams(t)},
		{name: "no exam source", exams: nil},
		{name: "store fails", exams: failingExams{}, wantErr: "disk on fire"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, cs := newFake(t, tt.exams)
			for _, args := range []map[string]any{nil, {"deck": "Redis"}} {
				if tt.wantErr != "" {
					if got := callErr(t, cs, "exam_results", args); !strings.Contains(got, tt.wantErr) {
						t.Errorf("error = %q", got)
					}
					continue
				}
				out := callOK[examResultsOutput](t, cs, "exam_results", args)
				if out.Exams == nil || len(out.Exams) != 0 {
					t.Errorf("exams = %#v; want an empty list", out.Exams)
				}
			}
		})
	}
}
