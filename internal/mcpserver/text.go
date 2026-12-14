package mcpserver

import (
	"html"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aleemkin/ankitool/internal/ankiconnect"
	"github.com/aleemkin/ankitool/internal/cardtext"
)

// previewLen is the maximum length, in characters, of question and typed
// answer previews.
const previewLen = 200

// preview returns s on one line, shortened to at most n characters with a
// trailing ellipsis when cut.
func preview(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimRight(string(r[:n-1]), " ") + "…"
}

// deckSearch returns an Anki search term matching deck and its subdecks.
// The name is quoted, and characters that are special inside a quoted Anki
// search (\ " * _) are escaped, so it matches the deck literally.
func deckSearch(deck string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `*`, `\*`, `_`, `\_`)
	return `deck:"` + r.Replace(deck) + `"`
}

// textToHTML makes plain text safe to store in an Anki field: HTML special
// characters are escaped, so they are shown literally and cannot inject
// markup or scripts, and newlines become <br>.
func textToHTML(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = html.EscapeString(s)
	return strings.ReplaceAll(s, "\n", "<br>")
}

// namedField is one note field converted to text.
type namedField struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// orderedFields returns a note's fields as text, in the note type's order.
func orderedFields(fields map[string]ankiconnect.Field) []namedField {
	type kv struct {
		name string
		f    ankiconnect.Field
	}
	all := make([]kv, 0, len(fields))
	for name, f := range fields {
		all = append(all, kv{name, f})
	}
	slices.SortFunc(all, func(a, b kv) int { return a.f.Order - b.f.Order })
	out := make([]namedField, len(all))
	for i, x := range all {
		out[i] = namedField{Name: x.name, Text: cardtext.ToText(x.f.Value)}
	}
	return out
}

// answerSeparator is where Anki's standard templates split the question
// from the answer in the rendered answer side.
const answerSeparator = "<hr id=answer>"

// cardSides returns a card's question and answer as plain text, plus any
// further non-empty fields.
//
// For the first card of a note (ord 0) the first field is the question and
// the second the answer, which avoids template markup. Other cards (for
// example the reverse card of "Basic (and reversed card)") and notes without
// fields fall back to the rendered sides.
func cardSides(c ankiconnect.CardInfo) (question, answer string, other []namedField) {
	if c.Ord == 0 && len(c.Fields) > 0 {
		fs := orderedFields(c.Fields)
		question = fs[0].Text
		if len(fs) > 1 {
			answer = fs[1].Text
		}
		for _, f := range fs[min(2, len(fs)):] {
			if f.Text != "" {
				other = append(other, f)
			}
		}
		return question, answer, other
	}
	question = cardtext.ToText(c.Question)
	a := c.Answer
	if _, after, ok := strings.Cut(a, answerSeparator); ok {
		a = after
	}
	return question, cardtext.ToText(a), nil
}

// questionText returns a card's question side as plain text.
func questionText(c ankiconnect.CardInfo) string {
	q, _, _ := cardSides(c)
	return q
}

// cardTypeWord names a card type (CardInfo.Type).
func cardTypeWord(t int) string {
	switch t {
	case ankiconnect.CardTypeNew:
		return "new"
	case ankiconnect.CardTypeLearning:
		return "learning"
	case ankiconnect.CardTypeReview:
		return "review"
	case ankiconnect.CardTypeRelearning:
		return "relearning"
	}
	return "unknown"
}

// queueWord names a card queue (CardInfo.Queue), mirroring Anki's
// cards.queue column.
func queueWord(q int) string {
	switch q {
	case -3, -2:
		return "buried"
	case -1:
		return "suspended"
	case 0:
		return "new"
	case 1:
		return "learning"
	case 2:
		return "review"
	case 3:
		return "day-learning"
	case 4:
		return "preview"
	}
	return "unknown"
}

// easeWord names the answer button of a review (Review.Ease).
func easeWord(e int) string {
	switch e {
	case 1:
		return "Again"
	case 2:
		return "Hard"
	case 3:
		return "Good"
	case 4:
		return "Easy"
	case 0:
		return "Manual"
	}
	return "unknown"
}

// reviewKindWord names the kind of a review (Review.Type).
func reviewKindWord(t int) string {
	switch t {
	case 0:
		return "learn"
	case 1:
		return "review"
	case 2:
		return "relearn"
	case 3:
		return "filtered"
	case 4:
		return "manual"
	}
	return "unknown"
}

// rfc3339 formats t in UTC, or returns "" for the zero time.
func rfc3339(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
