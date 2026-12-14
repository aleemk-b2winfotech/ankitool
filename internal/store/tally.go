package store

// Tally counts answers by result. It is the one place the exam score is
// defined, so the exam screen, `ankitool report` and the MCP server always
// agree. The zero value is an empty tally.
type Tally struct {
	Correct int
	Partial int
	Wrong   int
	Skipped int
}

// Add counts one answer. Unknown results are ignored.
func (t *Tally) Add(r Result) {
	switch r {
	case Correct:
		t.Correct++
	case Partial:
		t.Partial++
	case Wrong:
		t.Wrong++
	case Skipped:
		t.Skipped++
	}
}

// Graded is the number of answers graded correct, partial or wrong.
func (t Tally) Graded() int { return t.Correct + t.Partial + t.Wrong }

// Score is (correct + 0.5·partial) / graded, between 0 and 1. Skipped
// answers do not count. ok is false when nothing was graded.
func (t Tally) Score() (score float64, ok bool) {
	g := t.Graded()
	if g == 0 {
		return 0, false
	}
	return (float64(t.Correct) + 0.5*float64(t.Partial)) / float64(g), true
}
