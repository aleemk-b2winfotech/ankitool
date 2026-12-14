package tui

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/aleemkin/ankitool/internal/exam"
)

// SideBySideWidth is the narrowest terminal, in columns, that shows the
// typed and correct answers side by side; narrower terminals stack them.
const SideBySideWidth = 100

var (
	headerStyle = lipgloss.NewStyle().Bold(true)
	labelStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("6"))
	helpStyle   = lipgloss.NewStyle().Faint(true)
	noticeStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	boxStyle    = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1)
)

// View renders the current screen.
func (m *Model) View() tea.View {
	var body string
	switch m.phase {
	case phaseDone:
		body = m.doneView()
	default:
		body = m.questionView()
	}
	v := tea.NewView(body)
	v.AltScreen = true
	v.WindowTitle = "ankitool exam"
	return v
}

func (m *Model) questionView() string {
	q, ok := m.sess.Current()
	if !ok {
		return "Starting exam…"
	}
	var b strings.Builder
	b.WriteString(headerStyle.Render(m.header(q)) + "\n\n")
	b.WriteString(labelStyle.Render("Question") + "\n")
	b.WriteString(wrap(q.Question, m.width) + "\n\n")

	switch m.phase {
	case phaseAnswer:
		b.WriteString(labelStyle.Render("Your answer") + "\n")
		b.WriteString(m.input.View() + "\n\n")
		b.WriteString(helpStyle.Render("ctrl+s reveal answer · enter new line · esc quit"))
	case phaseReveal:
		b.WriteString(m.compare(q.Answer) + "\n\n")
		b.WriteString(helpStyle.Render("1 wrong · 2 partial · 3 correct · s skip · esc quit"))
	}
	if m.notice != "" {
		b.WriteString("\n" + noticeStyle.Render(m.notice))
	}
	return b.String()
}

// header is e.g. "3/20 · Redis · 02:13 elapsed · 27:47 left".
func (m *Model) header(q exam.Question) string {
	parts := []string{fmt.Sprintf("%d/%d", m.sess.Position(), m.sess.Len())}
	if q.Deck != "" {
		parts = append(parts, q.Deck)
	}
	parts = append(parts, clock(m.sess.Elapsed())+" elapsed")
	if left, ok := m.sess.Remaining(); ok {
		parts = append(parts, clock(left)+" left")
	}
	return strings.Join(parts, " · ")
}

// compare shows the typed and the correct answer side by side on wide
// terminals and stacked on narrow ones.
func (m *Model) compare(correct string) string {
	typed := m.typed
	if strings.TrimSpace(typed) == "" {
		typed = helpStyle.Render("(no answer)")
	}
	if m.width >= SideBySideWidth {
		colW := (m.width - 1) / 2
		box := boxStyle.Width(colW)
		left := labelStyle.Render("Your answer") + "\n" + typed
		right := labelStyle.Render("Correct answer") + "\n" + correct
		// Render once to measure, then give both boxes the same height.
		h := max(lipgloss.Height(box.Render(left)), lipgloss.Height(box.Render(right)))
		box = box.Height(h)
		return lipgloss.JoinHorizontal(lipgloss.Top, box.Render(left), " ", box.Render(right))
	}
	w := max(m.width, 20)
	return boxStyle.Width(w).Render(labelStyle.Render("Your answer")+"\n"+typed) + "\n" +
		boxStyle.Width(w).Render(labelStyle.Render("Correct answer")+"\n"+correct)
}

func (m *Model) doneView() string {
	var b strings.Builder
	b.WriteString(headerStyle.Render("Exam over") + "\n\n")
	b.WriteString(Report(m.sess.Summary()) + "\n")
	switch m.tag {
	case tagAsking:
		fmt.Fprintf(&b, "\nTag the %s you got wrong or partly right with %q? [y/N] ", notes(len(m.weak)), exam.WeakTag)
		return b.String()
	case tagWorking:
		fmt.Fprintf(&b, "\nTagging %s with %q…\n", notes(len(m.weak)), exam.WeakTag)
		return b.String()
	case tagDone:
		fmt.Fprintf(&b, "\nTagged %s with %q.\n", notes(len(m.weak)), exam.WeakTag)
	case tagFailed:
		b.WriteString("\n" + noticeStyle.Render("Could not tag notes: "+m.tagErr.Error()) + "\n")
	}
	if m.err != nil {
		b.WriteString("\n" + noticeStyle.Render(m.err.Error()) + "\n")
	}
	b.WriteString("\n" + helpStyle.Render("q or enter to exit"))
	return b.String()
}

// Report describes an exam's outcome in plain text, one fact per line.
func Report(s exam.Summary) string {
	var b strings.Builder
	switch {
	case s.TimedOut:
		fmt.Fprintf(&b, "Exam #%d: time ran out after %s.\n", s.ExamID, clock(s.Elapsed))
	case s.Finished:
		fmt.Fprintf(&b, "Exam #%d finished in %s.\n", s.ExamID, clock(s.Elapsed))
	default:
		fmt.Fprintf(&b, "Exam #%d stopped after %s; it stays unfinished and the answers so far are saved.\n",
			s.ExamID, clock(s.Elapsed))
	}
	if score, ok := s.Score(); ok {
		fmt.Fprintf(&b, "Score: %.0f%% (%d correct, %d partial, %d wrong)\n", score*100, s.Correct, s.Partial, s.Wrong)
	} else {
		b.WriteString("Score: none (nothing graded)\n")
	}
	fmt.Fprintf(&b, "Answered %d of %d questions, skipped %d.\n", s.Answered, s.Questions, s.Skipped)
	if len(s.SkippedCards) > 0 {
		var parts []string
		for _, k := range slices.Sorted(maps.Keys(s.SkippedCards)) {
			parts = append(parts, fmt.Sprintf("%d %s", s.SkippedCards[k], k))
		}
		fmt.Fprintf(&b, "Cards left out (a terminal cannot show them): %s.\n", strings.Join(parts, ", "))
	}
	return strings.TrimRight(b.String(), "\n")
}

// clock formats d as mm:ss, or h:mm:ss from one hour on.
func clock(d time.Duration) string {
	d = d.Round(time.Second)
	h, mnt, s := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, mnt, s)
	}
	return fmt.Sprintf("%02d:%02d", mnt, s)
}

func notes(n int) string {
	if n == 1 {
		return "1 note"
	}
	return fmt.Sprintf("%d notes", n)
}

func wrap(s string, width int) string {
	return lipgloss.NewStyle().Width(max(width, 20)).Render(s)
}
