package main

import (
	"context"
	"fmt"

	"github.com/aleemkin/ankitool/internal/notetype"
)

func runSetup(ctx context.Context, a *app, args []string) error {
	fs := newFlags(a, "setup", "")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	c := a.anki()
	if err := c.Check(ctx); err != nil {
		return err
	}
	before, err := notetype.Install(ctx, c)
	if err != nil {
		return err
	}
	switch before {
	case notetype.Missing:
		fmt.Fprintf(a.io.Out, "Created note type %q.\n", notetype.Name)
	case notetype.Different:
		fmt.Fprintf(a.io.Out, "Updated note type %q to ankitool's version (templates and CSS; fields unchanged).\n", notetype.Name)
	default:
		fmt.Fprintf(a.io.Out, "Note type %q is up to date.\n", notetype.Name)
	}
	return nil
}
