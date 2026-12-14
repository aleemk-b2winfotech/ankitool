package cardtext

import (
	"testing"
	"unicode/utf8"
)

func TestShorten(t *testing.T) {
	tests := []struct {
		in   string
		n    int
		want string
	}{
		{"short", 10, "short"},
		{"  spread \n over\tlines ", 50, "spread over lines"},
		{"exactly10!", 10, "exactly10!"},
		{"one two three four", 10, "one two t…"},
		{"one two three", 8, "one two…"},
		{"one two   three", 9, "one two…"},
		{"héllo wörld", 6, "héllo…"},
		{"ééééééééééé", 5, "éééé…"},
		{"abc", 1, "…"},
		{"abc", 0, "…"},
		{"", 0, ""},
		{"", 5, ""},
	}
	for _, tt := range tests {
		got := Shorten(tt.in, tt.n)
		if got != tt.want {
			t.Errorf("Shorten(%q, %d) = %q; want %q", tt.in, tt.n, got, tt.want)
		}
		if tt.n >= 1 && utf8.RuneCountInString(got) > tt.n {
			t.Errorf("Shorten(%q, %d) is longer than %d", tt.in, tt.n, tt.n)
		}
	}
}
