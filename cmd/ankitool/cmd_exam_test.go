package main

import (
	"strings"
	"testing"

	"github.com/aleemkin/ankitool/internal/ankiconnect/ankiconnecttest"
)

func TestExamFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
		code int
		msg  string
	}{
		{"no deck or query", []string{"exam"}, exitUsage, "--deck or --query is required"},
		{"blank deck", []string{"exam", "--deck", " "}, exitUsage, "--deck or --query is required"},
		{"zero count", []string{"exam", "--deck", "Redis", "--count", "0"}, exitUsage, "--count"},
		{"negative time", []string{"exam", "--deck", "Redis", "--time", "-1m"}, exitUsage, "--time"},
		{"bad duration", []string{"exam", "--deck", "Redis", "--time", "soon"}, exitUsage, "invalid value"},
		{"bad tag mode", []string{"exam", "--deck", "Redis", "--tag-weak", "maybe"}, exitUsage, "--tag-weak"},
		{"extra argument", []string{"exam", "--deck", "Redis", "extra"}, exitUsage, "unexpected argument"},
		{"not a terminal", []string{"exam", "--deck", "Redis"}, exitError, "interactive terminal"},
		{"query only, not a terminal", []string{"exam", "--query", "tag:exam-weak", "--seed", "3"}, exitError, "interactive terminal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := ankiconnecttest.New(t)
			f.AddCard("Redis", "Basic", [][2]string{{"Front", "q"}, {"Back", "a"}})
			code, _, errOut := runWith(t, map[string]string{"ANKICONNECT_URL": f.URL()}, tt.args...)
			if code != tt.code || !strings.Contains(errOut, tt.msg) {
				t.Fatalf("code %d, stderr %q; want %d and %q", code, errOut, tt.code, tt.msg)
			}
			f.Lock()
			defer f.Unlock()
			if len(f.Calls) != 0 {
				t.Fatalf("contacted Anki (%v) before checking flags and terminal", f.Calls)
			}
		})
	}
}

func TestLeftOut(t *testing.T) {
	if got := leftOut(nil); got != "" {
		t.Fatalf("leftOut(nil) = %q", got)
	}
	if got, want := leftOut(map[string]int{"media": 1, "cloze": 3}), "; left out: 3 cloze, 1 media"; got != want {
		t.Fatalf("leftOut = %q; want %q", got, want)
	}
}
