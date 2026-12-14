package exam

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/aleemkin/ankitool/internal/ankiconnect"
	"github.com/aleemkin/ankitool/internal/ankiconnect/ankiconnecttest"
)

func TestQuery(t *testing.T) {
	tests := []struct {
		name, deck, query, want string
		err                     error
	}{
		{name: "deck only", deck: "Redis", want: `deck:"Redis"`},
		{name: "query only", query: "prop:ivl>=21", want: "prop:ivl>=21"},
		{name: "both", deck: "Redis", query: "rated:7:1 OR tag:exam-weak", want: `deck:"Redis" (rated:7:1 OR tag:exam-weak)`},
		{name: "subdeck with spaces", deck: "Go::Error handling", want: `deck:"Go::Error handling"`},
		{name: "quote in deck", deck: `My "best" deck`, want: `deck:"My \"best\" deck"`},
		{name: "wildcards in deck", deck: `a_b*c\d`, want: `deck:"a\_b\*c\\d"`},
		{name: "trimmed", deck: "  Redis ", query: "  ", want: `deck:"Redis"`},
		{name: "neither", err: ErrNoSource},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Query(tt.deck, tt.query)
			if !errors.Is(err, tt.err) {
				t.Fatalf("err = %v; want %v", err, tt.err)
			}
			if got != tt.want {
				t.Fatalf("Query(%q, %q) = %q; want %q", tt.deck, tt.query, got, tt.want)
			}
		})
	}
}

func basic(q, a string) [][2]string { return [][2]string{{"Front", q}, {"Back", a}} }

// setOrd changes a seeded card's template index.
func setOrd(f *ankiconnecttest.Fake, cardID int64, ord int) {
	f.Lock()
	defer f.Unlock()
	c := f.Cards[cardID]
	c.Ord = ord
	f.Cards[cardID] = c
}

func countCalls(f *ankiconnecttest.Fake, action string) int {
	f.Lock()
	defer f.Unlock()
	n := 0
	for _, c := range f.Calls {
		if c == action {
			n++
		}
	}
	return n
}

func TestSelectDrawsRequestedCount(t *testing.T) {
	f := ankiconnecttest.New(t)
	for i := range 30 {
		f.AddCard("Redis", "Basic", basic(fmt.Sprintf("<b>Q%d</b>", i), fmt.Sprintf("A%d<br>line 2", i)), "redis", "t2")
	}
	f.AddCard("Other", "Basic", basic("other q", "other a"))

	sel, err := Select(context.Background(), f.Client(), Options{Deck: "Redis", Count: 20, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	if sel.Query != `deck:"Redis"` || sel.Matched != 30 || sel.Requested != 20 || sel.Inspected != 20 {
		t.Fatalf("query %q matched %d requested %d inspected %d", sel.Query, sel.Matched, sel.Requested, sel.Inspected)
	}
	if len(sel.Questions) != 20 {
		t.Fatalf("got %d questions; want 20", len(sel.Questions))
	}
	seen := map[int64]bool{}
	for _, q := range sel.Questions {
		if seen[q.CardID] {
			t.Fatalf("card %d drawn twice", q.CardID)
		}
		seen[q.CardID] = true
		if q.Deck != "Redis" || !slices.Equal(q.Tags, []string{"redis", "t2"}) {
			t.Fatalf("question %+v: wrong deck or tags", q)
		}
		var n int
		if _, err := fmt.Sscanf(q.Question, "Q%d", &n); err != nil {
			t.Fatalf("question text %q is not plain text", q.Question)
		}
		if want := fmt.Sprintf("A%d\nline 2", n); q.Answer != want {
			t.Fatalf("answer %q; want %q", q.Answer, want)
		}
	}
}

func TestSelectIsReproducibleAndShuffled(t *testing.T) {
	f := ankiconnecttest.New(t)
	for i := range 40 {
		f.AddCard("Go", "Basic", basic(fmt.Sprintf("q%d", i), "a"))
	}
	order := func(seed uint64) []int64 {
		sel, err := Select(context.Background(), f.Client(), Options{Deck: "Go", Count: 40, Seed: seed})
		if err != nil {
			t.Fatal(err)
		}
		ids := make([]int64, len(sel.Questions))
		for i, q := range sel.Questions {
			ids[i] = q.CardID
		}
		return ids
	}
	a, b, c := order(7), order(7), order(8)
	if !slices.Equal(a, b) {
		t.Fatal("same seed gave different orders")
	}
	if slices.Equal(a, c) {
		t.Fatal("different seeds gave the same order")
	}
	if slices.IsSorted(a) {
		t.Fatal("cards were not shuffled")
	}
}

func TestSelectFetchesInBatches(t *testing.T) {
	f := ankiconnecttest.New(t)
	for i := range 3 * fetchBatch {
		f.AddCard("Big", "Basic", basic(fmt.Sprintf("q%d", i), "a"))
	}
	if _, err := Select(context.Background(), f.Client(), Options{Deck: "Big", Count: 5, Seed: 3}); err != nil {
		t.Fatal(err)
	}
	if n := countCalls(f, "cardsInfo"); n != 1 {
		t.Fatalf("cardsInfo called %d times for 5 of %d cards; want 1", n, 3*fetchBatch)
	}
	if n := countCalls(f, "notesInfo"); n != 1 {
		t.Fatalf("notesInfo called %d times; want 1", n)
	}
}

func TestSelectSkipsUnsupportedCards(t *testing.T) {
	f := ankiconnecttest.New(t)
	ctx := context.Background()
	f.AddCard("D", "Basic", basic("plain q", "plain a"))
	rev, _ := f.AddCard("D", "Basic (and reversed card)", basic("front side", "back side"))
	setOrd(f, rev, 1)
	f.AddCard("D", "Cloze", [][2]string{{"Text", "Redis is {{c1::single-threaded}}"}, {"Back Extra", ""}})
	f.AddCard("D", "Image Occlusion", [][2]string{{"Occlusion", "x"}, {"Image", `<img src="a.png">`}})
	f.AddCard("D", "Basic", basic(`<img src="diagram.png">`, "a diagram"))
	f.AddCard("D", "Basic", basic("[sound:word.mp3]", "a word"))
	third, _ := f.AddCard("D", "Three sides", [][2]string{{"A", "a"}, {"B", "b"}, {"C", "c"}})
	setOrd(f, third, 2)
	f.AddCard("D", "Single", [][2]string{{"Only", "lonely field"}})
	f.AddCard("D", "Basic", basic("<div> </div>", "empty question"))

	sel, err := Select(ctx, f.Client(), Options{Deck: "D", Count: 20, Seed: 42})
	if err != nil {
		t.Fatal(err)
	}
	if sel.Matched != 9 || sel.Inspected != 9 {
		t.Fatalf("matched %d inspected %d; want 9 and 9", sel.Matched, sel.Inspected)
	}
	wantSkipped := map[string]int{
		"cloze":           1,
		"image-occlusion": 1,
		"media":           2,
		SkipUnsupported:   2,
		SkipEmpty:         1,
	}
	if !maps.Equal(sel.Skipped, wantSkipped) {
		t.Fatalf("skipped = %v; want %v", sel.Skipped, wantSkipped)
	}
	got := map[string]string{}
	for _, q := range sel.Questions {
		got[q.Question] = q.Answer
	}
	want := map[string]string{"plain q": "plain a", "back side": "front side"}
	if !maps.Equal(got, want) {
		t.Fatalf("questions = %v; want %v (reversed card swaps sides)", got, want)
	}
}

func TestSelectCombinedQuery(t *testing.T) {
	f := ankiconnecttest.New(t)
	mature, _ := f.AddCard("Redis", "Basic", basic("mature", "a"))
	f.AddCard("Redis", "Basic", basic("young", "a"))
	// The fake cannot evaluate prop:, so the expected result is given.
	f.Queries[`deck:"Redis" (prop:ivl>=21)`] = []int64{mature}

	sel, err := Select(context.Background(), f.Client(), Options{Deck: "Redis", Query: "prop:ivl>=21", Count: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(sel.Questions) != 1 || sel.Questions[0].CardID != mature {
		t.Fatalf("questions = %+v; want only the mature card", sel.Questions)
	}
}

func TestSelectFewerCardsThanRequested(t *testing.T) {
	f := ankiconnecttest.New(t)
	f.AddCard("Small", "Basic", basic("q1", "a1"))
	f.AddCard("Small", "Basic", basic("q2", "a2"))
	sel, err := Select(context.Background(), f.Client(), Options{Query: "deck:Small", Count: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(sel.Questions) != 2 {
		t.Fatalf("got %d questions; want 2", len(sel.Questions))
	}

	sel, err = Select(context.Background(), f.Client(), Options{Deck: "Missing", Count: 10})
	if err != nil || len(sel.Questions) != 0 || sel.Matched != 0 {
		t.Fatalf("missing deck: sel %+v, err %v", sel, err)
	}
}

type downAnki struct{ Anki }

func (downAnki) Check(context.Context) error {
	return &ankiconnect.UnreachableError{URL: "http://127.0.0.1:1", Err: errors.New("refused")}
}

func TestSelectErrors(t *testing.T) {
	ctx := context.Background()
	if _, err := Select(ctx, downAnki{}, Options{Deck: "D", Count: 0}); err == nil {
		t.Fatal("count 0: no error")
	}
	if _, err := Select(ctx, downAnki{}, Options{Count: 5}); !errors.Is(err, ErrNoSource) {
		t.Fatalf("no deck or query: err = %v; want ErrNoSource", err)
	}
	if _, err := Select(ctx, downAnki{}, Options{Deck: "D", Count: 5}); !errors.Is(err, ankiconnect.ErrUnreachable) {
		t.Fatalf("Anki down: err = %v; want ErrUnreachable", err)
	}
}

func TestParseTagMode(t *testing.T) {
	for _, s := range []string{"ask", "yes", "no"} {
		if m, err := ParseTagMode(s); err != nil || string(m) != s {
			t.Fatalf("ParseTagMode(%q) = %q, %v", s, m, err)
		}
	}
	if _, err := ParseTagMode("maybe"); err == nil {
		t.Fatal("ParseTagMode(maybe): no error")
	}
}

func TestTagWeak(t *testing.T) {
	f := ankiconnecttest.New(t)
	_, n1 := f.AddCard("D", "Basic", basic("q1", "a"), "keep")
	_, n2 := f.AddCard("D", "Basic", basic("q2", "a"))
	_, n3 := f.AddCard("D", "Basic", basic("q3", "a"))
	if err := TagWeak(context.Background(), f.Client(), []int64{n1, n2}); err != nil {
		t.Fatal(err)
	}
	if err := TagWeak(context.Background(), f.Client(), nil); err != nil {
		t.Fatal(err)
	}
	f.Lock()
	defer f.Unlock()
	if !slices.Equal(f.Notes[n1].Tags, []string{"keep", WeakTag}) || !slices.Equal(f.Notes[n2].Tags, []string{WeakTag}) {
		t.Fatalf("tags: %v, %v", f.Notes[n1].Tags, f.Notes[n2].Tags)
	}
	if len(f.Notes[n3].Tags) != 0 {
		t.Fatalf("untouched note got tags %v", f.Notes[n3].Tags)
	}
	for _, c := range f.Calls {
		if c == "answerCards" || c == "setDueDate" || c == "forgetCards" {
			t.Fatalf("scheduling action %q was called", c)
		}
	}
}
