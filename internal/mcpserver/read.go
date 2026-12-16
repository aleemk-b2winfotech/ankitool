package mcpserver

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aleemkin/ankitool/internal/ankiconnect"
	"github.com/aleemkin/ankitool/internal/cardtext"
)

// Limits on tool inputs.
const (
	defaultFindLimit   = 20
	maxFindLimit       = 50
	defaultReviews     = 20
	maxReviews         = 100
	maxLapseCards      = 10
	maxQueryLen        = 1000
	daysAheadForWindow = 7
)

// noInput is the input of tools that take no arguments.
type noInput struct{}

// deckCounts are today's counts for a deck, as shown in Anki's deck list.
// They respect the deck's daily limits.
type deckCounts struct {
	New   int `json:"new" jsonschema:"new cards available today"`
	Learn int `json:"learn" jsonschema:"cards in learning due today"`
	Due   int `json:"due" jsonschema:"review cards due today"`
	Total int `json:"total" jsonschema:"all cards in the deck"`
}

type deckEntry struct {
	Name string `json:"name"`
	deckCounts
}

type listDecksOutput struct {
	Decks []deckEntry `json:"decks"`
}

func (s *Server) listDecks(ctx context.Context, _ *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, listDecksOutput, error) {
	names, err := s.anki.DeckNames(ctx)
	if err != nil {
		return nil, listDecksOutput{}, ankiError(err)
	}
	out := listDecksOutput{Decks: []deckEntry{}}
	if len(names) == 0 {
		return nil, out, nil
	}
	stats, err := s.anki.DeckStats(ctx, names)
	if err != nil {
		return nil, listDecksOutput{}, ankiError(err)
	}
	for _, st := range stats {
		out.Decks = append(out.Decks, deckEntry{Name: st.Name, deckCounts: countsOf(st)})
	}
	return nil, out, nil
}

func countsOf(st ankiconnect.DeckStats) deckCounts {
	return deckCounts{New: st.NewCount, Learn: st.LearnCount, Due: st.ReviewCount, Total: st.TotalInDeck}
}

type deckInput struct {
	Deck string `json:"deck" jsonschema:"exact deck name as returned by list_decks, e.g. Redis::Persistence"`
}

type lapseCard struct {
	CardID   int64  `json:"card_id"`
	Question string `json:"question" jsonschema:"question text, at most 200 characters"`
	Lapses   int    `json:"lapses" jsonschema:"times the card was forgotten after being learned"`
	Interval int    `json:"interval" jsonschema:"current interval in days; negative values are seconds (learning)"`
}

type deckScheduleOutput struct {
	Deck  string     `json:"deck"`
	Today deckCounts `json:"today" jsonschema:"today's counts as shown in Anki's deck list (limited by daily limits)"`
	// The following counts ignore daily limits.
	DueToday       int         `json:"due_today" jsonschema:"cards due today, including overdue and learning cards (is:due)"`
	DueWithin7Days int         `json:"due_within_7_days" jsonschema:"review cards due within the next 7 days, including overdue (prop:due<=7)"`
	NewCards       int         `json:"new_cards" jsonschema:"all new cards not yet studied (is:new)"`
	MostLapses     []lapseCard `json:"most_lapses" jsonschema:"up to 10 cards with the most lapses, most first"`
}

// requireDeck checks that deck is non-empty and exists in Anki.
func (s *Server) requireDeck(ctx context.Context, deck string) error {
	if strings.TrimSpace(deck) == "" {
		return invalidf("deck is required; call list_decks for the deck names")
	}
	names, err := s.anki.DeckNames(ctx)
	if err != nil {
		return ankiError(err)
	}
	if !slices.Contains(names, deck) {
		return invalidf("deck %q does not exist; call list_decks for the exact deck names", deck)
	}
	return nil
}

func (s *Server) deckSchedule(ctx context.Context, _ *mcp.CallToolRequest, in deckInput) (*mcp.CallToolResult, deckScheduleOutput, error) {
	var zero deckScheduleOutput
	if err := s.requireDeck(ctx, in.Deck); err != nil {
		return nil, zero, err
	}
	out := deckScheduleOutput{Deck: in.Deck, MostLapses: []lapseCard{}}

	stats, err := s.anki.DeckStats(ctx, []string{in.Deck})
	if err != nil {
		return nil, zero, ankiError(err)
	}
	for _, st := range stats {
		if st.Name == in.Deck {
			out.Today = countsOf(st)
		}
	}

	scope := ankiconnect.DeckSearch(in.Deck)
	counts := []struct {
		query string
		dst   *int
	}{
		{scope + " is:due", &out.DueToday},
		{scope + " prop:due<=" + strconv.Itoa(daysAheadForWindow), &out.DueWithin7Days},
		{scope + " is:new", &out.NewCards},
	}
	for _, c := range counts {
		ids, err := s.anki.FindCards(ctx, c.query)
		if err != nil {
			return nil, zero, ankiError(err)
		}
		*c.dst = len(ids)
	}

	ids, err := s.anki.FindCards(ctx, scope+" prop:lapses>0")
	if err != nil {
		return nil, zero, ankiError(err)
	}
	cards, err := s.anki.CardsInfo(ctx, ids)
	if err != nil {
		return nil, zero, ankiError(err)
	}
	cards = slices.DeleteFunc(cards, func(c ankiconnect.CardInfo) bool { return c.Lapses <= 0 })
	slices.SortStableFunc(cards, func(a, b ankiconnect.CardInfo) int {
		return cmp.Or(cmp.Compare(b.Lapses, a.Lapses), cmp.Compare(a.CardID, b.CardID))
	})
	for _, c := range cards[:min(maxLapseCards, len(cards))] {
		out.MostLapses = append(out.MostLapses, lapseCard{
			CardID:   c.CardID,
			Question: cardtext.Shorten(cardtext.FromCard(c).Question, previewLen),
			Lapses:   c.Lapses,
			Interval: c.Interval,
		})
	}
	return nil, out, nil
}

type findCardsInput struct {
	Query string `json:"query" jsonschema:"Anki search query, e.g. deck:\"Redis\" tag:aof is:due"`
	Limit int    `json:"limit,omitempty" jsonschema:"maximum number of cards to return: 1 to 50, default 20"`
}

type cardSummary struct {
	CardID   int64  `json:"card_id"`
	Deck     string `json:"deck"`
	Question string `json:"question" jsonschema:"question text, at most 200 characters"`
	State    string `json:"state" jsonschema:"queue: new, learning, review, day-learning, suspended, buried or preview"`
	Interval int    `json:"interval" jsonschema:"current interval in days; negative values are seconds (learning)"`
	Due      int64  `json:"due" jsonschema:"Anki's raw due value: position for new cards, day number for review cards, Unix time for learning cards"`
	Lapses   int    `json:"lapses"`
}

type findCardsOutput struct {
	Total int           `json:"total" jsonschema:"number of cards matching the query"`
	Cards []cardSummary `json:"cards" jsonschema:"the first matches, at most limit"`
}

// limit validates an optional count argument: 0 means def, otherwise it must
// be in [1, maxN].
func limit(name string, n, def, maxN int) (int, error) {
	switch {
	case n == 0:
		return def, nil
	case n < 0 || n > maxN:
		return 0, invalidf("%s must be between 1 and %d (default %d)", name, maxN, def)
	}
	return n, nil
}

func (s *Server) findCards(ctx context.Context, _ *mcp.CallToolRequest, in findCardsInput) (*mcp.CallToolResult, findCardsOutput, error) {
	var zero findCardsOutput
	q := strings.TrimSpace(in.Query)
	if q == "" {
		return nil, zero, invalidf("query is required, e.g. deck:\"Redis\" or tag:aof")
	}
	if len(q) > maxQueryLen {
		return nil, zero, invalidf("query is too long (at most %d bytes)", maxQueryLen)
	}
	n, err := limit("limit", in.Limit, defaultFindLimit, maxFindLimit)
	if err != nil {
		return nil, zero, err
	}
	ids, err := s.anki.FindCards(ctx, q)
	if err != nil {
		return nil, zero, ankiError(err)
	}
	out := findCardsOutput{Total: len(ids), Cards: []cardSummary{}}
	cards, err := s.anki.CardsInfo(ctx, ids[:min(n, len(ids))])
	if err != nil {
		return nil, zero, ankiError(err)
	}
	for _, c := range cards {
		out.Cards = append(out.Cards, cardSummary{
			CardID:   c.CardID,
			Deck:     c.Deck,
			Question: cardtext.Shorten(cardtext.FromCard(c).Question, previewLen),
			State:    queueWord(c.Queue),
			Interval: c.Interval,
			Due:      c.Due,
			Lapses:   c.Lapses,
		})
	}
	return nil, out, nil
}

type readCardInput struct {
	CardID  int64 `json:"card_id" jsonschema:"card ID from find_cards or deck_schedule"`
	Reviews int   `json:"reviews,omitempty" jsonschema:"how many recent reviews to return: 1 to 100, default 20"`
}

type reviewEntry struct {
	Time     string  `json:"time" jsonschema:"when the card was answered (RFC 3339, UTC)"`
	Ease     string  `json:"ease" jsonschema:"button pressed: Again, Hard, Good, Easy (Manual for a manual reschedule)"`
	Kind     string  `json:"kind" jsonschema:"learn, review, relearn, filtered or manual"`
	Interval int     `json:"interval" jsonschema:"interval after this review in days; negative values are seconds"`
	Seconds  float64 `json:"seconds" jsonschema:"time taken to answer, in seconds"`
}

type readCardOutput struct {
	CardID      int64            `json:"card_id"`
	NoteID      int64            `json:"note_id"`
	Deck        string           `json:"deck"`
	NoteType    string           `json:"model" jsonschema:"note type name"`
	Tags        []string         `json:"tags"`
	Question    string           `json:"question" jsonschema:"question side as plain text"`
	Answer      string           `json:"answer" jsonschema:"answer side as plain text"`
	OtherFields []cardtext.Field `json:"other_fields,omitempty" jsonschema:"further non-empty fields of the note, in order"`
	Type        string           `json:"type" jsonschema:"new, learning, review or relearning"`
	Queue       string           `json:"queue" jsonschema:"new, learning, review, day-learning, suspended, buried or preview"`
	Interval    int              `json:"interval" jsonschema:"current interval in days; negative values are seconds (learning)"`
	Due         int64            `json:"due" jsonschema:"Anki's raw due value: position for new cards, day number for review cards, Unix time for learning cards"`
	Factor      int              `json:"factor" jsonschema:"ease factor in permille (2500 means 250%)"`
	Reps        int              `json:"reps" jsonschema:"number of reviews"`
	Lapses      int              `json:"lapses" jsonschema:"times the card was forgotten after being learned"`
	ReviewCount int              `json:"review_count" jsonschema:"number of entries in the card's review log"`
	Reviews     []reviewEntry    `json:"reviews" jsonschema:"most recent reviews, newest first"`
}

func (s *Server) readCard(ctx context.Context, _ *mcp.CallToolRequest, in readCardInput) (*mcp.CallToolResult, readCardOutput, error) {
	var zero readCardOutput
	if in.CardID <= 0 {
		return nil, zero, invalidf("card_id is required; get one from find_cards")
	}
	nrev, err := limit("reviews", in.Reviews, defaultReviews, maxReviews)
	if err != nil {
		return nil, zero, err
	}
	cards, err := s.anki.CardsInfo(ctx, []int64{in.CardID})
	if err != nil {
		return nil, zero, ankiError(err)
	}
	// AnkiConnect returns an empty object for unknown IDs.
	if len(cards) == 0 || cards[0].CardID != in.CardID {
		return nil, zero, invalidf("card %d does not exist; use find_cards to get card IDs", in.CardID)
	}
	c := cards[0]

	tags := []string{}
	notes, err := s.anki.NotesInfo(ctx, []int64{c.NoteID})
	if err != nil {
		return nil, zero, ankiError(err)
	}
	if len(notes) > 0 && notes[0].Tags != nil {
		tags = notes[0].Tags
	}

	revlog, err := s.anki.ReviewsOfCards(ctx, []int64{c.CardID})
	if err != nil {
		return nil, zero, ankiError(err)
	}
	all := revlog[c.CardID]
	reviews := make([]reviewEntry, 0, min(nrev, len(all)))
	for i := len(all) - 1; i >= 0 && len(reviews) < nrev; i-- {
		r := all[i]
		reviews = append(reviews, reviewEntry{
			Time:     rfc3339(time.UnixMilli(r.ID)),
			Ease:     easeWord(r.Ease),
			Kind:     reviewKindWord(r.Type),
			Interval: r.Interval,
			Seconds:  math.Round(float64(r.TimeMs)/100) / 10,
		})
	}

	card := cardtext.FromCard(c)
	return nil, readCardOutput{
		CardID:      c.CardID,
		NoteID:      c.NoteID,
		Deck:        c.Deck,
		NoteType:    c.NoteType,
		Tags:        tags,
		Question:    card.Question,
		Answer:      card.Answer,
		OtherFields: card.Other,
		Type:        cardTypeWord(c.Type),
		Queue:       queueWord(c.Queue),
		Interval:    c.Interval,
		Due:         c.Due,
		Factor:      c.Factor,
		Reps:        c.Reps,
		Lapses:      c.Lapses,
		ReviewCount: len(all),
		Reviews:     reviews,
	}, nil
}
