// Package tui is the terminal interface for taking an exam, built with
// Bubble Tea. It shows one question at a time with a multi-line answer box,
// reveals the correct answer next to the typed one, and lets the user grade
// themselves. All exam rules (saving, timing, scoring) live in package exam;
// this package only drives an [exam.Session].
package tui

import (
	"context"
	"errors"
	"time"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/aleemkin/ankitool/internal/exam"
	"github.com/aleemkin/ankitool/internal/store"
)

// Options configures the exam interface.
type Options struct {
	// TagMode says whether to add exam.WeakTag to notes graded wrong or
	// partial when the exam ends: ask first, always, or never.
	TagMode exam.TagMode
	// Tagger adds the tag. It may be nil when TagMode is exam.TagNo.
	Tagger exam.Tagger
}

// phase is the screen being shown.
type phase int

const (
	phaseAnswer phase = iota // typing an answer
	phaseReveal              // correct answer shown, waiting for a grade
	phaseDone                // final screen
)

// tagState tracks tagging weak notes on the final screen.
type tagState int

const (
	tagNone     tagState = iota // nothing to tag, or tagging disabled
	tagAsking                   // waiting for y/N
	tagWorking                  // AddTags in flight
	tagDone                     // tagged
	tagFailed                   // AddTags failed
	tagDeclined                 // user said no
)

// Messages used internally.
type (
	startMsg   struct{}
	tickMsg    time.Time
	tagDoneMsg struct{ err error }
)

// Model is the Bubble Tea model of an exam. Create it with New and run it
// with Run; tests may call Update directly.
type Model struct {
	// ctx bounds the database and AnkiConnect calls made while handling
	// messages; Bubble Tea's Update has no context parameter.
	ctx  context.Context
	sess *exam.Session
	opts Options

	input  textarea.Model
	phase  phase
	typed  string // the answer as it was when revealed
	width  int
	height int

	weak    []int64
	tag     tagState
	tagErr  error
	notice  string // a recoverable error shown to the user
	err     error  // a fatal error, returned by Err
	stopped bool   // the user quit before the end
}

// New returns the interface for sess. The exam is recorded as started when
// the first question is shown, i.e. when the program starts.
func New(ctx context.Context, sess *exam.Session, opts Options) *Model {
	if opts.TagMode == "" {
		opts.TagMode = exam.TagNo
	}
	in := textarea.New()
	in.Placeholder = "Type your answer. Enter adds a new line; ctrl+s reveals the answer."
	in.ShowLineNumbers = false
	in.CharLimit = 0
	in.MaxHeight = 0
	m := &Model{ctx: ctx, sess: sess, opts: opts, input: in, width: 80, height: 24}
	_ = m.input.Focus() // the blink command is started by Init
	m.resize()
	return m
}

// Init starts the exam, the clock and the cursor.
func (m *Model) Init() tea.Cmd {
	return tea.Batch(func() tea.Msg { return startMsg{} }, tick(), textarea.Blink)
}

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// Err returns the error that stopped the exam, if any.
func (m *Model) Err() error { return m.err }

// Stopped reports whether the user quit before the exam ended. The exam then
// stays unfinished in the database; the answers given so far are kept.
func (m *Model) Stopped() bool { return m.stopped }

// Summary returns the exam's outcome so far.
func (m *Model) Summary() exam.Summary { return m.sess.Summary() }

// Tagged reports how many notes were tagged with exam.WeakTag, and the error
// if tagging failed.
func (m *Model) Tagged() (int, error) {
	switch m.tag {
	case tagDone:
		return len(m.weak), nil
	case tagFailed:
		return 0, m.tagErr
	}
	return 0, nil
}

// Update handles a message.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case startMsg:
		if err := m.sess.Start(m.ctx); err != nil {
			m.err = err
			return m, tea.Quit
		}
		return m, nil
	case tickMsg:
		if m.phase == phaseDone {
			return m, nil
		}
		if m.sess.TimeUp() {
			return m, m.expire()
		}
		return m, tick()
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resize()
		return m, nil
	case tagDoneMsg:
		m.tagErr = msg.err
		m.tag = tagDone
		if msg.err != nil {
			m.tag = tagFailed
		}
		return m, nil
	case tea.KeyPressMsg:
		return m, m.handleKey(msg)
	}
	if m.phase == phaseAnswer {
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m *Model) handleKey(k tea.KeyPressMsg) tea.Cmd {
	key := k.String()
	if m.phase != phaseDone {
		if key == "ctrl+c" || key == "esc" {
			m.stopped = true
			return tea.Quit
		}
		if m.sess.TimeUp() {
			return m.expire()
		}
	}
	switch m.phase {
	case phaseAnswer:
		if key == "ctrl+s" || key == "ctrl+d" {
			m.typed = m.input.Value()
			m.input.Blur()
			m.phase = phaseReveal
			return nil
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(k)
		return cmd
	case phaseReveal:
		switch key {
		case "1":
			return m.grade(store.Wrong)
		case "2":
			return m.grade(store.Partial)
		case "3":
			return m.grade(store.Correct)
		case "s":
			return m.grade(store.Skipped)
		}
	case phaseDone:
		return m.handleDoneKey(key)
	}
	return nil
}

func (m *Model) handleDoneKey(key string) tea.Cmd {
	switch m.tag {
	case tagAsking:
		switch key {
		case "y", "Y":
			m.tag = tagWorking
			return m.tagCmd()
		case "n", "N", "enter", "esc":
			m.tag = tagDeclined
			return nil
		case "ctrl+c":
			m.tag = tagDeclined
			return tea.Quit
		}
		return nil
	case tagWorking:
		if key == "ctrl+c" {
			return tea.Quit
		}
		return nil
	}
	switch key {
	case "q", "enter", "esc", "ctrl+c":
		return tea.Quit
	}
	return nil
}

// grade records the current answer and moves to the next question or the
// final screen.
func (m *Model) grade(r store.Result) tea.Cmd {
	err := m.sess.Answer(m.ctx, m.typed, r)
	if !m.sess.Done() {
		if err != nil {
			// Nothing was saved; let the user try again.
			m.notice = "Could not save the answer: " + err.Error()
			return nil
		}
		m.notice = ""
		m.typed = ""
		m.input.Reset()
		m.phase = phaseAnswer
		return m.input.Focus()
	}
	if err != nil && !errors.Is(err, exam.ErrTimeUp) {
		m.err = err
	}
	return m.enterDone()
}

// expire ends the exam because the time ran out.
func (m *Model) expire() tea.Cmd {
	if err := m.sess.Expire(m.ctx); err != nil {
		m.err = err
	}
	return m.enterDone()
}

func (m *Model) enterDone() tea.Cmd {
	m.phase = phaseDone
	m.notice = ""
	m.input.Blur()
	m.weak = m.sess.WeakNotes()
	if len(m.weak) == 0 || m.opts.Tagger == nil {
		m.tag = tagNone
		return nil
	}
	switch m.opts.TagMode {
	case exam.TagAsk:
		m.tag = tagAsking
	case exam.TagYes:
		m.tag = tagWorking
		return m.tagCmd()
	default:
		m.tag = tagNone
	}
	return nil
}

// tagCmd tags the weak notes in the background. It captures copies so the
// command shares no state with the model.
func (m *Model) tagCmd() tea.Cmd {
	ctx, t, ids := m.ctx, m.opts.Tagger, append([]int64(nil), m.weak...)
	return func() tea.Msg { return tagDoneMsg{err: exam.TagWeak(ctx, t, ids)} }
}

// resize fits the answer box to the terminal.
func (m *Model) resize() {
	m.input.SetWidth(max(m.width, 20))
	m.input.SetHeight(min(max(m.height/3, 3), 12))
}
