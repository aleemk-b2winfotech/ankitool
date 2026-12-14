package cardtext

import (
	"strings"
	"unicode/utf8"
)

// OneLine collapses runs of whitespace, newlines and tabs included, into
// single spaces, and trims both ends.
func OneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// Shorten puts s on one line (see [OneLine]) and, if it is longer than n
// characters, cuts it to n characters ending in an ellipsis. The result is
// never longer than n characters, except that n < 1 still gives "…" for
// non-empty text. It is the one way ankitool shortens text for display, so
// a report and the MCP server cut the same question the same way.
func Shorten(s string, n int) string {
	s = OneLine(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	if n <= 1 {
		return "…"
	}
	r := []rune(s)
	return strings.TrimRight(string(r[:n-1]), " ") + "…"
}
