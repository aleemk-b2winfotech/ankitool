package main

import (
	"context"
	"flag"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/aleemkin/ankitool/internal/exam"
	"github.com/aleemkin/ankitool/internal/exam/tui"
)

const examUsage = `(--deck NAME | --query "ANKI SEARCH") [--count N] [--time DURATION] [--tag-weak ask|yes|no] [--seed N]`

func runExam(ctx context.Context, a *app, args []string) error {
	fs := newFlags(a, "exam", examUsage)
	deck := fs.String("deck", "", "deck to draw cards from, subdecks included")
	query := fs.String("query", "", `Anki search, e.g. "prop:ivl>=21", "rated:7:1" or "tag:exam-weak"; ANDed with --deck`)
	count := fs.Int("count", 20, "number of questions")
	limit := fs.Duration("time", 30*time.Minute, "time limit for the whole exam, e.g. 45m; 0 for none")
	tagWeak := fs.String("tag-weak", string(exam.TagAsk), "add the exam-weak tag to notes answered wrong or partial: ask, yes or no")
	seed := fs.Uint64("seed", 0, "random seed, to repeat a question order (default: random)")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if strings.TrimSpace(*deck) == "" && strings.TrimSpace(*query) == "" {
		return usagef("exam: --deck or --query is required")
	}
	if *count < 1 {
		return usagef("exam: --count must be at least 1")
	}
	if *limit < 0 {
		return usagef("exam: --time must not be negative")
	}
	mode, err := exam.ParseTagMode(*tagWeak)
	if err != nil {
		return usagef("exam: --tag-weak: %v", err)
	}
	if !flagSet(fs, "seed") {
		*seed = uint64(time.Now().UnixNano())
	}
	if err := tui.CheckTerminal(a.io.In, a.io.Out); err != nil {
		return fmt.Errorf("exam: %w", err)
	}

	anki := a.anki()
	sel, err := exam.Select(ctx, anki, exam.Options{Deck: *deck, Query: *query, Count: *count, Seed: *seed})
	if err != nil {
		return err
	}
	if len(sel.Questions) == 0 {
		return fmt.Errorf("exam: no cards to ask: %s matched %d card(s)%s", sel.Query, sel.Matched, leftOut(sel.Skipped))
	}

	st, err := a.openStore()
	if err != nil {
		return err
	}
	defer st.Close()

	sess := exam.NewSession(st, sel, *limit, time.Now)
	m := tui.New(ctx, sess, tui.Options{TagMode: mode, Tagger: anki})
	runErr := tui.Run(ctx, m, a.io.In, a.io.Out)

	// The interface used the alternate screen; leave the result in the
	// terminal's scrollback.
	if sess.ExamID() != 0 {
		fmt.Fprintln(a.io.Out, tui.Report(m.Summary()))
		switch n, err := m.Tagged(); {
		case err != nil:
			fmt.Fprintf(a.io.Err, "ankitool: could not tag weak notes: %v\n", err)
		case n > 0:
			fmt.Fprintf(a.io.Out, "Tagged %d note(s) with %q.\n", n, exam.WeakTag)
		}
		fmt.Fprintf(a.io.Out, "Repeat this question order with --seed %d.\n", *seed)
	}
	return runErr
}

// flagSet reports whether the named flag was given on the command line.
func flagSet(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}

// leftOut describes skipped cards, e.g. "; left out: 3 cloze, 1 media".
func leftOut(skipped map[string]int) string {
	if len(skipped) == 0 {
		return ""
	}
	var parts []string
	for _, k := range slices.Sorted(maps.Keys(skipped)) {
		parts = append(parts, fmt.Sprintf("%d %s", skipped[k], k))
	}
	return "; left out: " + strings.Join(parts, ", ")
}
