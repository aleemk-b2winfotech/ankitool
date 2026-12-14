package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/aleemkin/ankitool/internal/ankiconnect"
	"github.com/aleemkin/ankitool/internal/config"
	"github.com/aleemkin/ankitool/internal/store"
)

// Exit codes. Scripts may rely on these.
const (
	exitOK          = 0
	exitError       = 1
	exitUsage       = 2
	exitUnreachable = 3 // AnkiConnect not reachable, timed out, or not AnkiConnect
)

type streams struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

// app carries what every command needs. Commands receive it instead of
// reaching for globals, which keeps them testable.
type app struct {
	cfg config.Config
	io  streams
}

// anki returns a client for the configured AnkiConnect endpoint.
func (a *app) anki() *ankiconnect.Client { return ankiconnect.New(a.cfg.AnkiURL, a.cfg.AnkiKey) }

// openStore opens the exam database. The caller must close it.
func (a *app) openStore() (*store.Store, error) { return store.Open(a.cfg.DBPath) }

type command struct {
	name    string
	summary string
	run     func(ctx context.Context, a *app, args []string) error
}

// commands lists every subcommand. Each one lives in its own cmd_<name>.go.
func commands() []command {
	return []command{
		{"decks", "List decks with today's new, learning and due counts", runDecks},
		{"exam", "Take a written exam drawn from your cards", runExam},
		{"report", "Analyse past exams", runReport},
		{"setup", "Create or update the \"Basic (long answer)\" note type", runSetup},
		{"sync", "Sync Anki with its sync server", runSync},
		{"port", "Show (or stop) the program holding AnkiConnect's port", runPort},
		{"mcp", "Serve MCP over stdio for AI agents", runMCP},
		{"version", "Print the version", runVersion},
	}
}

// usageError marks errors caused by bad command-line input (exit code 2).
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func usagef(format string, args ...any) error { return usageError{fmt.Sprintf(format, args...)} }

func run(ctx context.Context, args []string, s streams, getenv func(string) string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printUsage(s.Out)
		return exitOK
	}
	var cmd *command
	for _, c := range commands() {
		if c.name == args[0] {
			cmd = &c
			break
		}
	}
	if cmd == nil {
		fmt.Fprintf(s.Err, "ankitool: unknown command %q\n\n", args[0])
		printUsage(s.Err)
		return exitUsage
	}

	cfg, err := config.FromEnv(getenv)
	if err != nil {
		fmt.Fprintf(s.Err, "ankitool: %v\n", err)
		return exitUsage
	}
	a := &app{cfg: cfg, io: s}
	return exitCode(s.Err, cmd.run(ctx, a, args[1:]))
}

// exitCode prints err with a hint and maps it to an exit code.
func exitCode(w io.Writer, err error) int {
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	fmt.Fprintf(w, "ankitool: %v\n", err)
	var (
		ue  usageError
		nac *ankiconnect.NotAnkiConnectError
	)
	switch {
	case errors.As(err, &ue):
		return exitUsage
	case errors.Is(err, ankiconnect.ErrUnreachable):
		fmt.Fprintln(w, "hint: start Anki with the AnkiConnect add-on, or run `ankitool port` to see what holds the port")
		return exitUnreachable
	case errors.As(err, &nac):
		fmt.Fprintln(w, "hint: run `ankitool port` to see which program holds the port")
		return exitUnreachable
	case errors.Is(err, ankiconnect.ErrTimeout):
		return exitUnreachable
	case ankiconnect.IsAuthError(err):
		fmt.Fprintf(w, "hint: set %s to AnkiConnect's apiKey\n", config.EnvKey)
	}
	return exitError
}

func printUsage(w io.Writer) {
	var b strings.Builder
	b.WriteString("ankitool: written exams and an MCP server for your Anki decks\n\n")
	b.WriteString("Usage:\n  ankitool <command> [flags]\n\nCommands:\n")
	for _, c := range commands() {
		fmt.Fprintf(&b, "  %-8s %s\n", c.name, c.summary)
	}
	fmt.Fprintf(&b, "\nRun `ankitool <command> -h` for a command's flags.\n\nEnvironment:\n")
	fmt.Fprintf(&b, "  %-16s AnkiConnect URL (default %s)\n", config.EnvURL, ankiconnect.DefaultURL)
	fmt.Fprintf(&b, "  %-16s AnkiConnect apiKey, if you set one\n", config.EnvKey)
	fmt.Fprintf(&b, "  %-16s exam database path (default ~/.local/share/ankitool/exams.db)\n", config.EnvDB)
	_, _ = io.WriteString(w, b.String())
}

// newFlags returns a FlagSet that reports errors instead of exiting and
// prints help to the command's stderr.
func newFlags(a *app, name, usage string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(a.io.Err)
	fs.Usage = func() {
		fmt.Fprintf(a.io.Err, "Usage: ankitool %s %s\n", name, usage)
		fs.PrintDefaults()
	}
	return fs
}

// parseFlags parses args and turns flag errors into usage errors. It
// rejects leftover positional arguments.
func parseFlags(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return usageError{err.Error()}
	}
	if fs.NArg() > 0 {
		return usagef("%s: unexpected argument %q", fs.Name(), fs.Arg(0))
	}
	return nil
}

// flagGiven reports whether the named flag was set on the command line, as
// opposed to holding its default value.
func flagGiven(fs *flag.FlagSet, name string) bool {
	given := false
	fs.Visit(func(f *flag.Flag) { given = given || f.Name == name })
	return given
}
