package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/aleemkin/ankitool/internal/report"
	"github.com/aleemkin/ankitool/internal/store"
)

// runReport analyses past exams. It reads only the exam database and never
// contacts Anki.
func runReport(ctx context.Context, a *app, args []string) error {
	fset := newFlags(a, "report", "[--last N] [--deck NAME] [--exam ID] [--mature DAYS] [--json]")
	last := fset.Int("last", report.DefaultLast, "analyse the `N` most recent exams (0 = all)")
	deck := fset.String("deck", "", "only answers in deck `NAME` and its subdecks")
	examID := fset.Int64("exam", 0, "show exam `ID` question by question")
	mature := fset.Int("mature", report.DefaultMatureInterval, "interval in `DAYS` from which a card counts as mature")
	asJSON := fset.Bool("json", false, "write JSON (for scripts and AI agents)")
	if err := parseFlags(fset, args); err != nil {
		return err
	}
	switch {
	case *last < 0:
		return usagef("report: --last must be 0 (all) or more, not %d", *last)
	case *examID < 0:
		return usagef("report: --exam must be a positive exam ID, not %d", *examID)
	case *mature < 1:
		return usagef("report: --mature must be at least 1 day, not %d", *mature)
	case *examID != 0 && flagGiven(fset, "last"):
		return usagef("report: --last and --exam cannot be used together")
	}

	// Reading a report must not create the database: a missing one is empty.
	src := store.NewReader(a.cfg.DBPath)
	defer func() { _ = src.Close() }()

	q := report.Query{
		Last:    *last,
		Deck:    *deck,
		ExamID:  *examID,
		Options: report.Options{MatureInterval: *mature},
	}
	if q.ExamID != 0 {
		q.Last = 0
	}
	r, err := report.Load(ctx, src, q)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("exam %d: %w (run `ankitool report` to list exams)", q.ExamID, store.ErrNotFound)
	}
	if err != nil {
		return err
	}
	if *asJSON {
		return report.WriteJSON(a.io.Out, r)
	}
	return report.WriteText(a.io.Out, r)
}
