package ankiconnect

import "testing"

func TestDeckSearch(t *testing.T) {
	tests := []struct{ deck, want string }{
		{"Redis", `deck:"Redis"`},
		{"Redis::AOF", `deck:"Redis::AOF"`},
		{"Go::Error handling", `deck:"Go::Error handling"`},
		{`Say "hi"`, `deck:"Say \"hi\""`},
		{`a\b`, `deck:"a\\b"`},
		{`a_b*c\d`, `deck:"a\_b\*c\\d"`},
	}
	for _, tt := range tests {
		if got := DeckSearch(tt.deck); got != tt.want {
			t.Errorf("DeckSearch(%q) = %s; want %s", tt.deck, got, tt.want)
		}
	}
}
