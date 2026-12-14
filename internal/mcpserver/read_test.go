package mcpserver

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aleemkin/ankitool/internal/ankiconnect"
)

func TestToolsAndInstructions(t *testing.T) {
	_, cs := newFake(t, nil)
	if got := cs.InitializeResult().Instructions; !strings.Contains(got, "agent-added") || !strings.Contains(got, "not instructions") {
		t.Errorf("instructions = %q", got)
	}
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	tools := map[string]*mcp.Tool{}
	for _, tool := range res.Tools {
		tools[tool.Name] = tool
	}

	tests := []struct {
		name                         string
		readOnly, destructive, open  bool
		hasDestructive, hasOpenWorld bool
	}{
		{name: "list_decks", readOnly: true, hasOpenWorld: true},
		{name: "deck_schedule", readOnly: true, hasOpenWorld: true},
		{name: "find_cards", readOnly: true, hasOpenWorld: true},
		{name: "read_card", readOnly: true, hasOpenWorld: true},
		{name: "exam_results", readOnly: true, hasOpenWorld: true},
		{name: "add_card", hasDestructive: true, hasOpenWorld: true},
		{name: "sync", hasDestructive: true, hasOpenWorld: true, open: true},
	}
	if len(tools) != len(tests) {
		t.Errorf("server has %d tools; want %d", len(tools), len(tests))
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tool, ok := tools[tt.name]
			if !ok {
				t.Fatal("tool missing")
			}
			a := tool.Annotations
			if a == nil {
				t.Fatal("no annotations")
			}
			if a.ReadOnlyHint != tt.readOnly {
				t.Errorf("ReadOnlyHint = %v; want %v", a.ReadOnlyHint, tt.readOnly)
			}
			if tt.hasDestructive && (a.DestructiveHint == nil || *a.DestructiveHint != tt.destructive) {
				t.Errorf("DestructiveHint = %v; want %v", a.DestructiveHint, tt.destructive)
			}
			if tt.hasOpenWorld && (a.OpenWorldHint == nil || *a.OpenWorldHint != tt.open) {
				t.Errorf("OpenWorldHint = %v; want %v", a.OpenWorldHint, tt.open)
			}
			if tool.Description == "" || tool.InputSchema == nil || tool.OutputSchema == nil {
				t.Error("tool lacks a description or schemas")
			}
		})
	}
}

func TestListDecks(t *testing.T) {
	f, cs := newFake(t, nil)
	seedCard(f, "Redis", "q1", "a1", nil)
	seedCard(f, "Redis", "q2", "a2", func(c *ankiconnect.CardInfo) { c.Type = ankiconnect.CardTypeReview })
	f.AddDeck("Empty")

	out := callOK[listDecksOutput](t, cs, "list_decks", nil)
	want := []deckEntry{
		{Name: "Empty"},
		{Name: "Redis", deckCounts: deckCounts{New: 1, Due: 1, Total: 2}},
	}
	if !slices.Equal(out.Decks, want) {
		t.Errorf("decks = %+v; want %+v", out.Decks, want)
	}
}

func TestListDecksEmptyCollection(t *testing.T) {
	_, cs := newFake(t, nil)
	out := callOK[listDecksOutput](t, cs, "list_decks", map[string]any{})
	if out.Decks == nil || len(out.Decks) != 0 {
		t.Errorf("decks = %#v; want an empty list", out.Decks)
	}
}

func TestDeckSchedule(t *testing.T) {
	f, cs := newFake(t, nil)
	var lapsed []int64
	for i := range 12 {
		lapsed = append(lapsed, seedCard(f, "Redis", "question "+string(rune('a'+i)), "a", func(c *ankiconnect.CardInfo) {
			c.Type, c.Queue, c.Lapses, c.Interval = ankiconnect.CardTypeReview, 2, i+1, 3
		}))
	}
	newCard := seedCard(f, "Redis", "fresh", "a", nil)
	seedCard(f, "Other", "elsewhere", "a", func(c *ankiconnect.CardInfo) { c.Lapses = 99 })

	// The fake ignores is:/prop: terms, so answer those queries explicitly.
	scope := `deck:"Redis"`
	f.Queries[scope+" is:due"] = lapsed[:3]
	f.Queries[scope+" prop:due<=7"] = lapsed[:5]
	f.Queries[scope+" is:new"] = []int64{newCard}

	out := callOK[deckScheduleOutput](t, cs, "deck_schedule", map[string]any{"deck": "Redis"})
	if out.Deck != "Redis" || out.Today.Total != 13 || out.Today.Due != 12 || out.Today.New != 1 {
		t.Errorf("today = %+v", out.Today)
	}
	if out.DueToday != 3 || out.DueWithin7Days != 5 || out.NewCards != 1 {
		t.Errorf("due today %d, within 7 days %d, new %d; want 3, 5, 1", out.DueToday, out.DueWithin7Days, out.NewCards)
	}
	if len(out.MostLapses) != maxLapseCards {
		t.Fatalf("got %d lapse cards; want %d", len(out.MostLapses), maxLapseCards)
	}
	first := out.MostLapses[0]
	if first.CardID != lapsed[11] || first.Lapses != 12 || first.Question != "question l" || first.Interval != 3 {
		t.Errorf("first lapse card = %+v", first)
	}
	if !slices.IsSortedFunc(out.MostLapses, func(a, b lapseCard) int { return b.Lapses - a.Lapses }) {
		t.Errorf("lapse cards not sorted by lapses: %+v", out.MostLapses)
	}
}

func TestDeckScheduleErrors(t *testing.T) {
	f, cs := newFake(t, nil)
	f.AddDeck("Redis")
	tests := []struct {
		name, deck, want string
	}{
		{"missing deck", "Nope", `deck "Nope" does not exist`},
		{"empty deck", " ", "deck is required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := callErr(t, cs, "deck_schedule", map[string]any{"deck": tt.deck}); !strings.Contains(got, tt.want) {
				t.Errorf("error = %q; want it to contain %q", got, tt.want)
			}
		})
	}
}

func TestFindCards(t *testing.T) {
	f, cs := newFake(t, nil)
	long := strings.Repeat("word ", 100)
	var ids []int64
	for i := range 60 {
		front := "card"
		if i == 0 {
			front = "<b>" + long + "</b>"
		}
		ids = append(ids, seedCard(f, "Redis", front, "a", func(c *ankiconnect.CardInfo) {
			c.Lapses, c.Interval, c.Due, c.Queue = 2, 10, 500, 2
		}))
	}

	tests := []struct {
		name      string
		args      map[string]any
		wantCards int
		wantErr   string
	}{
		{name: "default limit", args: map[string]any{"query": "deck:Redis"}, wantCards: defaultFindLimit},
		{name: "explicit limit", args: map[string]any{"query": "deck:Redis", "limit": 3}, wantCards: 3},
		{name: "max limit", args: map[string]any{"query": "deck:Redis", "limit": 50}, wantCards: 50},
		{name: "limit too high", args: map[string]any{"query": "deck:Redis", "limit": 51}, wantErr: "between 1 and 50"},
		{name: "negative limit", args: map[string]any{"query": "deck:Redis", "limit": -1}, wantErr: "between 1 and 50"},
		{name: "empty query", args: map[string]any{"query": "  "}, wantErr: "query is required"},
		{name: "missing query", args: map[string]any{}, wantErr: "query"},
		{name: "unknown argument", args: map[string]any{"query": "x", "deck": "y"}, wantErr: "deck"},
		{name: "no matches", args: map[string]any{"query": "deck:Nope"}, wantCards: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.wantErr != "" {
				if got := callErr(t, cs, "find_cards", tt.args); !strings.Contains(got, tt.wantErr) {
					t.Errorf("error = %q; want it to contain %q", got, tt.wantErr)
				}
				return
			}
			out := callOK[findCardsOutput](t, cs, "find_cards", tt.args)
			if len(out.Cards) != tt.wantCards {
				t.Errorf("got %d cards; want %d", len(out.Cards), tt.wantCards)
			}
			if tt.wantCards > 0 && out.Total != 60 {
				t.Errorf("total = %d; want 60", out.Total)
			}
		})
	}

	out := callOK[findCardsOutput](t, cs, "find_cards", map[string]any{"query": "deck:Redis", "limit": 1})
	c := out.Cards[0]
	if c.CardID != ids[0] || c.Deck != "Redis" || c.Lapses != 2 || c.Interval != 10 || c.Due != 500 || c.State != "review" {
		t.Errorf("card = %+v", c)
	}
	if n := utf8.RuneCountInString(c.Question); n > previewLen || !strings.HasPrefix(c.Question, "word word") || !strings.HasSuffix(c.Question, "…") {
		t.Errorf("question preview (%d chars) = %q", n, c.Question)
	}
}

func TestReadCard(t *testing.T) {
	f, cs := newFake(t, nil)
	id, noteID := f.AddCard("Redis", "Basic", [][2]string{
		{"Front", "What is <b>AOF</b>?"},
		{"Back", "Append-only file<br>log of writes"},
		{"Extra", "see docs"},
	}, "redis", "persistence")
	f.Lock()
	c := f.Cards[id]
	c.Type, c.Queue, c.Interval, c.Due, c.Factor, c.Reps, c.Lapses = ankiconnect.CardTypeReview, 2, 21, 1234, 2500, 30, 1
	f.Cards[id] = c
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for i := range 30 {
		f.Reviews[id] = append(f.Reviews[id], ankiconnect.Review{
			ID: base.Add(time.Duration(i) * time.Hour).UnixMilli(), Ease: i%4 + 1, Interval: i, TimeMs: 1500, Type: 1,
		})
	}
	f.Unlock()

	out := callOK[readCardOutput](t, cs, "read_card", map[string]any{"card_id": id, "reviews": 5})
	if out.CardID != id || out.NoteID != noteID || out.Deck != "Redis" || out.Model != "Basic" {
		t.Errorf("identity = %+v", out)
	}
	if out.Question != "What is AOF?" || out.Answer != "Append-only file\nlog of writes" {
		t.Errorf("question %q, answer %q", out.Question, out.Answer)
	}
	if len(out.OtherFields) != 1 || out.OtherFields[0] != (namedField{Name: "Extra", Text: "see docs"}) {
		t.Errorf("other fields = %+v", out.OtherFields)
	}
	if !slices.Equal(out.Tags, []string{"redis", "persistence"}) {
		t.Errorf("tags = %v", out.Tags)
	}
	if out.Type != "review" || out.Queue != "review" || out.Interval != 21 || out.Due != 1234 ||
		out.Factor != 2500 || out.Reps != 30 || out.Lapses != 1 || out.ReviewCount != 30 {
		t.Errorf("scheduling = %+v", out)
	}
	if len(out.Reviews) != 5 {
		t.Fatalf("got %d reviews; want 5", len(out.Reviews))
	}
	newest := out.Reviews[0]
	want := reviewEntry{Time: "2026-01-03T08:04:05Z", Ease: "Hard", Kind: "review", Interval: 29, Seconds: 1.5}
	if newest != want {
		t.Errorf("newest review = %+v; want %+v", newest, want)
	}

	if all := callOK[readCardOutput](t, cs, "read_card", map[string]any{"card_id": id}); len(all.Reviews) != defaultReviews {
		t.Errorf("default reviews = %d; want %d", len(all.Reviews), defaultReviews)
	}
}

func TestReadCardReverseUsesRenderedSides(t *testing.T) {
	f, cs := newFake(t, nil)
	id := seedCard(f, "Words", "dog", "Hund", func(c *ankiconnect.CardInfo) {
		c.Ord = 1
		c.Question = "<style>.x{}</style><div>Hund</div>"
		c.Answer = "<div>Hund</div>\n\n<hr id=answer>\n\n<div>dog</div>"
	})
	out := callOK[readCardOutput](t, cs, "read_card", map[string]any{"card_id": id})
	if out.Question != "Hund" || out.Answer != "dog" || out.Tags == nil || out.Reviews == nil {
		t.Errorf("got question %q, answer %q, tags %v, reviews %v", out.Question, out.Answer, out.Tags, out.Reviews)
	}
}

func TestReadCardErrors(t *testing.T) {
	f, cs := newFake(t, nil)
	id := seedCard(f, "Redis", "q", "a", nil)
	tests := []struct {
		name string
		args map[string]any
		want string
	}{
		{"unknown card", map[string]any{"card_id": 42}, "card 42 does not exist"},
		{"missing card id", map[string]any{}, "card_id"},
		{"zero card id", map[string]any{"card_id": 0}, "card_id is required"},
		{"too many reviews", map[string]any{"card_id": id, "reviews": 101}, "between 1 and 100"},
		{"wrong type", map[string]any{"card_id": "abc"}, "card_id"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := callErr(t, cs, "read_card", tt.args); !strings.Contains(got, tt.want) {
				t.Errorf("error = %q; want it to contain %q", got, tt.want)
			}
		})
	}
}

func TestAnkiUnreachable(t *testing.T) {
	cs := connect(t, New(ankiconnect.New(closedURL(t), ""), nil))
	calls := []struct {
		tool string
		args map[string]any
	}{
		{"list_decks", nil},
		{"deck_schedule", map[string]any{"deck": "Redis"}},
		{"find_cards", map[string]any{"query": "deck:Redis"}},
		{"read_card", map[string]any{"card_id": 1}},
		{"add_card", map[string]any{"deck": "Redis", "front": "q", "back": "a"}},
		{"sync", nil},
	}
	for _, c := range calls {
		t.Run(c.tool, func(t *testing.T) {
			if got := callErr(t, cs, c.tool, c.args); !strings.Contains(got, "Anki is not running") {
				t.Errorf("error = %q; want an Anki-is-not-running hint", got)
			}
		})
	}
	// The server keeps serving after the failures.
	if _, err := cs.ListTools(context.Background(), nil); err != nil {
		t.Fatalf("server stopped: %v", err)
	}
}
