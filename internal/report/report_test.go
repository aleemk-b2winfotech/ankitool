package report

import (
	"encoding/json"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aleemkin/ankitool/internal/store"
)

var t0 = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// fixture is a small exam history:
//
//	exam 1 (finished):   AOF correct, AOF wrong (mature), Basics partial, Docker skipped
//	exam 2 (finished):   AOF wrong (mature), Basics partial, AOF correct, Basics correct
//	exam 3 (unfinished): Docker skipped
//	exam 4 (unfinished): no answers
func fixture() ([]store.Exam, []store.Answer) {
	exams := []store.Exam{
		{ID: 1, StartedAt: t0, FinishedAt: t0.Add(10 * time.Minute), Query: "deck:Redis", Requested: 4},
		{ID: 2, StartedAt: t0.Add(48 * time.Hour), FinishedAt: t0.Add(48*time.Hour + 5*time.Minute), Query: "deck:Redis is:due", Requested: 4},
		{ID: 3, StartedAt: t0.Add(96 * time.Hour), Query: "deck:Docker", Requested: 10},
		{ID: 4, StartedAt: t0.Add(120 * time.Hour), Query: "deck:Empty", Requested: 5},
	}
	ans := func(exam int64, pos int, card int64, deck string, tags []string, res store.Result, secs, ivl int) store.Answer {
		return store.Answer{
			ExamID: exam, Position: pos, CardID: card, NoteID: card * 10, Deck: deck, Tags: tags,
			Question:      "Question about card " + string(rune('A'+card-101)),
			CorrectAnswer: "Answer " + string(rune('A'+card-101)),
			Typed:         "typed",
			Result:        res, Duration: time.Duration(secs) * time.Second,
			AnsweredAt:   exams[exam-1].StartedAt.Add(time.Duration(pos) * time.Minute),
			CardInterval: ivl, CardReps: 3, CardLapses: 1,
		}
	}
	pers := []string{"redis", "persistence"}
	answers := []store.Answer{
		ans(1, 1, 101, "Redis::AOF", pers, store.Correct, 30, 30),
		ans(1, 2, 102, "Redis::AOF", pers, store.Wrong, 90, 45),
		ans(1, 3, 103, "Redis::Basics", []string{"redis"}, store.Partial, 20, 5),
		ans(1, 4, 104, "Docker", nil, store.Skipped, 5, 0),
		ans(2, 1, 102, "Redis::AOF", pers, store.Wrong, 60, 46),
		ans(2, 2, 103, "Redis::Basics", []string{"redis"}, store.Partial, 40, 6),
		ans(2, 3, 101, "Redis::AOF", pers, store.Correct, 10, 60),
		ans(2, 4, 105, "Redis::Basics", []string{"redis"}, store.Correct, 15, 25),
		ans(3, 1, 104, "Docker", nil, store.Skipped, 3, 0),
	}
	return exams, answers
}

func fixtureReport(opts Options) Report {
	exams, answers := fixture()
	if opts.Location == nil {
		opts.Location = time.UTC
	}
	return Build(exams, answers, opts)
}

func score(f float64) *float64 { return &f }
func ms(v int64) *int64        { return &v }

func scoreString(s *float64) string {
	if s == nil {
		return "nil"
	}
	return strconv.FormatFloat(*s, 'g', -1, 64)
}

func sameScore(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return math.Abs(*a-*b) < 1e-9
}

func TestBuildExams(t *testing.T) {
	r := fixtureReport(Options{})

	type want struct {
		id                                            int64
		finished                                      bool
		answers, graded, correct, partial, wrong, skp int
		score                                         *float64
		totalMs                                       int64
		avgMs                                         *int64
	}
	wants := []want{
		{4, false, 0, 0, 0, 0, 0, 0, nil, 0, nil},
		{3, false, 1, 0, 0, 0, 0, 1, nil, 3000, ms(3000)},
		{2, true, 4, 4, 2, 1, 1, 0, score(0.625), 125000, ms(31250)},
		{1, true, 4, 3, 1, 1, 1, 1, score(0.5), 145000, ms(36250)},
	}
	if len(r.Exams) != len(wants) {
		t.Fatalf("got %d exams, want %d", len(r.Exams), len(wants))
	}
	for i, w := range wants {
		e := r.Exams[i]
		got := want{e.ID, e.Finished, e.Answers, e.Graded, e.Correct, e.Partial, e.Wrong, e.Skipped, e.Score, e.TotalMs, e.AverageMs}
		if got.id != w.id || got.finished != w.finished || got.answers != w.answers || got.graded != w.graded ||
			got.correct != w.correct || got.partial != w.partial || got.wrong != w.wrong || got.skp != w.skp ||
			!sameScore(got.score, w.score) || got.totalMs != w.totalMs || !reflect.DeepEqual(got.avgMs, w.avgMs) {
			t.Errorf("exam #%d:\n got %+v (score %s)\nwant %+v (score %s)", i, got, scoreString(got.score), w, scoreString(w.score))
		}
		if e.Finished != (e.FinishedAt != nil) {
			t.Errorf("exam %d: Finished %v but FinishedAt %v", e.ID, e.Finished, e.FinishedAt)
		}
	}

	tot := r.Totals
	if tot.Exams != 4 || tot.Answers != 9 || tot.Graded != 7 || tot.Correct != 3 || tot.Partial != 2 ||
		tot.Wrong != 2 || tot.Skipped != 2 || tot.TotalMs != 273000 || tot.Mature != 5 || !sameScore(tot.Score, score(4.0/7)) {
		t.Errorf("totals = %+v (score %s)", tot, scoreString(tot.Score))
	}
}

func TestBuildTrend(t *testing.T) {
	r := fixtureReport(Options{})
	var ids []int64
	var scores []string
	for _, p := range r.Trend.Points {
		ids = append(ids, p.ExamID)
		scores = append(scores, scoreString(p.Score))
	}
	if !reflect.DeepEqual(ids, []int64{1, 2, 3, 4}) {
		t.Errorf("trend order = %v; want oldest first", ids)
	}
	if !reflect.DeepEqual(scores, []string{"0.5", "0.625", "nil", "nil"}) {
		t.Errorf("trend scores = %v", scores)
	}
	// The newest exams have no score: the change compares the latest two
	// scored exams.
	if !sameScore(r.Trend.Change, score(0.125)) {
		t.Errorf("change = %s; want 0.125", scoreString(r.Trend.Change))
	}
}

func TestTrendChange(t *testing.T) {
	tests := []struct {
		name   string
		scores []*float64 // newest first, like Report.Exams
		want   *float64
	}{
		{"none", nil, nil},
		{"one exam", []*float64{score(0.5)}, nil},
		{"one scored", []*float64{nil, score(0.5), nil}, nil},
		{"up", []*float64{score(0.8), score(0.6)}, score(0.2)},
		{"down", []*float64{score(0.4), score(0.6)}, score(-0.2)},
		{"skips unscored", []*float64{nil, score(1), nil, score(0.5)}, score(0.5)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			exams := make([]ExamSummary, len(tt.scores))
			for i, s := range tt.scores {
				exams[i] = ExamSummary{ID: int64(len(tt.scores) - i), Counts: Counts{Score: s}}
			}
			got := trend(exams)
			if !sameScore(got.Change, tt.want) {
				t.Errorf("change = %s; want %s", scoreString(got.Change), scoreString(tt.want))
			}
			if len(got.Points) != len(tt.scores) {
				t.Errorf("%d points; want %d", len(got.Points), len(tt.scores))
			}
		})
	}
}

func TestBuildGroups(t *testing.T) {
	r := fixtureReport(Options{})
	names := func(gs []Group) (out []string) {
		for _, g := range gs {
			out = append(out, g.Name+"="+scoreString(g.Score))
		}
		return out
	}
	// Weakest first; Docker has only skipped answers, so no score, so last.
	wantDecks := []string{"Redis::AOF=0.5", "Redis::Basics=0.6666666666666666", "Docker=nil"}
	if got := names(r.Decks); !reflect.DeepEqual(got, wantDecks) {
		t.Errorf("decks = %v; want %v", got, wantDecks)
	}
	wantTags := []string{"persistence=0.5", "redis=0.5714285714285714"}
	if got := names(r.Tags); !reflect.DeepEqual(got, wantTags) {
		t.Errorf("tags = %v; want %v", got, wantTags)
	}
	if g := r.Decks[2]; g.Answers != 2 || g.Skipped != 2 || g.Graded != 0 {
		t.Errorf("Docker group = %+v", g)
	}
}

func TestGroupTiesByName(t *testing.T) {
	var qs []Question
	for _, d := range []string{"b", "a", "c", "a"} {
		qs = append(qs, Question{Deck: d, Result: store.Correct})
	}
	qs = append(qs, Question{Deck: "z", Result: store.Wrong}, Question{Deck: "y", Result: store.Skipped}, Question{Deck: "x", Result: store.Skipped})
	got := groups(qs, func(q Question) []string { return []string{q.Deck} })
	var names []string
	for _, g := range got {
		names = append(names, g.Name)
	}
	want := []string{"z", "a", "b", "c", "x", "y"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("order = %v; want %v", names, want)
	}
}

func TestBuildTime(t *testing.T) {
	r := fixtureReport(Options{})
	ts := r.Time
	// Durations: 3 5 10 15 20 30 40 60 90 seconds.
	if ts.Questions != 9 || ts.TotalMs != 273000 || *ts.AverageMs != 30333 || *ts.MedianMs != 20000 {
		t.Errorf("time = %+v avg %d median %d", ts, *ts.AverageMs, *ts.MedianMs)
	}
	var got [][2]int64
	for _, q := range ts.Slowest {
		got = append(got, [2]int64{q.ExamID, int64(q.Position)})
	}
	want := [][2]int64{{1, 2}, {2, 1}, {2, 2}, {1, 1}, {1, 3}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("slowest = %v; want %v", got, want)
	}
	if r := fixtureReport(Options{Slowest: 2}); len(r.Time.Slowest) != 2 {
		t.Errorf("Slowest: 2 gave %d", len(r.Time.Slowest))
	}
}

func TestMedian(t *testing.T) {
	tests := []struct {
		secs []int
		want int64
	}{
		{[]int{7}, 7000},
		{[]int{1, 2}, 1500},
		{[]int{4, 1, 3}, 3000},
		{[]int{4, 1, 3, 10}, 3500},
	}
	for _, tt := range tests {
		var qs []Question
		for _, s := range tt.secs {
			qs = append(qs, Question{DurationMs: int64(s) * 1000})
		}
		if got := timeStats(qs, 5); *got.MedianMs != tt.want {
			t.Errorf("median(%v) = %d; want %d", tt.secs, *got.MedianMs, tt.want)
		}
	}
}

func TestBuildKnownButMissed(t *testing.T) {
	tests := []struct {
		name   string
		mature int
		want   [][2]int64 // exam, position
	}{
		{"default threshold", 0, [][2]int64{{2, 1}, {1, 2}}},
		{"threshold 46", 46, [][2]int64{{2, 1}}},
		{"threshold 100", 100, nil},
		// At 5 days the partial on card 103 (interval 5, then 6) counts too.
		{"threshold 5", 5, [][2]int64{{2, 1}, {1, 2}, {2, 2}, {1, 3}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := fixtureReport(Options{MatureInterval: tt.mature})
			var got [][2]int64
			for _, q := range r.KnownButMissed {
				got = append(got, [2]int64{q.ExamID, int64(q.Position)})
				if !q.Mature || !q.KnownButMissed {
					t.Errorf("question %+v not flagged", q)
				}
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("known but missed = %v; want %v", got, tt.want)
			}
			if r.KnownButMissed == nil {
				t.Error("KnownButMissed is nil; want empty slice")
			}
		})
	}
}

func TestBuildRepeatMisses(t *testing.T) {
	r := fixtureReport(Options{})
	want := []RepeatMiss{
		{CardID: 102, NoteID: 1020, Deck: "Redis::AOF", Question: "Question about card B", Misses: 2, Exams: 2, Wrong: 2, MissedExamIDs: []int64{1, 2}, IntervalDays: 46},
		{CardID: 103, NoteID: 1030, Deck: "Redis::Basics", Question: "Question about card C", Misses: 2, Exams: 2, Partial: 2, MissedExamIDs: []int64{1, 2}, IntervalDays: 6},
	}
	if !reflect.DeepEqual(r.RepeatMisses, want) {
		t.Errorf("repeat misses:\n got %+v\nwant %+v", r.RepeatMisses, want)
	}
}

func TestRepeatMissesCountsExamsNotAnswers(t *testing.T) {
	qs := []Question{
		{ExamID: 1, Position: 1, CardID: 7, Result: store.Wrong},
		{ExamID: 1, Position: 2, CardID: 7, Result: store.Wrong},
		{ExamID: 2, Position: 1, CardID: 8, Result: store.Wrong},
	}
	if got := repeatMisses(qs); len(got) != 0 {
		t.Errorf("two misses in one exam counted as a repeat: %+v", got)
	}
}

func TestBuildIgnoresForeignAnswersAndOrder(t *testing.T) {
	exams, answers := fixture()
	// Reverse both inputs and add an answer for an exam that is not given.
	for i, j := 0, len(exams)-1; i < j; i, j = i+1, j-1 {
		exams[i], exams[j] = exams[j], exams[i]
	}
	for i, j := 0, len(answers)-1; i < j; i, j = i+1, j-1 {
		answers[i], answers[j] = answers[j], answers[i]
	}
	answers = append(answers, store.Answer{ExamID: 99, Position: 1, CardID: 1, Result: store.Wrong})
	got := Build(exams, answers, Options{Location: time.UTC})
	want := fixtureReport(Options{})
	if !reflect.DeepEqual(got, want) {
		t.Error("Build depends on input order or uses answers of other exams")
	}
}

func TestBuildQuestions(t *testing.T) {
	if r := fixtureReport(Options{}); r.Questions != nil {
		t.Errorf("Questions set without Options.Questions: %d", len(r.Questions))
	}
	r := fixtureReport(Options{Questions: true})
	if len(r.Questions) != 9 || r.Questions[0].ExamID != 1 || r.Questions[8].ExamID != 3 {
		t.Fatalf("questions = %+v", r.Questions)
	}
	q := r.Questions[1]
	if q.Typed != "typed" || q.CorrectAnswer != "Answer B" || q.DurationMs != 90000 || !q.KnownButMissed ||
		!reflect.DeepEqual(q.Tags, []string{"persistence", "redis"}) {
		t.Errorf("question 1/2 = %+v", q)
	}
	if r.Questions[3].Tags == nil {
		t.Error("nil tags; want empty slice")
	}
}

func TestBuildEmpty(t *testing.T) {
	r := Build(nil, nil, Options{})
	if r.SchemaVersion != SchemaVersion || r.MatureIntervalDays != DefaultMatureInterval {
		t.Errorf("header = %+v", r)
	}
	if r.Totals.Score != nil || r.Time.AverageMs != nil || r.Time.MedianMs != nil || r.Trend.Change != nil {
		t.Errorf("undefined values are not nil: %+v", r)
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{`"exams":[]`, `"decks":[]`, `"tags":[]`, `"slowest":[]`, `"known_but_missed":[]`,
		`"repeat_misses":[]`, `"points":[]`, `"score":null`} {
		if !strings.Contains(s, want) {
			t.Errorf("JSON lacks %s: %s", want, s)
		}
	}
	for _, bad := range []string{"NaN", `"generated_at"`, `"questions":[`} {
		if strings.Contains(s, bad) {
			t.Errorf("JSON contains %s: %s", bad, s)
		}
	}
}

func TestBuildLocation(t *testing.T) {
	loc := time.FixedZone("UTC+3", 3*3600)
	r := fixtureReport(Options{Location: loc, Now: t0})
	if r.Exams[0].StartedAt.Location() != loc || r.GeneratedAt.Location() != loc || r.Trend.Points[0].StartedAt.Location() != loc {
		t.Error("times not converted to Options.Location")
	}
}
