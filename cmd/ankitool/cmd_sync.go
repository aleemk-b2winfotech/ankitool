package main

import (
	"context"
	"fmt"
)

func runSync(ctx context.Context, a *app, args []string) error {
	fs := newFlags(a, "sync", "")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	c := a.anki()
	if err := c.Check(ctx); err != nil {
		return err
	}
	if err := c.Sync(ctx); err != nil {
		return fmt.Errorf("sync failed: %w (if Anki shows a dialog, resolve it there)", err)
	}
	fmt.Fprintln(a.io.Out, "Synced.")
	return nil
}
