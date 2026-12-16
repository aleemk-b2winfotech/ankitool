package exam

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/aleemkin/ankitool/internal/ankiconnect"
	"github.com/aleemkin/ankitool/internal/cardtext"
)

// fetchBatch is how many card IDs are sent per cardsInfo request while
// collecting questions, so a large deck is never fetched all at once.
const fetchBatch = 50

// Skip reasons that are not a [cardtext.Kind]. Cards skipped because of
// their content are counted under the kind's name ("cloze", "media", ...).
const (
	// SkipUnsupported counts cards whose template is neither the first card
	// (front → back) nor the second card (back → front) of a note with at
	// least two fields.
	SkipUnsupported = "unsupported-template"
	// SkipEmpty counts cards whose question has no text.
	SkipEmpty = "empty"
)

// ErrNoSource means neither a deck nor a query was given.
var ErrNoSource = errors.New("exam: a deck or a query is required")

// Query combines a deck name and an Anki search into one search. A deck alone
// gives `deck:"NAME"`; a query alone is used as is; both give
// `deck:"NAME" (QUERY)`. The deck name is escaped by
// [ankiconnect.DeckSearch], so it matches literally.
func Query(deck, query string) (string, error) {
	deck, query = strings.TrimSpace(deck), strings.TrimSpace(query)
	switch {
	case deck == "" && query == "":
		return "", ErrNoSource
	case deck == "":
		return query, nil
	}
	d := ankiconnect.DeckSearch(deck)
	if query == "" {
		return d, nil
	}
	return d + " (" + query + ")", nil
}

// Options controls question selection.
type Options struct {
	// Deck and Query select cards; at least one is required (see [Query]).
	Deck  string
	Query string
	// Count is how many questions to draw. It must be at least 1.
	Count int
	// Seed makes the random order reproducible: the same seed and the same
	// matching cards give the same questions.
	Seed uint64
}

// Question is one exam question, with plain-text copies of both sides.
type Question struct {
	CardID   int64
	NoteID   int64
	Deck     string
	NoteType string
	Tags     []string
	// Question and Answer are plain text converted from the note's fields.
	Question string
	Answer   string
	// Card scheduling state at selection time, copied from Anki.
	Interval int
	Reps     int
	Lapses   int
}

// Selection is the result of [Select].
type Selection struct {
	// Query is the Anki search that was run.
	Query string
	// Requested is how many questions were asked for.
	Requested int
	// Matched is how many cards the search found.
	Matched int
	// Inspected is how many of those were fetched and looked at.
	Inspected int
	// Questions are the usable questions, in exam order.
	Questions []Question
	// Skipped counts inspected cards that cannot be asked, by reason: a
	// [cardtext.Kind] name ("cloze", "image-occlusion", "media"),
	// [SkipUnsupported] or [SkipEmpty].
	Skipped map[string]int
}

// Select runs the search described by opts, shuffles the matching cards and
// fetches them in batches until opts.Count usable questions are collected or
// the cards run out. Cards a terminal cannot show are skipped and counted.
func Select(ctx context.Context, anki Anki, opts Options) (Selection, error) {
	if opts.Count < 1 {
		return Selection{}, fmt.Errorf("exam: count must be at least 1, got %d", opts.Count)
	}
	query, err := Query(opts.Deck, opts.Query)
	if err != nil {
		return Selection{}, err
	}
	if err := anki.Check(ctx); err != nil {
		return Selection{}, err
	}
	ids, err := anki.FindCards(ctx, query)
	if err != nil {
		return Selection{}, fmt.Errorf("find cards: %w", err)
	}
	rng := rand.New(rand.NewPCG(opts.Seed, opts.Seed^0x9e3779b97f4a7c15))
	rng.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })

	sel := Selection{Query: query, Requested: opts.Count, Matched: len(ids), Skipped: map[string]int{}}
	for batch := range slices.Chunk(ids, fetchBatch) {
		need := opts.Count - len(sel.Questions)
		if need <= 0 {
			break
		}
		qs, err := fetchQuestions(ctx, anki, batch, need, &sel)
		if err != nil {
			return Selection{}, err
		}
		sel.Questions = append(sel.Questions, qs...)
	}
	return sel, nil
}

// fetchQuestions turns up to need cards of batch into questions, counting
// inspected and skipped cards in sel.
func fetchQuestions(ctx context.Context, anki Anki, batch []int64, need int, sel *Selection) ([]Question, error) {
	cards, err := anki.CardsInfo(ctx, batch)
	if err != nil {
		return nil, fmt.Errorf("fetch cards: %w", err)
	}
	var qs []Question
	for _, c := range cards {
		if len(qs) == need {
			break
		}
		sel.Inspected++
		q, reason := questionFromCard(c)
		if reason != "" {
			sel.Skipped[reason]++
			continue
		}
		qs = append(qs, q)
	}
	if len(qs) == 0 {
		return nil, nil
	}

	noteIDs := make([]int64, 0, len(qs))
	for _, q := range qs {
		if !slices.Contains(noteIDs, q.NoteID) {
			noteIDs = append(noteIDs, q.NoteID)
		}
	}
	notes, err := anki.NotesInfo(ctx, noteIDs)
	if err != nil {
		return nil, fmt.Errorf("fetch notes: %w", err)
	}
	tags := make(map[int64][]string, len(notes))
	for _, n := range notes {
		tags[n.NoteID] = n.Tags
	}
	for i := range qs {
		qs[i].Tags = slices.Clone(tags[qs[i].NoteID])
	}
	return qs, nil
}

// questionFromCard builds a question from a card. It returns a non-empty
// skip reason if the card cannot be asked in a text exam.
func questionFromCard(c ankiconnect.CardInfo) (Question, string) {
	card := cardtext.FromCard(c)
	switch {
	case card.Kind == cardtext.KindCloze || card.Kind == cardtext.KindImageOcclusion:
		return Question{}, card.Kind.String()
	case card.Rendered:
		// Rendered sides carry template text; only field-based cards are asked.
		return Question{}, SkipUnsupported
	case card.Kind != cardtext.KindText:
		return Question{}, card.Kind.String()
	case card.Question == "":
		return Question{}, SkipEmpty
	}
	return Question{
		CardID:   c.CardID,
		NoteID:   c.NoteID,
		Deck:     c.Deck,
		NoteType: c.NoteType,
		Question: card.Question,
		Answer:   card.Answer,
		Interval: c.Interval,
		Reps:     c.Reps,
		Lapses:   c.Lapses,
	}, ""
}
