package ankiconnect

// DeckStats holds today's counts for one deck, as reported by getDeckStats.
type DeckStats struct {
	DeckID      int64  `json:"deck_id"`
	Name        string `json:"name"`
	NewCount    int    `json:"new_count"`
	LearnCount  int    `json:"learn_count"`
	ReviewCount int    `json:"review_count"`
	TotalInDeck int    `json:"total_in_deck"`
}

// Field is one field of a note, as returned by cardsInfo and notesInfo.
type Field struct {
	Value string `json:"value"`
	Order int    `json:"order"`
}

// Card types (CardInfo.Type), mirroring Anki's cards.type column.
const (
	CardTypeNew        = 0
	CardTypeLearning   = 1
	CardTypeReview     = 2
	CardTypeRelearning = 3
)

// CardInfo is one card with its scheduling state, as returned by cardsInfo.
type CardInfo struct {
	CardID   int64  `json:"cardId"`
	NoteID   int64  `json:"note"`
	Deck     string `json:"deckName"`
	NoteType string `json:"modelName"`
	// Ord is the card's template index within its note type (0 = first card).
	Ord int `json:"ord"`
	// Question and Answer are the rendered card sides as HTML, including any
	// template markup and scripts.
	Question string           `json:"question"`
	Answer   string           `json:"answer"`
	Fields   map[string]Field `json:"fields"`
	Type     int              `json:"type"`
	Queue    int              `json:"queue"`
	Due      int64            `json:"due"`
	// Interval is in days for review cards; negative values are seconds for
	// cards in (re)learning.
	Interval int   `json:"interval"`
	Factor   int   `json:"factor"`
	Reps     int   `json:"reps"`
	Lapses   int   `json:"lapses"`
	Left     int   `json:"left"`
	Mod      int64 `json:"mod"`
}

// NoteInfo is one note, as returned by notesInfo.
type NoteInfo struct {
	NoteID   int64            `json:"noteId"`
	NoteType string           `json:"modelName"`
	Tags     []string         `json:"tags"`
	Fields   map[string]Field `json:"fields"`
	Cards    []int64          `json:"cards"`
}

// Review is one row of Anki's review log (revlog) for a card.
type Review struct {
	// ID is the review time in milliseconds since the Unix epoch.
	ID  int64 `json:"id"`
	USN int   `json:"usn"`
	// Ease is the button pressed: 1 Again, 2 Hard, 3 Good, 4 Easy
	// (0 for manual rescheduling).
	Ease         int `json:"ease"`
	Interval     int `json:"ivl"`
	LastInterval int `json:"lastIvl"`
	Factor       int `json:"factor"`
	// TimeMs is how long the answer took, in milliseconds.
	TimeMs int `json:"time"`
	// Type: 0 learn, 1 review, 2 relearn, 3 filtered, 4 manual.
	Type int `json:"type"`
}

// Note is a note to add.
type Note struct {
	Deck     string
	NoteType string
	Fields   map[string]string
	Tags     []string
}

func (n Note) wire() map[string]any {
	tags := n.Tags
	if tags == nil {
		tags = []string{}
	}
	return map[string]any{
		"deckName":  n.Deck,
		"modelName": n.NoteType,
		"fields":    n.Fields,
		"tags":      tags,
		"options": map[string]any{
			"allowDuplicate": false,
			"duplicateScope": "deck",
		},
	}
}

// CardTemplate is one card template of a note type: the card's name and the
// HTML of its front and back.
type CardTemplate struct {
	Name  string
	Front string
	Back  string
}

// templateSides is a card template as AnkiConnect sends it in modelTemplates
// and expects it in updateModelTemplates: keyed by name, so without one.
type templateSides struct {
	Front string `json:"Front"`
	Back  string `json:"Back"`
}

// NoteType is a note type to create.
type NoteType struct {
	Name      string
	Fields    []string
	CSS       string
	IsCloze   bool
	Templates []CardTemplate
}
