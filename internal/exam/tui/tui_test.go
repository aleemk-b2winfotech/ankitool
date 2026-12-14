package tui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/aleemkin/ankitool/internal/ankiconnect/ankiconnecttest"
	"github.com/aleemkin/ankitool/internal/exam"
	"github.com/aleemkin/ankitool/internal/store"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

type harness struct {
	t   *testing.T
	m   *Model
	st  *store.Store
	clk *fakeClock
	f   *ankiconnecttest.Fake
}

// newHarness starts an exam over three cards seeded in a fake Anki.
func newHarness(t *testing.T, limit time.Duration, opts Options) *harness {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	f := ankiconnecttest.New(t)
	var qs []exam.Question
	for i, qa := range [][2]string{{"What is AOF?", "Append-only file"}, {"Hash slots?", "16384"}, {"Default port?", "6379"}} {
		cardID, noteID := f.AddCard("Redis", "Basic", [][2]string{{"Front", qa[0]}, {"Back", qa[1]}})
		qs = append(qs, exam.Question{CardID: cardID, NoteID: noteID, Deck: "Redis", Question: qa[0], Answer: qa[1], Reps: i})
	}
	sel := exam.Selection{Query: `deck:"Redis"`, Requested: 3, Questions: qs, Skipped: map[string]int{"cloze": 2}}
	clk := &fakeClock{t: time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)}
	if opts.Tagger == nil {
		opts.Tagger = f.Client()
	}
	m := New(context.Background(), exam.NewSession(st, sel, limit, clk.now), opts)
	h := &harness{t: t, m: m, st: st, clk: clk, f: f}
	if cmd := m.Init(); cmd == nil || m.Err() != nil {
		t.Fatalf("Init: cmd %v, err %v", cmd, m.Err())
	}
	return h
}

func (h *harness) send(msg tea.Msg) tea.Cmd {
	h.t.Helper()
	_, cmd := h.m.Update(msg)
	return cmd
}

func keyMsg(k string) tea.KeyPressMsg {
	switch k {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	}
	if c, ok := strings.CutPrefix(k, "ctrl+"); ok {
		return tea.KeyPressMsg{Code: rune(c[0]), Mod: tea.ModCtrl}
	}
	r := []rune(k)[0]
	return tea.KeyPressMsg{Code: r, Text: k}
}

func (h *harness) press(k string) tea.Cmd {
	h.t.Helper()
	return h.send(keyMsg(k))
}

// typeText types s; "\n" presses Enter.
func (h *harness) typeText(s string) {
	h.t.Helper()
	for _, r := range s {
		if r == '\n' {
			h.press("enter")
		} else {
			h.press(string(r))
		}
	}
}

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;:?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)`)

func (h *harness) view() string {
	return ansiRE.ReplaceAllString(h.m.View().Content, "")
}

func (h *harness) answers() []store.Answer {
	h.t.Helper()
	as, err := h.st.Answers(context.Background(), store.AnswerFilter{ExamIDs: []int64{h.m.sess.ExamID()}})
	if err != nil {
		h.t.Fatal(err)
	}
	return as
}

func (h *harness) exam() store.Exam {
	h.t.Helper()
	e, err := h.st.Exam(context.Background(), h.m.sess.ExamID())
	if err != nil {
		h.t.Fatal(err)
	}
	return e
}

func countCalls(f *ankiconnecttest.Fake, action string) int {
	f.Lock()
	defer f.Unlock()
	n := 0
	for _, c := range f.Calls {
		if c == action {
			n++
		}
	}
	return n
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestExamFlow(t *testing.T) {
	h := newHarness(t, 0, Options{TagMode: exam.TagNo})
	if h.m.sess.ExamID() == 0 {
		t.Fatal("exam not started when the first question was shown")
	}
	v := h.view()
	for _, want := range []string{"1/3", "Redis", "elapsed", "What is AOF?", "Your answer"} {
		if !strings.Contains(v, want) {
			t.Fatalf("first screen lacks %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "Append-only file") || strings.Contains(v, " left") {
		t.Fatalf("answer or time limit shown too early:\n%s", v)
	}

	// Enter adds a new line; 1, 2, 3 and s are ordinary text while typing.
	h.typeText("a log\nof writes 123 s")
	if got := h.m.input.Value(); got != "a log\nof writes 123 s" {
		t.Fatalf("textarea value = %q", got)
	}
	if h.m.phase != phaseAnswer || len(h.answers()) != 0 {
		t.Fatal("typing digits graded the question")
	}
	h.clk.advance(30 * time.Second)
	h.press("ctrl+s")
	if h.m.phase != phaseReveal || !strings.Contains(h.view(), "Append-only file") || !strings.Contains(h.view(), "Correct answer") {
		t.Fatalf("ctrl+s did not reveal the answer:\n%s", h.view())
	}
	h.press("x") // not a grade key: ignored
	h.press("3")

	if h.m.phase != phaseAnswer || h.m.input.Value() != "" || !strings.Contains(h.view(), "2/3") {
		t.Fatalf("did not move to question 2:\n%s", h.view())
	}
	h.typeText("16k")
	h.press("ctrl+d") // alternative reveal key
	h.press("2")
	h.press("ctrl+s") // reveal with no answer typed
	if !strings.Contains(h.view(), "(no answer)") {
		t.Fatalf("empty answer not marked:\n%s", h.view())
	}
	h.press("s")

	if h.m.phase != phaseDone {
		t.Fatal("not on the final screen after the last question")
	}
	as := h.answers()
	if len(as) != 3 {
		t.Fatalf("saved %d answers; want 3", len(as))
	}
	if as[0].Typed != "a log\nof writes 123 s" || as[0].Result != store.Correct || as[0].Duration != 30*time.Second {
		t.Fatalf("answer 1 = %+v", as[0])
	}
	if as[1].Typed != "16k" || as[1].Result != store.Partial || as[2].Result != store.Skipped || as[2].Typed != "" {
		t.Fatalf("answers 2-3 = %+v", as[1:])
	}
	if !h.exam().Finished() {
		t.Fatal("exam not finished")
	}
	v = h.view()
	for _, want := range []string{"Exam over", "Score: 75%", "1 correct, 1 partial, 0 wrong", "skipped 1", "2 cloze"} {
		if !strings.Contains(v, want) {
			t.Fatalf("final screen lacks %q:\n%s", want, v)
		}
	}
	if h.press("x") != nil {
		t.Fatal("unrelated key on the final screen did something")
	}
	if !isQuit(h.press("q")) {
		t.Fatal("q on the final screen did not quit")
	}
	if h.m.Stopped() || h.m.Err() != nil {
		t.Fatalf("stopped %v, err %v", h.m.Stopped(), h.m.Err())
	}
}

func TestQuitEarly(t *testing.T) {
	for _, k := range []string{"esc", "ctrl+c"} {
		t.Run(k, func(t *testing.T) {
			h := newHarness(t, 0, Options{TagMode: exam.TagYes})
			h.press("ctrl+s")
			h.press("1")
			h.typeText("half")
			if !isQuit(h.press(k)) {
				t.Fatalf("%s did not quit", k)
			}
			if !h.m.Stopped() {
				t.Fatal("Stopped() = false")
			}
			if h.exam().Finished() {
				t.Fatal("exam finished although the user quit")
			}
			if n := len(h.answers()); n != 1 {
				t.Fatalf("saved %d answers; want 1", n)
			}
			if n, _ := h.m.Tagged(); n != 0 || countCalls(h.f, "addTags") != 0 {
				t.Fatal("notes tagged after quitting early")
			}
		})
	}
}

func TestTimeLimit(t *testing.T) {
	h := newHarness(t, time.Minute, Options{TagMode: exam.TagNo})
	if v := h.view(); !strings.Contains(v, "01:00 left") {
		t.Fatalf("remaining time not shown:\n%s", v)
	}
	h.clk.advance(20 * time.Second)
	if cmd := h.send(tickMsg(h.clk.t)); cmd == nil {
		t.Fatal("tick did not schedule the next tick")
	}
	if v := h.view(); !strings.Contains(v, "00:20 elapsed") || !strings.Contains(v, "00:40 left") {
		t.Fatalf("clock not updated:\n%s", v)
	}
	h.press("ctrl+s")
	h.press("1")

	h.clk.advance(45 * time.Second)
	h.send(tickMsg(h.clk.t))
	if h.m.phase != phaseDone {
		t.Fatal("exam not over when the time ran out")
	}
	if !h.exam().Finished() || !h.m.Summary().TimedOut {
		t.Fatal("timed-out exam not finished")
	}
	if v := h.view(); !strings.Contains(v, "time ran out") || !strings.Contains(v, "Score: 0%") {
		t.Fatalf("final screen:\n%s", v)
	}
	if n := len(h.answers()); n != 1 {
		t.Fatalf("saved %d answers; want 1", n)
	}
}

func TestTimeRunsOutWhileTyping(t *testing.T) {
	h := newHarness(t, time.Minute, Options{TagMode: exam.TagNo})
	h.typeText("slow")
	h.clk.advance(2 * time.Minute)
	h.press("ctrl+s")
	if h.m.phase != phaseDone || len(h.answers()) != 0 {
		t.Fatalf("phase %v, %d answers; want the final screen and none saved", h.m.phase, len(h.answers()))
	}
}

func TestTagWeak(t *testing.T) {
	tests := []struct {
		mode    exam.TagMode
		keys    []string
		tagged  bool
		prompts bool
	}{
		{exam.TagAsk, []string{"y"}, true, true},
		{exam.TagAsk, []string{"n"}, false, true},
		{exam.TagAsk, []string{"enter"}, false, true},
		{exam.TagYes, nil, true, false},
		{exam.TagNo, nil, false, false},
	}
	for _, tt := range tests {
		t.Run(string(tt.mode)+"/"+strings.Join(tt.keys, ""), func(t *testing.T) {
			h := newHarness(t, 0, Options{TagMode: tt.mode})
			var cmd tea.Cmd
			for _, grade := range []string{"1", "3", "2"} {
				h.press("ctrl+s")
				cmd = h.press(grade)
			}
			if got := strings.Contains(h.view(), "[y/N]"); got != tt.prompts {
				t.Fatalf("prompt shown = %v; want %v:\n%s", got, tt.prompts, h.view())
			}
			for _, k := range tt.keys {
				cmd = h.press(k)
			}
			if cmd != nil {
				h.send(cmd()) // run the tagging command, deliver its result
			}
			weak := []int64{h.m.sess.WeakNotes()[0], h.m.sess.WeakNotes()[1]}
			h.f.Lock()
			for _, id := range weak {
				if got := slices.Contains(h.f.Notes[id].Tags, exam.WeakTag); got != tt.tagged {
					t.Errorf("note %d tagged = %v; want %v", id, got, tt.tagged)
				}
			}
			for id, n := range h.f.Notes {
				if !slices.Contains(weak, id) && slices.Contains(n.Tags, exam.WeakTag) {
					t.Errorf("correctly answered note %d was tagged", id)
				}
			}
			h.f.Unlock()
			n, err := h.m.Tagged()
			if err != nil || (n == 2) != tt.tagged {
				t.Fatalf("Tagged() = %d, %v", n, err)
			}
			if tt.tagged && !strings.Contains(h.view(), `Tagged 2 notes with "exam-weak"`) {
				t.Fatalf("final screen:\n%s", h.view())
			}
		})
	}
}

type failingTagger struct{}

func (failingTagger) AddTags(context.Context, []int64, []string) error {
	return errors.New("anki closed")
}

func TestTagWeakFailure(t *testing.T) {
	h := newHarness(t, 0, Options{TagMode: exam.TagYes, Tagger: failingTagger{}})
	var cmd tea.Cmd
	for range 3 {
		h.press("ctrl+s")
		cmd = h.press("1")
	}
	h.send(cmd())
	if _, err := h.m.Tagged(); err == nil || !strings.Contains(h.view(), "Could not tag notes") {
		t.Fatalf("tag failure not reported:\n%s", h.view())
	}
}

func TestLayout(t *testing.T) {
	tests := []struct {
		width      int
		sideBySide bool
	}{
		{SideBySideWidth + 20, true},
		{SideBySideWidth, true},
		{SideBySideWidth - 1, false},
		{60, false},
	}
	for _, tt := range tests {
		h := newHarness(t, 0, Options{})
		h.send(tea.WindowSizeMsg{Width: tt.width, Height: 40})
		h.typeText("my answer")
		h.press("ctrl+s")
		lines := strings.Split(h.view(), "\n")
		same := slices.ContainsFunc(lines, func(l string) bool {
			return strings.Contains(l, "Your answer") && strings.Contains(l, "Correct answer")
		})
		if same != tt.sideBySide {
			t.Errorf("width %d: side by side = %v; want %v:\n%s", tt.width, same, tt.sideBySide, h.view())
		}
		for i, l := range lines {
			if w := len([]rune(l)); w > tt.width {
				t.Errorf("width %d: line %d is %d columns wide: %q", tt.width, i, w, l)
			}
		}
	}
}

func TestStartFailure(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m := New(context.Background(), exam.NewSession(st, exam.Selection{}, 0, time.Now), Options{})
	if cmd := m.Init(); !isQuit(cmd) || !errors.Is(m.Err(), exam.ErrNoQuestions) {
		t.Fatalf("err = %v", m.Err())
	}
}

func TestReport(t *testing.T) {
	tests := []struct {
		name string
		sum  exam.Summary
		want []string
	}{
		{
			name: "finished",
			sum: exam.Summary{ExamID: 4, Questions: 4, Answered: 4, Tally: store.Tally{Correct: 2, Partial: 1, Wrong: 0, Skipped: 1},
				Elapsed: 83 * time.Second, Finished: true, SkippedCards: map[string]int{"media": 1, "cloze": 3}},
			want: []string{"Exam #4 finished in 01:23.", "Score: 83% (2 correct, 1 partial, 0 wrong)",
				"Answered 4 of 4 questions, skipped 1.", "3 cloze, 1 media"},
		},
		{
			name: "timed out",
			sum:  exam.Summary{ExamID: 5, Questions: 9, Answered: 1, Tally: store.Tally{Wrong: 1}, Elapsed: time.Hour + 2*time.Second, Finished: true, TimedOut: true},
			want: []string{"Exam #5: time ran out after 1:00:02.", "Score: 0%"},
		},
		{
			name: "stopped",
			sum:  exam.Summary{ExamID: 6, Questions: 9, Answered: 1, Tally: store.Tally{Skipped: 1}},
			want: []string{"stays unfinished", "Score: none"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Report(tt.sum)
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("Report lacks %q:\n%s", w, got)
				}
			}
		})
	}
}

func TestCheckTerminal(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, c := range []struct {
		in  io.Reader
		out io.Writer
	}{
		{strings.NewReader(""), &bytes.Buffer{}},
		{f, f},
	} {
		if err := CheckTerminal(c.in, c.out); !errors.Is(err, ErrNotTerminal) {
			t.Fatalf("CheckTerminal(%T, %T) = %v; want ErrNotTerminal", c.in, c.out, err)
		}
	}
}

func TestRunWithScriptedInput(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	sel := exam.Selection{Query: "deck:D", Requested: 2, Questions: []exam.Question{
		{CardID: 1, NoteID: 1, Question: "q1", Answer: "a1"},
		{CardID: 2, NoteID: 2, Question: "q2", Answer: "a2"},
	}}
	sess := exam.NewSession(st, sel, 0, time.Now)
	m := New(context.Background(), sess, Options{TagMode: exam.TagNo})
	// Type an answer, reveal with ctrl+s (0x13), grade; twice; then quit.
	in := strings.NewReader("hi\x133" + "yo\x131" + "q")
	var out bytes.Buffer
	if err := Run(context.Background(), m, in, &out); err != nil {
		t.Fatal(err)
	}
	sum := m.Summary()
	if !sum.Finished || sum.Correct != 1 || sum.Wrong != 1 || m.Stopped() {
		t.Fatalf("summary = %+v, stopped %v", sum, m.Stopped())
	}
	as, err := st.Answers(context.Background(), store.AnswerFilter{ExamIDs: []int64{sess.ExamID()}})
	if err != nil || len(as) != 2 || as[0].Typed != "hi" || as[1].Typed != "yo" {
		t.Fatalf("answers = %+v, %v", as, err)
	}
}
