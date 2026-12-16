package cardtext

import (
	"cmp"
	"slices"
	"strings"

	"github.com/aleemkin/ankitool/internal/ankiconnect"
)

// Field is one note field as plain text.
type Field struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// Card is a card's content as plain text. It is the one place ankitool
// decides what a card's question and answer are, so an exam and the MCP
// server always show the same text for the same card.
type Card struct {
	Question string
	Answer   string
	// Other lists the note's further non-empty fields, in the note type's
	// order. It is empty when Rendered is true.
	Other []Field
	// Kind classifies the content. A note with cloze deletions in any field,
	// or an image occlusion note, has that Kind whatever the card; otherwise
	// Kind is classified from the question and answer.
	Kind Kind
	// Rendered is true when Question and Answer come from Anki's rendered
	// card instead of the note's fields, because the card is neither the
	// first card (front → back) nor the second card (back → front) of a note
	// with at least two fields. Rendered text can include text from the
	// note type's template.
	Rendered bool
}

// answerSeparator is where Anki's standard templates split the question
// from the answer in the rendered answer side.
const answerSeparator = "<hr id=answer>"

// FromCard returns a card's question and answer as plain text.
//
// For the first card of a note the first field is the question and the
// second the answer; for the second card (as in "Basic (and reversed
// card)") they are swapped. Reading the fields avoids the template's markup
// and scripts. Any other card falls back to the rendered sides.
func FromCard(c ankiconnect.CardInfo) Card {
	type field struct {
		name string
		ankiconnect.Field
	}
	fields := make([]field, 0, len(c.Fields))
	for name, f := range c.Fields {
		fields = append(fields, field{name, f})
	}
	slices.SortFunc(fields, func(a, b field) int { return cmp.Compare(a.Order, b.Order) })

	var card Card
	var qHTML, aHTML string
	switch {
	case len(fields) >= 2 && c.Ord == 0:
		qHTML, aHTML = fields[0].Value, fields[1].Value
	case len(fields) >= 2 && c.Ord == 1:
		qHTML, aHTML = fields[1].Value, fields[0].Value
	default:
		card.Rendered = true
		qHTML, aHTML = c.Question, c.Answer
		if _, after, ok := strings.Cut(aHTML, answerSeparator); ok {
			aHTML = after
		}
	}
	card.Question, card.Answer = ToText(qHTML), ToText(aHTML)

	values := make([]string, len(fields))
	for i, f := range fields {
		values[i] = f.Value
	}
	card.Kind = Classify(c.NoteType, values...)
	if card.Kind != KindCloze && card.Kind != KindImageOcclusion {
		card.Kind = Classify(c.NoteType, qHTML, aHTML)
	}

	if !card.Rendered {
		for _, f := range fields[2:] {
			if t := ToText(f.Value); t != "" {
				card.Other = append(card.Other, Field{Name: f.name, Text: t})
			}
		}
	}
	return card
}
