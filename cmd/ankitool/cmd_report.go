package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"

	examreport "github.com/aleemkin/ankitool/internal/report"
	"github.com/aleemkin/ankitool/internal/store"
)

// runReport analyses past exams. It reads only the exam database and never
// contacts Anki. The package is imported as examreport because app.go
// already declares a function named report.
func runReport(ctx context.Context, a *app, args []string) error {
	fset := newFlags(a, "report", "[--last N] [--deck NAME] [--exam ID] [--mature DAYS] [--json]")
	last := fset.Int("last", examreport.DefaultLast, "analyse the `N` most recent exams (0 = all)")
	deck := fset.String("deck", "", "only answers in deck `NAME` and its subdecks")
	examID := fset.Int64("exam", 0, "show exam `ID` question by question")
	mature := fset.Int("mature", examreport.DefaultMatureInterval, "interval in `DAYS` from which a card counts as mature")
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
	case *examID != 0 && flagSet(fset, "last"):
		return usagef("report: --last and --exam cannot be used together")
	}

	src, closeSrc, err := openReportSource(a)
	if err != nil {
		return err
	}
	defer closeSrc()

	q := examreport.Query{
		Last:    *last,
		Deck:    *deck,
		ExamID:  *examID,
		Options: examreport.Options{MatureInterval: *mature},
	}
	if q.ExamID != 0 {
		q.Last = 0
	}
	r, err := examreport.Load(ctx, src, q)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("exam %d: %w (run `ankitool report` to list exams)", q.ExamID, store.ErrNotFound)
	}
	if err != nil {
		return err
	}
	if *asJSON {
		return examreport.WriteJSON(a.io.Out, r)
	}
	return examreport.WriteText(a.io.Out, r)
}

// openReportSource opens the exam database for reading. A database that
// does not exist yet reads as empty and is not created: a report should
// leave no files behind.
func openReportSource(a *app) (examreport.Source, func(), error) {
	if a.cfg.DBPath != ":memory:" {
		if _, err := os.Stat(a.cfg.DBPath); errors.Is(err, fs.ErrNotExist) {
			return emptySource{}, func() {}, nil
		}
	}
	s, err := a.openStore()
	if err != nil {
		return nil, nil, fmt.Errorf("open exam database: %w", err)
	}
	return s, func() { _ = s.Close() }, nil
}

// flagSet reports whether the flag name was given on the command line.
func flagSet(fset *flag.FlagSet, name string) bool {
	found := false
	fset.Visit(func(f *flag.Flag) { found = found || f.Name == name })
	return found
}

// emptySource is an exam database without exams.
type emptySource struct{}

func (emptySource) RecentExams(context.Context, int) ([]store.Exam, error) { return nil, nil }

func (emptySource) Answers(context.Context, store.AnswerFilter) ([]store.Answer, error) {
	return nil, nil
}

func (emptySource) Exam(_ context.Context, id int64) (store.Exam, error) {
	return store.Exam{}, fmt.Errorf("exam %d: %w", id, store.ErrNotFound)
}
