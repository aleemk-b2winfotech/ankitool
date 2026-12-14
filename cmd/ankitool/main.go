// Command ankitool is a terminal companion for Anki: it runs written exams
// from your decks, analyses the results, and serves an MCP server so AI
// agents can read your decks and add cards one at a time.
//
// Anki stays in charge of spaced repetition. ankitool talks to Anki only
// through the AnkiConnect add-on and never changes scheduling.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], streams{In: os.Stdin, Out: os.Stdout, Err: os.Stderr}, os.Getenv)
	stop()
	os.Exit(code)
}
