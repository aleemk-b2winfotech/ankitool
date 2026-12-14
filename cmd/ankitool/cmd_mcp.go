package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"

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

	exams := store.NewReader(a.cfg.DBPath)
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
