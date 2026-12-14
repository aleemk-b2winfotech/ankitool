package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"
)

// ErrNotTerminal means the exam was started without an interactive
// terminal, e.g. with input or output redirected.
var ErrNotTerminal = errors.New("an interactive terminal is required (stdin and stdout must be a TTY)")

// CheckTerminal returns ErrNotTerminal unless both in and out are terminals.
func CheckTerminal(in io.Reader, out io.Writer) error {
	if !isTerminal(in) || !isTerminal(out) {
		return ErrNotTerminal
	}
	return nil
}

func isTerminal(v any) bool {
	f, ok := v.(*os.File)
	return ok && term.IsTerminal(f.Fd())
}

// Run shows the exam on the terminal until the user exits, then returns the
// model's error, if any. Cancelling ctx stops the program.
func Run(ctx context.Context, m *Model, in io.Reader, out io.Writer) error {
	p := tea.NewProgram(m, tea.WithContext(ctx), tea.WithInput(in), tea.WithOutput(out))
	if _, err := p.Run(); err != nil {
		return fmt.Errorf("exam interface: %w", err)
	}
	return m.Err()
}
