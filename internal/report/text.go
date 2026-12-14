package report

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode/utf8"
)

// Layout of the text output.
const (
	// width is the terminal width the text output is laid out for.
	width = 80
	// maxRows caps the decks, tags and miss tables in text output; the JSON
	// output always has every row.
	maxRows = 10
	// undefined stands for a value that cannot be computed, such as the
	// score of an exam with no graded answers.
	undefined = "–"
	// ellipsis marks truncated text.
	ellipsis = "…"
	// dateLayout formats times in tables.
	dateLayout = "2006-01-02 15:04"
)

// WriteText writes r for people: plain text laid out for an 80-column
// terminal. A report with Filter.ExamID set is written as the single-exam
// view with every question; any other report as the summary view.
func WriteText(w io.Writer, r Report) error {
	bw := bufio.NewWriter(w)
	tw := &textWriter{w: bw}
	if r.Filter.ExamID != 0 && len(r.Exams) == 1 {
		tw.examView(r)
	} else {
		tw.summaryView(r)
	}
	if tw.err != nil {
		return fmt.Errorf("report: write text: %w", tw.err)
	}
	if err := bw.Flush(); err != nil {
		return fmt.Errorf("report: write text: %w", err)
	}
	return nil
}

// textWriter remembers the first write error so the layout code can stay
// linear.
type textWriter struct {
	w   io.Writer
	err error
}

func (t *textWriter) printf(format string, args ...any) {
	if t.err == nil {
		_, t.err = fmt.Fprintf(t.w, format, args...)
	}
}

func (t *textWriter) println(s string) { t.printf("%s\n", s) }

func (t *textWriter) section(title string) { t.printf("\n%s\n", title) }

func (t *textWriter) table(tb *table) {
	if t.err == nil {
		t.err = tb.write(t.w)
	}
}

func (t *textWriter) summaryView(r Report) {
	if len(r.Exams) == 0 {
		if r.Filter.Deck != "" {
			t.printf("No exams with answers in deck %q.\n", r.Filter.Deck)
		} else {
			t.println("No exams yet. Run `ankitool exam` to take one.")
		}
		return
	}

	t.println(title(r))
	t.println("")
	t.overview(r.Totals.Counts, r.Totals.TotalMs, r.Time)
	t.trend(r.Trend)

	t.section("EXAMS (newest first)")
	tb := newTable(
		col{head: "ID", right: true}, col{head: "STARTED"},
		col{head: "ANS", right: true}, col{head: "SKIP", right: true},
		col{head: "SCORE", right: true}, col{head: "TIME", right: true},
		col{head: "AVG", right: true}, col{head: "QUERY"},
	)
	unfinished := false
	for _, e := range r.Exams {
		id := strconv.FormatInt(e.ID, 10)
		if !e.Finished {
			id += "*"
			unfinished = true
		}
		tb.add(id, e.StartedAt.Format(dateLayout), strconv.Itoa(e.Answers), strconv.Itoa(e.Skipped),
			formatScore(e.Score), formatMs(e.TotalMs), formatMsPtr(e.AverageMs), e.Query)
	}
	t.table(tb)
	if unfinished {
		t.println("* unfinished: interrupted or still running")
	}

	t.knownButMissed(r)
	t.repeatMisses(r.RepeatMisses)
	t.groups("WEAKEST DECKS", "DECK", r.Decks)
	t.groups("WEAKEST TAGS", "TAG", r.Tags)
	t.slowest(r.Time)
}

// title describes what the summary covers.
func title(r Report) string {
	n := len(r.Exams)
	var s string
	switch {
	case r.Filter.Last > 0 && n == 1:
		s = "The most recent exam"
	case r.Filter.Last > 0:
		s = fmt.Sprintf("The %d most recent exams", n)
	case n == 1:
		s = "The only exam"
	default:
		s = fmt.Sprintf("All %d exams", n)
	}
	if r.Filter.Deck != "" {
		s += fmt.Sprintf(" with answers in deck %q (and subdecks)", r.Filter.Deck)
	}
	return s
}

// overview writes the answer counts, score and time lines.
func (t *textWriter) overview(c Counts, totalMs int64, ts TimeStats) {
	t.printf("Answers  %d: %d correct, %d partial, %d wrong, %d skipped\n",
		c.Answers, c.Correct, c.Partial, c.Wrong, c.Skipped)
	if c.Graded == 0 {
		t.printf("Score    %s (nothing graded)\n", undefined)
	} else {
		t.printf("Score    %s over %d graded %s\n", formatScore(c.Score), c.Graded, plural(c.Graded, "answer", "answers"))
	}
	if ts.Questions > 0 {
		t.printf("Time     %s in total; %s average, %s median per question\n",
			formatMs(totalMs), formatMsPtr(ts.AverageMs), formatMsPtr(ts.MedianMs))
	}
}

// trend writes the scores oldest first, wrapped at the terminal width.
func (t *textWriter) trend(tr Trend) {
	if len(tr.Points) < 2 {
		return
	}
	words := make([]string, 0, len(tr.Points)+1)
	for i, p := range tr.Points {
		s := formatScore(p.Score)
		if i < len(tr.Points)-1 {
			s += " ->"
		}
		words = append(words, s)
	}
	if tr.Change != nil {
		words = append(words, fmt.Sprintf("(%s vs previous exam)", formatChange(*tr.Change)))
	}
	for i, line := range wrap(words, width-9) {
		label := ""
		if i == 0 {
			label = "Trend"
		}
		t.printf("%-9s%s\n", label, line)
	}
}

func (t *textWriter) knownButMissed(r Report) {
	t.section(fmt.Sprintf("KNOWN BUT MISSED (interval >= %dd, wrong or partial)", r.MatureIntervalDays))
	switch {
	case r.Totals.Mature == 0:
		t.println("None: no mature cards were asked.")
		return
	case len(r.KnownButMissed) == 0:
		t.printf("None: no mature card was missed (%d %s).\n", r.Totals.Mature, plural(r.Totals.Mature, "answer", "answers"))
		return
	}
	tb := newTable(
		col{head: "IVL", right: true}, col{head: "RESULT"}, col{head: "EXAM", right: true},
		col{head: "DECK", max: 16}, col{head: "QUESTION"},
	)
	for _, q := range r.KnownButMissed[:min(maxRows, len(r.KnownButMissed))] {
		tb.add(formatDays(q.IntervalDays), string(q.Result), strconv.FormatInt(q.ExamID, 10), q.Deck, q.Question)
	}
	t.table(tb)
	t.more(len(r.KnownButMissed), "answers")

	nids := make([]int64, 0, len(r.KnownButMissed))
	for _, q := range r.KnownButMissed {
		nids = append(nids, q.NoteID)
	}
	slices.Sort(nids)
	nids = slices.Compact(nids)
	ids := make([]string, len(nids))
	for i, id := range nids {
		ids[i] = strconv.FormatInt(id, 10)
	}
	t.println("To review them, search in Anki's browser, tag the notes exam-weak and")
	t.println("study them in a filtered deck (search: tag:exam-weak):")
	t.printf("  nid:%s\n", strings.Join(ids, ","))
}

func (t *textWriter) repeatMisses(rm []RepeatMiss) {
	t.section("REPEAT MISSES (wrong or partial in 2+ exams)")
	if len(rm) == 0 {
		t.println("None.")
		return
	}
	tb := newTable(
		col{head: "MISSED", right: true}, col{head: "IVL", right: true},
		col{head: "DECK", max: 16}, col{head: "QUESTION"},
	)
	for _, m := range rm[:min(maxRows, len(rm))] {
		tb.add(fmt.Sprintf("%d of %d", m.Misses, m.Exams), formatDays(m.IntervalDays), m.Deck, m.Question)
	}
	t.table(tb)
	t.more(len(rm), "cards")
}

func (t *textWriter) groups(title, name string, gs []Group) {
	if len(gs) == 0 {
		return
	}
	t.section(title)
	tb := newTable(
		col{head: "SCORE", right: true}, col{head: "ANS", right: true},
		col{head: "MISSED", right: true}, col{head: name},
	)
	for _, g := range gs[:min(maxRows, len(gs))] {
		tb.add(formatScore(g.Score), strconv.Itoa(g.Answers), strconv.Itoa(g.Wrong+g.Partial), g.Name)
	}
	t.table(tb)
	t.more(len(gs), strings.ToLower(name)+"s")
}

func (t *textWriter) slowest(ts TimeStats) {
	if len(ts.Slowest) == 0 {
		return
	}
	t.section("SLOWEST QUESTIONS")
	tb := newTable(
		col{head: "TIME", right: true}, col{head: "RESULT"},
		col{head: "EXAM", right: true}, col{head: "QUESTION"},
	)
	for _, q := range ts.Slowest {
		tb.add(formatMs(q.DurationMs), string(q.Result), strconv.FormatInt(q.ExamID, 10), q.Question)
	}
	t.table(tb)
}

// more notes the rows a capped table left out.
func (t *textWriter) more(total int, what string) {
	if total > maxRows {
		t.printf("%s and %d more %s (use --json for all)\n", ellipsis, total-maxRows, what)
	}
}

func (t *textWriter) examView(r Report) {
	e := r.Exams[0]
	status := "unfinished (interrupted or still running)"
	if e.FinishedAt != nil {
		status = "finished " + e.FinishedAt.Format(dateLayout)
	}
	t.printf("Exam %d, started %s, %s\n\n", e.ID, e.StartedAt.Format(dateLayout), status)
	t.printf("Query    %s\n", truncate(e.Query, width-9))
	if r.Filter.Deck != "" {
		t.printf("Deck     %s (and subdecks)\n", truncate(r.Filter.Deck, width-24))
	}
	t.overview(e.Counts, e.TotalMs, r.Time)

	t.section("QUESTIONS")
	if len(r.Questions) == 0 {
		t.println("No answers recorded.")
	}
	const indent = "     "
	for _, q := range r.Questions {
		head := fmt.Sprintf("%3d. %-8s %6s  ivl %-5s", q.Position, q.Result, formatMs(q.DurationMs), formatDays(q.IntervalDays))
		if q.KnownButMissed {
			head += "  KNOWN BUT MISSED"
		}
		head += "  "
		t.println(head + truncate(q.Deck, width-utf8.RuneCountInString(head)))
		typed := q.Typed
		if strings.TrimSpace(typed) == "" {
			typed = "(nothing typed)"
		}
		const label = 9 // len("correct: ")
		t.printf("%s%-*s%s\n", indent, label, "Q:", truncate(q.Question, width-len(indent)-label))
		t.printf("%s%-*s%s\n", indent, label, "typed:", truncate(typed, width-len(indent)-label))
		t.printf("%s%-*s%s\n", indent, label, "correct:", truncate(q.CorrectAnswer, width-len(indent)-label))
	}

	if len(r.KnownButMissed) > 0 {
		t.knownButMissed(r)
	}
	if len(r.Decks) > 1 {
		t.groups("WEAKEST DECKS", "DECK", r.Decks)
	}
}

// col describes a table column.
type col struct {
	head string
	// right aligns the column to the right (numbers).
	right bool
	// max truncates the column's cells to this many characters; 0 means no
	// limit. The last column is always truncated to fit the terminal width.
	max int
}

// table lays out rows with text/tabwriter. Cells are cleaned of tabs and
// newlines, right-aligned columns are padded beforehand, and the last
// column is truncated so lines fit in width.
type table struct {
	cols []col
	rows [][]string
}

const tablePadding = 2

func newTable(cols ...col) *table { return &table{cols: cols} }

func (tb *table) add(cells ...string) {
	row := make([]string, len(tb.cols))
	for i := range row {
		if i < len(cells) {
			row[i] = cells[i]
		}
		if m := tb.cols[i].max; m > 0 {
			row[i] = truncate(row[i], m)
		} else {
			row[i] = clean(row[i])
		}
	}
	tb.rows = append(tb.rows, row)
}

func (tb *table) write(w io.Writer) error {
	last := len(tb.cols) - 1
	widths := make([]int, len(tb.cols))
	for i, c := range tb.cols {
		widths[i] = utf8.RuneCountInString(c.head)
		for _, row := range tb.rows {
			widths[i] = max(widths[i], utf8.RuneCountInString(row[i]))
		}
	}
	used := 0
	for _, wd := range widths[:last] {
		used += wd + tablePadding
	}
	room := max(width-used, 12)

	var buf strings.Builder
	tw := tabwriter.NewWriter(&buf, 0, 0, tablePadding, ' ', 0)
	line := func(cells []string) {
		var b strings.Builder
		for i, s := range cells {
			switch {
			case i == last:
				b.WriteString(truncate(s, room))
				b.WriteByte('\n')
				continue
			case tb.cols[i].right:
				b.WriteString(strings.Repeat(" ", widths[i]-utf8.RuneCountInString(s)))
				b.WriteString(s)
			default:
				b.WriteString(s)
			}
			b.WriteByte('\t')
		}
		_, _ = io.WriteString(tw, b.String())
	}
	heads := make([]string, len(tb.cols))
	for i, c := range tb.cols {
		heads[i] = c.head
	}
	line(heads)
	for _, row := range tb.rows {
		line(row)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	// An empty last cell leaves the padding of the cell before it.
	out := strings.SplitAfter(buf.String(), "\n")
	for i, l := range out {
		out[i] = strings.TrimRight(l, " \n")
		if l != out[i] && strings.HasSuffix(l, "\n") {
			out[i] += "\n"
		}
	}
	_, err := io.WriteString(w, strings.Join(out, ""))
	return err
}

// clean collapses runs of whitespace, newlines and tabs included, into
// single spaces.
func clean(s string) string { return strings.Join(strings.Fields(s), " ") }

// truncate cleans s and shortens it to at most n characters, marking the
// cut with an ellipsis.
func truncate(s string, n int) string {
	s = clean(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	if n <= 1 {
		return ellipsis
	}
	r := []rune(s)
	return strings.TrimRight(string(r[:n-1]), " ") + ellipsis
}

// wrap joins words with spaces into lines of at most n characters. A word
// longer than n gets a line of its own.
func wrap(words []string, n int) []string {
	var (
		lines []string
		cur   string
	)
	for _, w := range words {
		switch {
		case cur == "":
			cur = w
		case utf8.RuneCountInString(cur)+1+utf8.RuneCountInString(w) <= n:
			cur += " " + w
		default:
			lines = append(lines, cur)
			cur = w
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

// formatScore formats a score as a whole percentage, or undefined for nil.
func formatScore(s *float64) string {
	if s == nil || math.IsNaN(*s) {
		return undefined
	}
	return fmt.Sprintf("%.0f%%", math.Round(*s*100))
}

// formatChange formats a score difference in percentage points.
func formatChange(d float64) string {
	p := math.Round(d * 100)
	switch {
	case p > 0:
		return fmt.Sprintf("+%.0f points", p)
	case p < 0:
		return fmt.Sprintf("%.0f points", p)
	}
	return "no change"
}

// formatMs formats a duration compactly: 42s, 3m05s, 1h02m.
func formatMs(ms int64) string {
	d := (time.Duration(ms) * time.Millisecond).Round(time.Second)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
}

func formatMsPtr(ms *int64) string {
	if ms == nil {
		return undefined
	}
	return formatMs(*ms)
}

// formatDays formats a card interval. Anki stores learning cards' intervals
// as negative seconds; those are shown as "learn".
func formatDays(d int) string {
	if d < 0 {
		return "learn"
	}
	return strconv.Itoa(d) + "d"
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
