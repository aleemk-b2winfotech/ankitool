package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aleemkin/ankitool/internal/mcpserver"
	"github.com/aleemkin/ankitool/internal/store"
)

// runMCP serves MCP over stdin/stdout until stdin closes or ctx is
// cancelled. stdout carries only protocol messages; logs go to stderr.
//
// It does not check Anki at startup: Anki may be started later, and every
// tool call reports its own Anki errors.
func runMCP(ctx context.Context, a *app, args []string) error {
	fset := newFlags(a, "mcp", "")
	if err := parseFlags(fset, args); err != nil {
		return err
	}
	logger := slog.New(slog.NewTextHandler(a.io.Err, &slog.HandlerOptions{Level: slog.LevelInfo}))

	exams := &lazyExams{path: a.cfg.DBPath}
	defer func() {
		if err := exams.Close(); err != nil {
			logger.Error("closing the exam database", "error", err)
		}
	}()

	srv := mcpserver.New(a.anki(), exams,
		mcpserver.WithLogger(logger),
		mcpserver.WithVersion(buildVersion()),
	)
	logger.Info("serving MCP on stdio", "ankiconnect", a.cfg.AnkiURL)

	err := srv.Run(ctx, &mcp.IOTransport{Reader: readCloser(a.io.In), Writer: nopWriteCloser{a.io.Out}})
	switch {
	case ctx.Err() != nil:
		// Interrupted (Ctrl-C, SIGTERM): a normal way to stop.
		return nil
	case err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, mcp.ErrConnectionClosed):
		return fmt.Errorf("mcp: %w", err)
	}
	return nil
}

// readCloser returns r as an io.ReadCloser. A real stdin is closed when the
// server stops, which unblocks a pending read.
func readCloser(r io.Reader) io.ReadCloser {
	if rc, ok := r.(io.ReadCloser); ok {
		return rc
	}
	return io.NopCloser(r)
}

// nopWriteCloser leaves stdout open when the transport closes.
type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

// lazyExams opens the exam database on first use, so `ankitool mcp` starts
// without touching it. A database that does not exist yet is reported as
// empty and is not created. It implements mcpserver.ExamSource.
type lazyExams struct {
	path string

	mu sync.Mutex
	st *store.Store
}

// open returns the store, or nil if the database file does not exist yet.
func (l *lazyExams) open() (*store.Store, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.st != nil {
		return l.st, nil
	}
	if _, err := os.Stat(l.path); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	st, err := store.Open(l.path)
	if err != nil {
		return nil, err
	}
	l.st = st
	return st, nil
}

func (l *lazyExams) RecentExams(ctx context.Context, limit int) ([]store.Exam, error) {
	st, err := l.open()
	if st == nil {
		return nil, err
	}
	return st.RecentExams(ctx, limit)
}

func (l *lazyExams) Answers(ctx context.Context, f store.AnswerFilter) ([]store.Answer, error) {
	st, err := l.open()
	if st == nil {
		return nil, err
	}
	return st.Answers(ctx, f)
}

// Close closes the database if it was opened.
func (l *lazyExams) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.st == nil {
		return nil
	}
	err := l.st.Close()
	l.st = nil
	return err
}
