package cardtext

import (
	"slices"
	"testing"

	"github.com/aleemkin/ankitool/internal/ankiconnect"
)

func fields(kv ...string) map[string]ankiconnect.Field {
	m := map[string]ankiconnect.Field{}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i]] = ankiconnect.Field{Value: kv[i+1], Order: i / 2}
	}
	return m
}

func TestFromCard(t *testing.T) {
	tests := []struct {
		name string
		card ankiconnect.CardInfo
		want Card
	}{
		{
			name: "first card reads the fields",
			card: ankiconnect.CardInfo{NoteType: "Basic", Fields: fields("Front", "<b>What</b> is AOF?", "Back", "Append-only file")},
			want: Card{Question: "What is AOF?", Answer: "Append-only file"},
		},
		{
			name: "second card swaps the fields",
			card: ankiconnect.CardInfo{NoteType: "Basic (and reversed card)", Ord: 1, Fields: fields("Front", "dog", "Back", "Hund")},
			want: Card{Question: "Hund", Answer: "dog"},
		},
		{
			name: "further fields are kept when not empty",
			card: ankiconnect.CardInfo{NoteType: "Basic+", Fields: fields("Front", "q", "Back", "a", "Empty", " ", "Extra", "see <i>docs</i>")},
			want: Card{Question: "q", Answer: "a", Other: []Field{{Name: "Extra", Text: "see docs"}}},
		},
		{
			name: "other cards use the rendered sides",
			card: ankiconnect.CardInfo{
				NoteType: "Custom", Ord: 2, Fields: fields("A", "x", "B", "y"),
				Question: "<style>.c{}</style><div>Rendered q</div>",
				Answer:   "<div>Rendered q</div>\n<hr id=answer>\n<div>Rendered a</div>",
			},
			want: Card{Question: "Rendered q", Answer: "Rendered a", Rendered: true},
		},
		{
			name: "single-field notes use the rendered sides",
			card: ankiconnect.CardInfo{NoteType: "One", Fields: fields("Only", "x"), Question: "q", Answer: "a"},
			want: Card{Question: "q", Answer: "a", Rendered: true},
		},
		{
			name: "cloze in any field",
			card: ankiconnect.CardInfo{NoteType: "Cloze", Fields: fields("Text", "x", "Back Extra", "{{c1::y}}")},
			want: Card{Question: "x", Answer: "{{c1::y}}", Kind: KindCloze},
		},
		{
			name: "image-only question",
			card: ankiconnect.CardInfo{NoteType: "Basic", Fields: fields("Front", `<img src="a.png">`, "Back", "a")},
			want: Card{Question: ImagePlaceholder, Answer: "a", Kind: KindMedia},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FromCard(tt.card)
			if got.Question != tt.want.Question || got.Answer != tt.want.Answer || got.Kind != tt.want.Kind ||
				got.Rendered != tt.want.Rendered || !slices.Equal(got.Other, tt.want.Other) {
				t.Errorf("FromCard() = %+v; want %+v", got, tt.want)
			}
		})
	}
}
