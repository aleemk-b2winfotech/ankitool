package report

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aleemkin/ankitool/internal/store"
)

// fakeSource serves the fixture the way *store.Store would.
type fakeSource struct {
	exams   []store.Exam
	answers []store.Answer
	err     error
	filters []store.AnswerFilter
}

func newFakeSource() *fakeSource {
	exams, answers := fixture()
	return &fakeSource{exams: exams, answers: answers}
}

func (f *fakeSource) RecentExams(_ context.Context, limit int) ([]store.Exam, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := slices.Clone(f.exams)
	slices.Reverse(out) // the fixture is oldest first
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeSource) Answers(_ context.Context, flt store.AnswerFilter) ([]store.Answer, error) {
	f.filters = append(f.filters, flt)
	var out []store.Answer
	for _, a := range f.answers {
		if len(flt.ExamIDs) > 0 && !slices.Contains(flt.ExamIDs, a.ExamID) {
			continue
		}
		if flt.Deck != "" && a.Deck != flt.Deck && !strings.HasPrefix(a.Deck, flt.Deck+"::") {
			continue
		}
		out = append(out, a)
	}
	return out, nil
}

func (f *fakeSource) Exam(_ context.Context, id int64) (store.Exam, error) {
	for _, e := range f.exams {
		if e.ID == id {
			return e, nil
		}
	}
	return store.Exam{}, fmt.Errorf("store: exam %d: %w", id, store.ErrNotFound)
}

func examIDs(r Report) []int64 {
	var ids []int64
	for _, e := range r.Exams {
		ids = append(ids, e.ID)
	}
	return ids
}

func TestLoad(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	tests := []struct {
		name      string
		q         Query
		wantExams []int64
		answers   int
		questions int
		filter    Filter
	}{
		{"all", Query{}, []int64{4, 3, 2, 1}, 9, 0, Filter{}},
		{"last 2", Query{Last: 2}, []int64{4, 3}, 1, 0, Filter{Last: 2}},
		{"negative last means all", Query{Last: -1}, []int64{4, 3, 2, 1}, 9, 0, Filter{}},
		{"deck drops exams without answers in it", Query{Deck: "Redis"}, []int64{2, 1}, 7, 0, Filter{Deck: "Redis"}},
		{"deck and last", Query{Deck: "Redis", Last: 1}, []int64{2}, 4, 0, Filter{Deck: "Redis", Last: 1}},
		{"subdeck", Query{Deck: "Redis::AOF"}, []int64{2, 1}, 4, 0, Filter{Deck: "Redis::AOF"}},
		{"deck prefix is not a parent", Query{Deck: "Red"}, nil, 0, 0, Filter{Deck: "Red"}},
		{"exam", Query{ExamID: 1, Last: 5}, []int64{1}, 4, 4, Filter{ExamID: 1}},
		{"exam and deck", Query{ExamID: 1, Deck: "Docker"}, []int64{1}, 1, 1, Filter{ExamID: 1, Deck: "Docker"}},
		{"exam without answers", Query{ExamID: 4}, []int64{4}, 0, 0, Filter{ExamID: 4}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.q.Options = Options{Now: now, Location: time.UTC}
			r, err := Load(context.Background(), newFakeSource(), tt.q)
			if err != nil {
				t.Fatal(err)
			}
			if got := examIDs(r); !reflect.DeepEqual(got, tt.wantExams) {
				t.Errorf("exams = %v; want %v", got, tt.wantExams)
			}
			if r.Totals.Answers != tt.answers {
				t.Errorf("answers = %d; want %d", r.Totals.Answers, tt.answers)
			}
			if len(r.Questions) != tt.questions {
				t.Errorf("questions = %d; want %d", len(r.Questions), tt.questions)
			}
			if r.Filter != tt.filter {
				t.Errorf("filter = %+v; want %+v", r.Filter, tt.filter)
			}
			if !r.GeneratedAt.Equal(now) {
				t.Errorf("generated_at = %v; want %v", r.GeneratedAt, now)
			}
		})
	}
}

func TestLoadSetsNow(t *testing.T) {
	r, err := Load(context.Background(), newFakeSource(), Query{})
	if err != nil {
		t.Fatal(err)
	}
	if r.GeneratedAt.IsZero() {
		t.Error("GeneratedAt not set")
	}
}

func TestLoadQueriesOnlyWhatItNeeds(t *testing.T) {
	src := newFakeSource()
	if _, err := Load(context.Background(), src, Query{Last: 2}); err != nil {
		t.Fatal(err)
	}
	want := []store.AnswerFilter{{ExamIDs: []int64{4, 3}}}
	if !reflect.DeepEqual(src.filters, want) {
		t.Errorf("answer filters = %+v; want %+v", src.filters, want)
	}

	src = &fakeSource{}
	if _, err := Load(context.Background(), src, Query{}); err != nil {
		t.Fatal(err)
	}
	if len(src.filters) != 0 {
		t.Errorf("queried answers of an empty database: %+v", src.filters)
	}
}

func TestLoadErrors(t *testing.T) {
	_, err := Load(context.Background(), newFakeSource(), Query{ExamID: 42})
	if !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown exam: err = %v; want store.ErrNotFound", err)
	}

	boom := errors.New("disk on fire")
	for _, q := range []Query{{}, {Deck: "Redis"}} {
		src := newFakeSource()
		src.err = boom
		if _, err := Load(context.Background(), src, q); !errors.Is(err, boom) || !strings.HasPrefix(err.Error(), "report: ") {
			t.Errorf("Load(%+v) err = %v; want wrapped %v", q, err, boom)
		}
	}
}

func TestStoreIsASource(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	e, err := s.StartExam(ctx, "deck:Redis", 1, t0)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveAnswer(ctx, store.Answer{ExamID: e.ID, Position: 1, CardID: 1, NoteID: 2, Deck: "Redis::AOF",
		Question: "q", Result: store.Wrong, CardInterval: 30, AnsweredAt: t0}); err != nil {
		t.Fatal(err)
	}
	r, err := Load(ctx, s, Query{Deck: "Redis"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Totals.Answers != 1 || len(r.KnownButMissed) != 1 {
		t.Errorf("report from store = %+v", r)
	}
}
