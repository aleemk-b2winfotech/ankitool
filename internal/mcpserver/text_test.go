package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/aleemkin/ankitool/internal/ankiconnect"
	"github.com/aleemkin/ankitool/internal/notetype"
)

func TestPreview(t *testing.T) {
	tests := []struct {
		in   string
		n    int
		want string
	}{
		{"short", 10, "short"},
		{"  spread \n over\tlines ", 50, "spread over lines"},
		{"exactly10!", 10, "exactly10!"},
		{"one two three four", 10, "one two t…"},
		{"one two   three", 9, "one two…"},
		{"ééééééééééé", 5, "éééé…"},
		{"", 5, ""},
	}
	for _, tt := range tests {
		got := preview(tt.in, tt.n)
		if got != tt.want {
			t.Errorf("preview(%q, %d) = %q; want %q", tt.in, tt.n, got, tt.want)
		}
		if utf8.RuneCountInString(got) > tt.n {
			t.Errorf("preview(%q, %d) is longer than %d", tt.in, tt.n, tt.n)
		}
	}
}

func TestDeckSearch(t *testing.T) {
	tests := []struct{ deck, want string }{
		{"Redis", `deck:"Redis"`},
		{"Redis::AOF", `deck:"Redis::AOF"`},
		{"My Deck", `deck:"My Deck"`},
		{`Say "hi"`, `deck:"Say \"hi\""`},
		{`a\b`, `deck:"a\\b"`},
		{"x*y_z", `deck:"x\*y\_z"`},
	}
	for _, tt := range tests {
		if got := deckSearch(tt.deck); got != tt.want {
			t.Errorf("deckSearch(%q) = %s; want %s", tt.deck, got, tt.want)
		}
	}
}

func TestTextToHTML(t *testing.T) {
	tests := []struct{ in, want string }{
		{"plain", "plain"},
		{"a < b && c > d", "a &lt; b &amp;&amp; c &gt; d"},
		{`<img src=x onerror="alert(1)">`, "&lt;img src=x onerror=&#34;alert(1)&#34;&gt;"},
		{"one\ntwo\r\nthree", "one<br>two<br>three"},
		{"it's", "it&#39;s"},
	}
	for _, tt := range tests {
		if got := textToHTML(tt.in); got != tt.want {
			t.Errorf("textToHTML(%q) = %q; want %q", tt.in, got, tt.want)
		}
	}
}

func TestWords(t *testing.T) {
	tests := []struct {
		fn   func(int) string
		in   int
		want string
	}{
		{cardTypeWord, ankiconnect.CardTypeRelearning, "relearning"},
		{cardTypeWord, 9, "unknown"},
		{queueWord, -1, "suspended"},
		{queueWord, -3, "buried"},
		{queueWord, 3, "day-learning"},
		{easeWord, 1, "Again"},
		{easeWord, 4, "Easy"},
		{easeWord, 0, "Manual"},
		{reviewKindWord, 2, "relearn"},
	}
	for _, tt := range tests {
		if got := tt.fn(tt.in); got != tt.want {
			t.Errorf("word(%d) = %q; want %q", tt.in, got, tt.want)
		}
	}
}

func TestAnkiError(t *testing.T) {
	cause := errors.New("cause")
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"unreachable", &ankiconnect.UnreachableError{URL: "u", Err: cause}, "Anki is not running"},
		{"timeout", &ankiconnect.TimeoutError{URL: "u", Err: cause}, "close any open dialog"},
		{"not ankiconnect", &ankiconnect.NotAnkiConnectError{URL: "u", Reason: "r"}, "ankitool port"},
		{"api key", &ankiconnect.APIError{Action: "deckNames", Message: "valid api key must be provided"}, "ANKICONNECT_KEY"},
		{"api", &ankiconnect.APIError{Action: "addNote", Message: "deck was not found"}, "Anki refused the request: deck was not found"},
		{"note type differs", fmt.Errorf("ensure: %w", notetype.ErrDiffers), "`ankitool setup`"},
		{"other", cause, "talking to Anki failed (cause)"},
		{"canceled", context.Canceled, "context canceled"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ankiError(tt.err)
			if !strings.Contains(got.Error(), tt.want) {
				t.Errorf("message = %q; want it to contain %q", got, tt.want)
			}
			if !errors.Is(got, tt.err) {
				t.Errorf("%v does not wrap %v", got, tt.err)
			}
		})
	}
	if ankiError(nil) != nil {
		t.Error("ankiError(nil) != nil")
	}
}
