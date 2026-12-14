package report

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/aleemkin/ankitool/internal/store"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata/")

// golden compares got with testdata/name, or rewrites the file with -update.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update to create it)", err)
	}
	if got != string(want) {
		t.Errorf("%s differs from golden file (go test -update rewrites it)\n--- got\n%s\n--- want\n%s", name, got, want)
	}
}

// checkWidth fails for lines wider than the layout width. Lines starting
// with "  nid:" are an Anki search meant to be copied whole, so exempt.
func checkWidth(t *testing.T, out string) {
	t.Helper()
	for i, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "  nid:") {
			continue
		}
		if n := utf8.RuneCountInString(line); n > width {
			t.Errorf("line %d is %d columns wide: %q", i+1, n, line)
		}
		if strings.TrimRight(line, " ") != line {
			t.Errorf("line %d has trailing spaces: %q", i+1, line)
		}
	}
}

func writeText(t *testing.T, r Report) string {
	t.Helper()
	var b bytes.Buffer
	if err := WriteText(&b, r); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// longFixture is the fixture with long, multi-line card text and a long
// query, to exercise truncation.
func longFixture() ([]store.Exam, []store.Answer) {
	exams, answers := fixture()
	exams[1].Query = "deck:Redis is:due -tag:leech prop:ivl>=21 (tag:persistence OR tag:replication)"
	answers[4].Question = "Explain,\tin detail,\nwhat happens to the AOF file when BGREWRITEAOF runs while clients keep writing to the server"
	answers[4].Typed = "It forks and the child writes a new file; the parent buffers the new writes and appends them at the end"
	answers[4].CorrectAnswer = "The child rewrites the dataset into a temporary file. Meanwhile the parent keeps\nappending to the old AOF and to a rewrite buffer, which is flushed into the new file before an atomic rename."
	answers[4].Deck = "Redis::Persistence::AOF::Rewrite"
	answers[5].Typed = ""
	answers[5].Result = store.Skipped
	return exams, answers
}

func TestWriteTextGolden(t *testing.T) {
	tests := []struct {
		name string
		r    Report
	}{
		{"summary.txt", func() Report {
			r := fixtureReport(Options{})
			r.Filter = Filter{Last: 10}
			return r
		}()},
		{"summary_long.txt", func() Report {
			exams, answers := longFixture()
			r, err := Load(context.Background(), &fakeSource{exams: exams, answers: answers},
				Query{Deck: "Redis", Options: Options{Location: time.UTC, Now: t0}})
			if err != nil {
				t.Fatal(err)
			}
			return r
		}()},
		{"exam.txt", func() Report {
			exams, answers := fixture()
			r := Build(exams[1:2], answers, Options{Questions: true, Location: time.UTC})
			r.Filter = Filter{ExamID: 2}
			return r
		}()},
		{"exam_long.txt", func() Report {
			exams, answers := longFixture()
			r := Build(exams[1:2], answers, Options{Questions: true, Location: time.UTC})
			r.Filter = Filter{ExamID: 2}
			return r
		}()},
		{"exam_unfinished.txt", func() Report {
			exams, answers := fixture()
			r := Build(exams[3:4], answers, Options{Questions: true, Location: time.UTC})
			r.Filter = Filter{ExamID: 4, Deck: "Redis"}
			return r
		}()},
		{"empty.txt", Build(nil, nil, Options{})},
		{"empty_deck.txt", func() Report {
			r := Build(nil, nil, Options{})
			r.Filter = Filter{Deck: "Redis", Last: 10}
			return r
		}()},
		{"single.txt", func() Report {
			exams, answers := fixture()
			r := Build(exams[2:3], answers, Options{Location: time.UTC})
			return r
		}()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := writeText(t, tt.r)
			checkWidth(t, out)
			if strings.Contains(out, "NaN") {
				t.Error("output contains NaN")
			}
			golden(t, tt.name, out)
		})
	}
}

func TestTruncate(t *testing.T) {
	tests := []struct {
		in   string
		n    int
		want string
	}{
		{"short", 10, "short"},
		{"exactly10!", 10, "exactly10!"},
		{"one two three", 8, "one two…"},
		{"one two three", 9, "one two…"},
		{"  a\n\tb  ", 10, "a b"},
		{"héllo wörld", 6, "héllo…"},
		{"abc", 1, "…"},
		{"abc", 0, "…"},
		{"", 0, ""},
	}
	for _, tt := range tests {
		if got := truncate(tt.in, tt.n); got != tt.want {
			t.Errorf("truncate(%q, %d) = %q; want %q", tt.in, tt.n, got, tt.want)
		}
	}
}

func TestFormat(t *testing.T) {
	nan := 0.0
	nan /= nan
	tests := []struct {
		got, want string
	}{
		{formatScore(nil), "–"},
		{formatScore(&nan), "–"},
		{formatScore(score(0)), "0%"},
		{formatScore(score(2.0 / 3)), "67%"},
		{formatScore(score(1)), "100%"},
		{formatChange(0.125), "+13 points"},
		{formatChange(-0.2), "-20 points"},
		{formatChange(0.001), "no change"},
		{formatMs(0), "0s"},
		{formatMs(499), "0s"},
		{formatMs(42_400), "42s"},
		{formatMs(185_000), "3m05s"},
		{formatMs(3_725_000), "1h02m"},
		{formatMsPtr(nil), "–"},
		{formatDays(30), "30d"},
		{formatDays(-600), "learn"},
	}
	for i, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("case %d: got %q; want %q", i, tt.got, tt.want)
		}
	}
}

func TestWrap(t *testing.T) {
	got := wrap(strings.Fields("aa bb cc dddddddddd e"), 5)
	want := []string{"aa bb", "cc", "dddddddddd", "e"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("wrap = %q; want %q", got, want)
	}
}

func TestTrendWraps(t *testing.T) {
	var exams []store.Exam
	for i := range 40 {
		exams = append(exams, store.Exam{ID: int64(i + 1), StartedAt: t0.Add(time.Duration(i) * time.Hour)})
	}
	r := Build(exams, nil, Options{Location: time.UTC})
	out := writeText(t, r)
	checkWidth(t, out)
	if !strings.Contains(out, "Trend    – -> – ->") || !strings.Contains(out, "\n         – ->") {
		t.Errorf("trend not wrapped:\n%s", out)
	}
}

func TestManyRowsAreCapped(t *testing.T) {
	exams := []store.Exam{{ID: 1, StartedAt: t0}}
	var answers []store.Answer
	for i := range 25 {
		answers = append(answers, store.Answer{ExamID: 1, Position: i + 1, CardID: int64(i), NoteID: int64(100 + i),
			Deck: "Deck" + string(rune('A'+i)), Result: store.Wrong, CardInterval: 30, Question: "q"})
	}
	out := writeText(t, Build(exams, answers, Options{Location: time.UTC}))
	if !strings.Contains(out, "… and 15 more answers (use --json for all)") ||
		!strings.Contains(out, "… and 15 more decks (use --json for all)") {
		t.Errorf("long tables not capped:\n%s", out)
	}
	if !strings.Contains(out, "  nid:100,101,") || !strings.Contains(out, ",124\n") {
		t.Errorf("Anki search does not list every note:\n%s", out)
	}
}
