package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	examreport "github.com/aleemkin/ankitool/internal/report"
	"github.com/aleemkin/ankitool/internal/store"
)

// seedExams creates an exam database with two finished Redis exams and one
// interrupted Docker exam, and returns its path.
func seedExams(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "exams.db")
	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	exam := func(at time.Time, query string, finish bool, answers ...store.Answer) {
		e, err := s.StartExam(ctx, query, len(answers), at)
		if err != nil {
			t.Fatal(err)
		}
		for i, a := range answers {
			a.ExamID, a.Position, a.AnsweredAt = e.ID, i+1, at.Add(time.Minute)
			a.NoteID = a.CardID * 10
			if err := s.SaveAnswer(ctx, a); err != nil {
				t.Fatal(err)
			}
		}
		if finish {
			if err := s.FinishExam(ctx, e.ID, at.Add(10*time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
	}
	aof := store.Answer{CardID: 1, Deck: "Redis::AOF", Tags: []string{"redis"}, Question: "What does AOF stand for?",
		CorrectAnswer: "Append-only file", Typed: "Always on fire", Result: store.Wrong, Duration: 40 * time.Second, CardInterval: 40}
	rdb := store.Answer{CardID: 2, Deck: "Redis", Question: "What is an RDB file?", CorrectAnswer: "A point-in-time snapshot",
		Typed: "a snapshot", Result: store.Correct, Duration: 20 * time.Second, CardInterval: 3}
	docker := store.Answer{CardID: 3, Deck: "Docker", Question: "What does EXPOSE do?", Result: store.Skipped, Duration: 5 * time.Second}

	exam(t0, "deck:Redis", true, aof, rdb)
	exam(t0.Add(24*time.Hour), "deck:Redis", true, aof, rdb)
	exam(t0.Add(48*time.Hour), "deck:Docker", false, docker)
	return path
}

func TestReportEmptyDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "none", "exams.db")
	env := map[string]string{"ANKITOOL_DB": path}

	code, out, errOut := runWith(t, env, "report")
	if code != exitOK || !strings.Contains(out, "No exams yet") {
		t.Fatalf("code %d, out %q, err %q", code, out, errOut)
	}
	code, out, _ = runWith(t, env, "report", "--json")
	var r examreport.Report
	if err := json.Unmarshal([]byte(out), &r); code != exitOK || err != nil || r.Totals.Exams != 0 {
		t.Fatalf("--json on empty database: code %d, err %v, out %q", code, err, out)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("report created the database: stat err = %v", err)
	}
	code, _, errOut = runWith(t, env, "report", "--exam", "1")
	if code != exitError || !strings.Contains(errOut, "exam 1: not found") {
		t.Fatalf("--exam on empty database: code %d, err %q", code, errOut)
	}
}

func TestReportText(t *testing.T) {
	env := map[string]string{"ANKITOOL_DB": seedExams(t)}
	code, out, errOut := runWith(t, env, "report")
	if code != exitOK {
		t.Fatalf("code %d, err %q", code, errOut)
	}
	for _, want := range []string{
		"The 3 most recent exams",
		"Score    50% over 4 graded answers",
		"KNOWN BUT MISSED (interval >= 21d",
		"nid:10",
		"REPEAT MISSES",
		"2 of 2",
		"3*",
		"* unfinished",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestReportFlags(t *testing.T) {
	env := map[string]string{"ANKITOOL_DB": seedExams(t)}
	tests := []struct {
		name string
		args []string
		code int
		want string // in stdout, or stderr for failures
	}{
		{"last", []string{"--last", "1"}, exitOK, "The most recent exam\n"},
		{"all", []string{"--last", "0"}, exitOK, "All 3 exams"},
		{"deck", []string{"--deck", "Redis"}, exitOK, `The 2 most recent exams with answers in deck "Redis"`},
		{"unknown deck", []string{"--deck", "Nope"}, exitOK, `No exams with answers in deck "Nope".`},
		{"mature threshold", []string{"--mature", "100"}, exitOK, "None: no mature cards were asked."},
		{"exam", []string{"--exam", "1"}, exitOK, "typed:   Always on fire"},
		{"exam with deck", []string{"--exam", "2", "--deck", "Docker"}, exitOK, "No answers recorded."},
		{"unknown exam", []string{"--exam", "99"}, exitError, "exam 99: not found"},
		{"negative last", []string{"--last", "-1"}, exitUsage, "--last must be"},
		{"bad mature", []string{"--mature", "0"}, exitUsage, "--mature must be"},
		{"negative exam", []string{"--exam", "-3"}, exitUsage, "--exam must be"},
		{"exam and last", []string{"--exam", "1", "--last", "3"}, exitUsage, "cannot be used together"},
		{"extra argument", []string{"Redis"}, exitUsage, `unexpected argument "Redis"`},
		{"bad flag", []string{"--nope"}, exitUsage, "flag provided but not defined"},
		{"help", []string{"-h"}, exitOK, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errOut := runWith(t, env, append([]string{"report"}, tt.args...)...)
			got := out
			if tt.code != exitOK {
				got = errOut
			}
			if code != tt.code || !strings.Contains(got, tt.want) {
				t.Errorf("code %d (want %d)\nstdout %q\nstderr %q\nwant %q", code, tt.code, out, errOut, tt.want)
			}
		})
	}
}

func TestReportJSON(t *testing.T) {
	env := map[string]string{"ANKITOOL_DB": seedExams(t)}
	code, out, errOut := runWith(t, env, "report", "--json", "--deck", "Redis")
	if code != exitOK {
		t.Fatalf("code %d, err %q", code, errOut)
	}
	var r examreport.Report
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	if r.SchemaVersion != examreport.SchemaVersion || r.Filter.Deck != "Redis" || r.Filter.Last != examreport.DefaultLast ||
		r.Totals.Exams != 2 || len(r.KnownButMissed) != 2 || len(r.RepeatMisses) != 1 || r.Questions != nil {
		t.Errorf("unexpected report: %+v", r)
	}

	code, out, _ = runWith(t, env, "report", "--json", "--exam", "1")
	if err := json.Unmarshal([]byte(out), &r); code != exitOK || err != nil || len(r.Questions) != 2 || r.Filter.ExamID != 1 {
		t.Errorf("--exam --json: code %d, err %v, report %+v", code, err, r)
	}
}
