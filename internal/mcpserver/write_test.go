package mcpserver

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/aleemkin/ankitool/internal/ankiconnect"
	"github.com/aleemkin/ankitool/internal/ankiconnect/ankiconnecttest"
	"github.com/aleemkin/ankitool/internal/notetype"
)

func TestAddCard(t *testing.T) {
	tests := []struct {
		name      string
		args      map[string]any
		wantFront string
		wantBack  string
		wantTags  []string
	}{
		{
			name:      "text is escaped and newlines become br",
			args:      map[string]any{"deck": "Redis", "front": "What does <script>alert(1)</script> & co do?", "back": "line 1\nline 2\r\nline 3"},
			wantFront: "What does &lt;script&gt;alert(1)&lt;/script&gt; &amp; co do?",
			wantBack:  "line 1<br>line 2<br>line 3",
			wantTags:  []string{AgentTag},
		},
		{
			name:      "explicit text format with tags",
			args:      map[string]any{"deck": "Redis", "front": `"quoted"`, "back": "b", "format": "text", "tags": []string{"redis::aof", "x", "x", AgentTag}},
			wantFront: "&#34;quoted&#34;",
			wantBack:  "b",
			wantTags:  []string{"redis::aof", "x", AgentTag},
		},
		{
			name:      "html passes through",
			args:      map[string]any{"deck": "Redis", "front": "<b>bold</b>", "back": "<pre>code\n  indented</pre>", "format": "html"},
			wantFront: "<b>bold</b>",
			wantBack:  "<pre>code\n  indented</pre>",
			wantTags:  []string{AgentTag},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, cs := newFake(t, nil)
			f.AddDeck("Redis")
			out := callOK[addCardOutput](t, cs, "add_card", tt.args)
			if out.NoteID == 0 || out.Deck != "Redis" || !slices.Equal(out.Tags, tt.wantTags) {
				t.Errorf("output = %+v", out)
			}

			f.Lock()
			defer f.Unlock()
			if _, ok := f.NoteTypes[notetype.Name]; !ok {
				t.Error("note type was not created")
			}
			n, ok := f.Notes[out.NoteID]
			if !ok {
				t.Fatalf("note %d not in Anki", out.NoteID)
			}
			if n.NoteType != notetype.Name || !slices.Equal(n.Tags, tt.wantTags) {
				t.Errorf("note type %q, tags %v", n.NoteType, n.Tags)
			}
			if got := n.Fields[notetype.FrontField].Value; got != tt.wantFront {
				t.Errorf("Front = %q; want %q", got, tt.wantFront)
			}
			if got := n.Fields[notetype.BackField].Value; got != tt.wantBack {
				t.Errorf("Back = %q; want %q", got, tt.wantBack)
			}
			if len(f.Notes) != 1 {
				t.Errorf("Anki has %d notes; want exactly 1", len(f.Notes))
			}
		})
	}
}

func TestAddCardRejects(t *testing.T) {
	long := strings.Repeat("é", maxFieldLen+1)
	ok := map[string]any{"deck": "Redis", "front": "q", "back": "a"}
	with := func(k string, v any) map[string]any {
		m := map[string]any{}
		for k, v := range ok {
			m[k] = v
		}
		if v == nil {
			delete(m, k)
		} else {
			m[k] = v
		}
		return m
	}
	tests := []struct {
		name string
		args map[string]any
		want string
	}{
		{"missing deck", with("deck", "Nope"), `deck "Nope" does not exist`},
		{"empty deck", with("deck", ""), "deck is required"},
		{"empty front", with("front", " \n "), "front must not be empty"},
		{"empty back", with("back", ""), "back must not be empty"},
		{"front missing", with("front", nil), "front"},
		{"front too long", with("front", long), "front is too long"},
		{"back too long", with("back", long), "back is too long"},
		{"tag with space", with("tags", []string{"two words"}), "single words"},
		{"empty tag", with("tags", []string{""}), "tags must not be empty"},
		{"too many tags", with("tags", slices.Repeat([]string{"t"}, maxTags+1)), "too many tags"},
		{"bad format", with("format", "markdown"), `format must be "text" or "html"`},
		{"unknown argument", with("model", "Basic"), "model"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, cs := newFake(t, nil)
			f.AddDeck("Redis")
			if got := callErr(t, cs, "add_card", tt.args); !strings.Contains(got, tt.want) {
				t.Errorf("error = %q; want it to contain %q", got, tt.want)
			}
			f.Lock()
			defer f.Unlock()
			if len(f.Notes) != 0 || slices.Contains(f.Decks, "Nope") {
				t.Errorf("rejected call changed Anki: notes %v, decks %v", f.Notes, f.Decks)
			}
		})
	}
}

func TestAddCardMaxLengthAccepted(t *testing.T) {
	f, cs := newFake(t, nil)
	f.AddDeck("Redis")
	exact := strings.Repeat("é", maxFieldLen)
	callOK[addCardOutput](t, cs, "add_card", map[string]any{"deck": "Redis", "front": exact, "back": exact})
}

func TestAddCardDuplicate(t *testing.T) {
	f, cs := newFake(t, nil)
	f.AddDeck("Redis")
	args := map[string]any{"deck": "Redis", "front": "What is AOF?", "back": "a"}
	callOK[addCardOutput](t, cs, "add_card", args)
	got := callErr(t, cs, "add_card", args)
	if !strings.Contains(got, "duplicate") || !strings.Contains(got, "find_cards") {
		t.Errorf("error = %q", got)
	}
	f.Lock()
	defer f.Unlock()
	if len(f.Notes) != 1 {
		t.Errorf("Anki has %d notes; want 1", len(f.Notes))
	}
	if n := countCalls(f.Calls, "addNote"); n != 1 {
		t.Errorf("addNote called %d times; want 1 (not for the duplicate)", n)
	}
}

func TestAddCardNoteTypeDiffers(t *testing.T) {
	f, cs := newFake(t, nil)
	f.AddDeck("Redis")
	custom := ankiconnect.CardTemplate{Name: notetype.CardName, Front: "{{Front}}", Back: "{{Back}}"}
	f.AddNoteType(notetype.Name, []string{notetype.FrontField, notetype.BackField}, custom)

	got := callErr(t, cs, "add_card", map[string]any{"deck": "Redis", "front": "q", "back": "a"})
	if !strings.Contains(got, "ankitool setup") {
		t.Errorf("error = %q; want a hint to run ankitool setup", got)
	}
	f.Lock()
	defer f.Unlock()
	if f.NoteTypes[notetype.Name].Templates[notetype.CardName] != custom {
		t.Error("the user's note type was overwritten")
	}
	if len(f.Notes) != 0 {
		t.Error("a note was added")
	}
}

// flakyAnki fails NoteTypeNames while fail is set and counts its calls.
type flakyAnki struct {
	Anki
	fail  atomic.Bool
	calls atomic.Int32
}

func (a *flakyAnki) NoteTypeNames(ctx context.Context) ([]string, error) {
	a.calls.Add(1)
	if a.fail.Load() {
		return nil, &ankiconnect.TimeoutError{URL: "test", Err: errors.New("busy")}
	}
	return a.Anki.NoteTypeNames(ctx)
}

func TestAddCardEnsuresNoteTypeOnce(t *testing.T) {
	f := ankiconnecttest.New(t)
	f.AddDeck("Redis")
	anki := &flakyAnki{Anki: f.Client()}
	anki.fail.Store(true)
	cs := connect(t, New(anki, nil))

	got := callErr(t, cs, "add_card", map[string]any{"deck": "Redis", "front": "q1", "back": "a"})
	if !strings.Contains(got, "close any open dialog") {
		t.Errorf("error = %q", got)
	}

	anki.fail.Store(false)
	for _, front := range []string{"q1", "q2", "q3"} {
		callOK[addCardOutput](t, cs, "add_card", map[string]any{"deck": "Redis", "front": front, "back": "a"})
	}
	// One failed attempt, one successful one, then never again.
	if n := anki.calls.Load(); n != 2 {
		t.Errorf("note type checked %d times; want 2", n)
	}
}

func TestSync(t *testing.T) {
	f, cs := newFake(t, nil)
	out := callOK[syncOutput](t, cs, "sync", nil)
	if out.Status != "synced" {
		t.Errorf("status = %q", out.Status)
	}
	f.Lock()
	defer f.Unlock()
	if f.Syncs != 1 {
		t.Errorf("syncs = %d; want 1", f.Syncs)
	}
}

func TestSyncFailure(t *testing.T) {
	f, cs := newFake(t, nil)
	f.Lock()
	f.Key = "secret" // the server's client was created without a key
	f.Unlock()
	got := callErr(t, cs, "sync", nil)
	for _, want := range []string{"sync failed", "ANKICONNECT_KEY", "resolve it in Anki"} {
		if !strings.Contains(got, want) {
			t.Errorf("error = %q; want it to contain %q", got, want)
		}
	}
}

func countCalls(calls []string, action string) int {
	n := 0
	for _, c := range calls {
		if c == action {
			n++
		}
	}
	return n
}
