package ankiconnect

import "strings"

// searchEscaper escapes the characters that are special inside a quoted
// Anki search term: \ " * _.
var searchEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `*`, `\*`, `_`, `\_`)

// DeckSearch returns an Anki search term that matches the deck named name
// and its subdecks, for use with [Client.FindCards]. The name is quoted and
// escaped, so spaces, quotes and wildcards in it match literally.
func DeckSearch(name string) string {
	return `deck:"` + searchEscaper.Replace(name) + `"`
}
