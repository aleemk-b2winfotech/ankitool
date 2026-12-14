// Package report analyses past exams stored in the exam database: scores,
// trends, weak decks and tags, time per question, mature cards that were
// missed ("known but missed") and cards missed in exam after exam.
//
// Build is a pure function over exams and answers. Load runs the queries
// against a Source, such as *store.Store, and calls Build. WriteText and
// WriteJSON render a Report for people and for scripts or AI agents.
//
// The JSON field names of Report are part of ankitool's public interface:
// they are documented in docs/report.md and only change together with
// SchemaVersion.
package report

import (
	"cmp"
	"slices"
	"time"

	"github.com/aleemkin/ankitool/internal/store"
)

// SchemaVersion is the version of the Report JSON layout. It changes only
// when a field is removed, renamed or changes meaning.
const SchemaVersion = 1

// Defaults used when the corresponding Options field is zero.
const (
	// DefaultMatureInterval is Anki's own threshold for a mature card, in days.
	DefaultMatureInterval = 21
	// DefaultSlowest is how many of the slowest questions are listed.
	DefaultSlowest = 5
)

// Options tune Build. The zero value is ready to use.
type Options struct {
	// MatureInterval is the card interval, in days, from which a card counts
	// as mature. Zero or negative means DefaultMatureInterval.
	MatureInterval int
	// Slowest is how many of the slowest questions to list. Zero or negative
	// means DefaultSlowest.
	Slowest int
	// Questions makes Build list every answer in Report.Questions. Load sets
	// it for the single-exam view.
	Questions bool
	// Now is stamped into Report.GeneratedAt. Zero leaves it out.
	Now time.Time
	// Location is the time zone for every time in the report. Nil means
	// time.Local.
	Location *time.Location
}

func (o Options) withDefaults() Options {
	if o.MatureInterval <= 0 {
		o.MatureInterval = DefaultMatureInterval
	}
	if o.Slowest <= 0 {
		o.Slowest = DefaultSlowest
	}
	if o.Location == nil {
		o.Location = time.Local
	}
	return o
}

// Report is the analysis of a set of exams. Lists are never nil, so they
// encode as [] rather than null in JSON.
type Report struct {
	// SchemaVersion is the JSON layout version; see the SchemaVersion constant.
	SchemaVersion int `json:"schema_version"`
	// GeneratedAt is when the report was made; omitted when unknown.
	GeneratedAt time.Time `json:"generated_at,omitzero"`
	// Filter echoes what the report was asked for.
	Filter Filter `json:"filter"`
	// MatureIntervalDays is the interval from which a card counts as mature.
	MatureIntervalDays int `json:"mature_interval_days"`
	// Totals sums every answer in the report.
	Totals Totals `json:"totals"`
	// Exams lists the exams in the report, newest first.
	Exams []ExamSummary `json:"exams"`
	// Trend is the score of each exam, oldest first.
	Trend Trend `json:"trend"`
	// Decks has one entry per deck, weakest first.
	Decks []Group `json:"decks"`
	// Tags has one entry per tag, weakest first.
	Tags []Group `json:"tags"`
	// Time describes how long questions took.
	Time TimeStats `json:"time"`
	// KnownButMissed lists answers to mature cards that were graded wrong or
	// partial, most mature first.
	KnownButMissed []Question `json:"known_but_missed"`
	// RepeatMisses lists cards missed in two or more different exams, most
	// missed first.
	RepeatMisses []RepeatMiss `json:"repeat_misses"`
	// Questions lists every answer, in exam order. Only set in the
	// single-exam view (Options.Questions); omitted otherwise.
	Questions []Question `json:"questions,omitempty"`
}

// Filter records the query a report was built for.
type Filter struct {
	// Last is the most recent exams asked for; 0 means all.
	Last int `json:"last"`
	// Deck limits answers to this deck and its subdecks; empty means all.
	Deck string `json:"deck"`
	// ExamID selects the single-exam view; 0 means none.
	ExamID int64 `json:"exam_id"`
}

// Counts tallies answers by result. Score is nil when nothing was graded.
type Counts struct {
	// Answers is every question shown, skipped ones included.
	Answers int `json:"answers"`
	// Graded is Correct + Partial + Wrong.
	Graded  int `json:"graded"`
	Correct int `json:"correct"`
	Partial int `json:"partial"`
	Wrong   int `json:"wrong"`
	Skipped int `json:"skipped"`
	// Score is (Correct + 0.5*Partial) / Graded, from 0 to 1; skipped
	// answers do not count. Nil (JSON null) when Graded is 0.
	Score *float64 `json:"score"`
}

func (c *Counts) add(r store.Result) {
	c.Answers++
	switch r {
	case store.Correct:
		c.Correct++
	case store.Partial:
		c.Partial++
	case store.Wrong:
		c.Wrong++
	case store.Skipped:
		c.Skipped++
	}
}

// finish computes Graded and Score from the tallies.
func (c *Counts) finish() {
	t := store.Tally{Correct: c.Correct, Partial: c.Partial, Wrong: c.Wrong, Skipped: c.Skipped}
	c.Graded = t.Graded()
	c.Score = nil
	if s, ok := t.Score(); ok {
		c.Score = &s
	}
}

// Totals sums every answer in the report.
type Totals struct {
	// Exams is the number of exams in the report.
	Exams int `json:"exams"`
	Counts
	// Mature is how many answers were to mature cards, skipped included.
	Mature int `json:"mature"`
	// TotalMs is the time spent on all questions, in milliseconds.
	TotalMs int64 `json:"total_ms"`
}

// ExamSummary describes one exam.
type ExamSummary struct {
	ID        int64     `json:"id"`
	StartedAt time.Time `json:"started_at"`
	// FinishedAt is nil (JSON null) for an exam that was interrupted or is
	// still running.
	FinishedAt *time.Time `json:"finished_at"`
	// Finished reports whether the exam ran to the end.
	Finished bool `json:"finished"`
	// Query is the Anki search the cards were drawn from.
	Query string `json:"query"`
	// Requested is how many questions were asked for.
	Requested int `json:"requested"`
	Counts
	// TotalMs is the time spent on the exam's questions, in milliseconds.
	TotalMs int64 `json:"total_ms"`
	// AverageMs is TotalMs / Answers; nil when there are no answers.
	AverageMs *int64 `json:"average_ms"`
}

// Trend is the score over time.
type Trend struct {
	// Points has one entry per exam, oldest first.
	Points []TrendPoint `json:"points"`
	// Change is the latest scored exam's score minus the score of the scored
	// exam before it (from -1 to 1). Nil with fewer than two scored exams.
	Change *float64 `json:"change"`
}

// TrendPoint is one exam's score.
type TrendPoint struct {
	ExamID    int64     `json:"exam_id"`
	StartedAt time.Time `json:"started_at"`
	// Score is nil when the exam has no graded answers.
	Score *float64 `json:"score"`
}

// Group is the result of every answer sharing a deck or a tag.
type Group struct {
	// Name is the full deck name ("Redis::AOF") or the tag.
	Name string `json:"name"`
	Counts
}

// TimeStats describes how long questions took. Skipped questions count:
// the time was spent all the same.
type TimeStats struct {
	// Questions is how many answers the figures are based on.
	Questions int   `json:"questions"`
	TotalMs   int64 `json:"total_ms"`
	// AverageMs and MedianMs are nil when there are no answers.
	AverageMs *int64 `json:"average_ms"`
	MedianMs  *int64 `json:"median_ms"`
	// Slowest lists the slowest answers, slowest first.
	Slowest []Question `json:"slowest"`
}

// Question is one answer with the card's state at exam time.
type Question struct {
	ExamID int64 `json:"exam_id"`
	// Position is the 1-based position in the exam.
	Position int      `json:"position"`
	CardID   int64    `json:"card_id"`
	NoteID   int64    `json:"note_id"`
	Deck     string   `json:"deck"`
	Tags     []string `json:"tags"`
	// Question and CorrectAnswer are the texts as they were at exam time.
	Question      string `json:"question"`
	CorrectAnswer string `json:"correct_answer"`
	// Typed is what was typed in the exam.
	Typed  string       `json:"typed"`
	Result store.Result `json:"result"`
	// DurationMs is the time from showing the question to grading it.
	DurationMs int64     `json:"duration_ms"`
	AnsweredAt time.Time `json:"answered_at"`
	// IntervalDays, Reps and Lapses are the card's Anki scheduling state at
	// exam time.
	IntervalDays int `json:"interval_days"`
	Reps         int `json:"reps"`
	Lapses       int `json:"lapses"`
	// Mature reports IntervalDays >= the report's mature interval.
	Mature bool `json:"mature"`
	// KnownButMissed reports a mature card graded wrong or partial.
	KnownButMissed bool `json:"known_but_missed"`
}

// RepeatMiss is a card graded wrong or partial in two or more exams.
type RepeatMiss struct {
	CardID int64 `json:"card_id"`
	NoteID int64 `json:"note_id"`
	// Deck and Question are taken from the card's most recent answer.
	Deck     string `json:"deck"`
	Question string `json:"question"`
	// Misses is the number of different exams the card was missed in.
	Misses int `json:"misses"`
	// Exams is the number of different exams the card was asked in.
	Exams int `json:"exams"`
	// Wrong and Partial count answers, not exams.
	Wrong   int `json:"wrong"`
	Partial int `json:"partial"`
	// MissedExamIDs lists the exams it was missed in, oldest first.
	MissedExamIDs []int64 `json:"missed_exam_ids"`
	// IntervalDays is the card's interval at its most recent answer.
	IntervalDays int `json:"interval_days"`
}

// missed reports whether r counts as a miss: wrong or partial.
func missed(r store.Result) bool { return r == store.Wrong || r == store.Partial }

// Build analyses exams and the answers given in them. Answers whose exam is
// not in exams are ignored; the order of both slices does not matter. The
// result is deterministic: every list has a total order with ties broken by
// name or ID.
func Build(exams []store.Exam, answers []store.Answer, opts Options) Report {
	opts = opts.withDefaults()
	loc := opts.Location

	exams = slices.Clone(exams)
	slices.SortFunc(exams, func(a, b store.Exam) int {
		return cmp.Or(b.StartedAt.Compare(a.StartedAt), cmp.Compare(b.ID, a.ID))
	})
	exams = slices.CompactFunc(exams, func(a, b store.Exam) bool { return a.ID == b.ID })

	inReport := make(map[int64]bool, len(exams))
	for _, e := range exams {
		inReport[e.ID] = true
	}
	var as []store.Answer
	for _, a := range answers {
		if inReport[a.ExamID] {
			as = append(as, a)
		}
	}
	slices.SortStableFunc(as, func(a, b store.Answer) int {
		return cmp.Or(cmp.Compare(a.ExamID, b.ExamID), cmp.Compare(a.Position, b.Position))
	})

	r := Report{
		SchemaVersion:      SchemaVersion,
		MatureIntervalDays: opts.MatureInterval,
		Exams:              []ExamSummary{},
		Trend:              Trend{Points: []TrendPoint{}},
		Decks:              []Group{},
		Tags:               []Group{},
		Time:               TimeStats{Slowest: []Question{}},
		KnownButMissed:     []Question{},
		RepeatMisses:       []RepeatMiss{},
	}
	if !opts.Now.IsZero() {
		r.GeneratedAt = opts.Now.In(loc)
	}

	qs := make([]Question, len(as))
	for i, a := range as {
		qs[i] = toQuestion(a, opts)
	}

	r.Exams = summarizeExams(exams, qs, loc)
	r.Totals = totals(r.Exams)
	for _, q := range qs {
		if q.Mature {
			r.Totals.Mature++
		}
	}
	r.Trend = trend(r.Exams)
	r.Decks = groups(qs, func(q Question) []string { return []string{q.Deck} })
	r.Tags = groups(qs, func(q Question) []string { return q.Tags })
	r.Time = timeStats(qs, opts.Slowest)
	r.KnownButMissed = knownButMissed(qs)
	r.RepeatMisses = repeatMisses(qs)
	if opts.Questions {
		r.Questions = qs
	}
	return r
}

func toQuestion(a store.Answer, opts Options) Question {
	tags := slices.Clone(a.Tags)
	slices.Sort(tags)
	tags = slices.Compact(tags)
	if tags == nil {
		tags = []string{}
	}
	mature := a.CardInterval >= opts.MatureInterval
	return Question{
		ExamID:         a.ExamID,
		Position:       a.Position,
		CardID:         a.CardID,
		NoteID:         a.NoteID,
		Deck:           a.Deck,
		Tags:           tags,
		Question:       a.Question,
		CorrectAnswer:  a.CorrectAnswer,
		Typed:          a.Typed,
		Result:         a.Result,
		DurationMs:     a.Duration.Milliseconds(),
		AnsweredAt:     a.AnsweredAt.In(opts.Location),
		IntervalDays:   a.CardInterval,
		Reps:           a.CardReps,
		Lapses:         a.CardLapses,
		Mature:         mature,
		KnownButMissed: mature && missed(a.Result),
	}
}

// summarizeExams returns one summary per exam, in the order of exams.
func summarizeExams(exams []store.Exam, qs []Question, loc *time.Location) []ExamSummary {
	byExam := make(map[int64][]Question)
	for _, q := range qs {
		byExam[q.ExamID] = append(byExam[q.ExamID], q)
	}
	out := make([]ExamSummary, 0, len(exams))
	for _, e := range exams {
		s := ExamSummary{
			ID:        e.ID,
			StartedAt: e.StartedAt.In(loc),
			Finished:  e.Finished(),
			Query:     e.Query,
			Requested: e.Requested,
		}
		if e.Finished() {
			t := e.FinishedAt.In(loc)
			s.FinishedAt = &t
		}
		for _, q := range byExam[e.ID] {
			s.add(q.Result)
			s.TotalMs += q.DurationMs
		}
		s.finish()
		s.AverageMs = average(s.TotalMs, s.Answers)
		out = append(out, s)
	}
	return out
}

func totals(exams []ExamSummary) Totals {
	t := Totals{Exams: len(exams)}
	for _, e := range exams {
		t.Answers += e.Answers
		t.Correct += e.Correct
		t.Partial += e.Partial
		t.Wrong += e.Wrong
		t.Skipped += e.Skipped
		t.TotalMs += e.TotalMs
	}
	t.finish()
	return t
}

// trend expects exams newest first and returns points oldest first.
func trend(exams []ExamSummary) Trend {
	t := Trend{Points: make([]TrendPoint, 0, len(exams))}
	for i := len(exams) - 1; i >= 0; i-- {
		e := exams[i]
		t.Points = append(t.Points, TrendPoint{ExamID: e.ID, StartedAt: e.StartedAt, Score: e.Score})
	}
	var scored []float64
	for i := len(t.Points) - 1; i >= 0 && len(scored) < 2; i-- {
		if s := t.Points[i].Score; s != nil {
			scored = append(scored, *s)
		}
	}
	if len(scored) == 2 {
		d := scored[0] - scored[1]
		t.Change = &d
	}
	return t
}

// groups tallies questions by the names keys returns, weakest first:
// ascending score, groups without a score last, ties by name.
func groups(qs []Question, keys func(Question) []string) []Group {
	byName := make(map[string]*Group)
	for _, q := range qs {
		for _, k := range keys(q) {
			g := byName[k]
			if g == nil {
				g = &Group{Name: k}
				byName[k] = g
			}
			g.add(q.Result)
		}
	}
	out := make([]Group, 0, len(byName))
	for _, g := range byName {
		g.finish()
		out = append(out, *g)
	}
	slices.SortFunc(out, func(a, b Group) int {
		return cmp.Or(compareScore(a.Score, b.Score), cmp.Compare(a.Name, b.Name))
	})
	return out
}

// compareScore orders scores ascending with nil after every number.
func compareScore(a, b *float64) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}
	return cmp.Compare(*a, *b)
}

func timeStats(qs []Question, slowest int) TimeStats {
	t := TimeStats{Questions: len(qs), Slowest: []Question{}}
	if len(qs) == 0 {
		return t
	}
	ds := make([]int64, len(qs))
	for i, q := range qs {
		ds[i] = q.DurationMs
		t.TotalMs += q.DurationMs
	}
	t.AverageMs = average(t.TotalMs, len(qs))
	slices.Sort(ds)
	m := ds[len(ds)/2]
	if len(ds)%2 == 0 {
		m = (ds[len(ds)/2-1] + m) / 2
	}
	t.MedianMs = &m

	sorted := slices.Clone(qs)
	slices.SortFunc(sorted, func(a, b Question) int {
		return cmp.Or(cmp.Compare(b.DurationMs, a.DurationMs), byNewestPosition(a, b))
	})
	t.Slowest = sorted[:min(slowest, len(sorted))]
	return t
}

// byNewestPosition orders questions by exam ID descending, then position.
func byNewestPosition(a, b Question) int {
	return cmp.Or(cmp.Compare(b.ExamID, a.ExamID), cmp.Compare(a.Position, b.Position))
}

func knownButMissed(qs []Question) []Question {
	out := []Question{}
	for _, q := range qs {
		if q.KnownButMissed {
			out = append(out, q)
		}
	}
	slices.SortFunc(out, func(a, b Question) int {
		return cmp.Or(cmp.Compare(b.IntervalDays, a.IntervalDays), byNewestPosition(a, b))
	})
	return out
}

// repeatMisses expects qs ordered by exam ID, then position.
func repeatMisses(qs []Question) []RepeatMiss {
	type card struct {
		RepeatMiss
		exams map[int64]bool
	}
	byCard := make(map[int64]*card)
	for _, q := range qs {
		c := byCard[q.CardID]
		if c == nil {
			c = &card{RepeatMiss: RepeatMiss{CardID: q.CardID}, exams: map[int64]bool{}}
			byCard[q.CardID] = c
		}
		// Later answers overwrite: the most recent copy wins.
		c.NoteID, c.Deck, c.Question, c.IntervalDays = q.NoteID, q.Deck, q.Question, q.IntervalDays
		c.exams[q.ExamID] = true
		switch q.Result {
		case store.Wrong:
			c.Wrong++
		case store.Partial:
			c.Partial++
		}
		if missed(q.Result) && !slices.Contains(c.MissedExamIDs, q.ExamID) {
			c.MissedExamIDs = append(c.MissedExamIDs, q.ExamID)
		}
	}
	out := []RepeatMiss{}
	for _, c := range byCard {
		c.Misses = len(c.MissedExamIDs)
		if c.Misses < 2 {
			continue
		}
		c.Exams = len(c.exams)
		out = append(out, c.RepeatMiss)
	}
	slices.SortFunc(out, func(a, b RepeatMiss) int {
		return cmp.Or(cmp.Compare(b.Misses, a.Misses), cmp.Compare(a.Exams, b.Exams), cmp.Compare(a.CardID, b.CardID))
	})
	return out
}

// average returns total/n rounded to the nearest integer, or nil if n is 0.
func average(total int64, n int) *int64 {
	if n == 0 {
		return nil
	}
	avg := (total + int64(n)/2) / int64(n)
	return &avg
}
