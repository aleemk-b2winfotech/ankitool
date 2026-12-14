package store

import "testing"

func TestTallyScore(t *testing.T) {
	tests := []struct {
		name   string
		tally  Tally
		want   float64
		wantOK bool
	}{
		{"nothing graded", Tally{Skipped: 3}, 0, false},
		{"all correct", Tally{Correct: 4}, 1, true},
		{"all wrong", Tally{Wrong: 2}, 0, true},
		{"partial counts half", Tally{Partial: 2}, 0.5, true},
		{"skipped excluded", Tally{Correct: 1, Partial: 1, Wrong: 2, Skipped: 10}, 0.375, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := tt.tally.Score()
			if got != tt.want || ok != tt.wantOK {
				t.Fatalf("Score() = %v, %v; want %v, %v", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func TestTallyAdd(t *testing.T) {
	var tl Tally
	for _, r := range []Result{Correct, Partial, Wrong, Skipped, Skipped, "bogus"} {
		tl.Add(r)
	}
	want := Tally{Correct: 1, Partial: 1, Wrong: 1, Skipped: 2}
	if tl != want {
		t.Fatalf("tally = %+v; want %+v", tl, want)
	}
	if tl.Graded() != 3 {
		t.Fatalf("Graded() = %d; want 3", tl.Graded())
	}
}
