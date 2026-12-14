package main

import (
	"context"
	"fmt"
	"text/tabwriter"
)

func runDecks(ctx context.Context, a *app, args []string) error {
	fs := newFlags(a, "decks", "")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	c := a.anki()
	if err := c.Check(ctx); err != nil {
		return err
	}
	profile, err := c.ActiveProfile(ctx)
	if err != nil {
		return err
	}
	names, err := c.DeckNames(ctx)
	if err != nil {
		return err
	}
	stats, err := c.DeckStats(ctx, names)
	if err != nil {
		return err
	}
	if profile != "" {
		fmt.Fprintf(a.io.Out, "Profile: %s\n\n", profile)
	}
	tw := tabwriter.NewWriter(a.io.Out, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(tw, "DECK\tNEW\tLEARN\tDUE\tTOTAL\t")
	for _, s := range stats {
		fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%d\t\n", s.Name, s.NewCount, s.LearnCount, s.ReviewCount, s.TotalInDeck)
	}
	return tw.Flush()
}
