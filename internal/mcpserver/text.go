package mcpserver

import (
	"html"
	"strings"
	"time"

	"github.com/aleemkin/ankitool/internal/ankiconnect"
)

// previewLen is the maximum length, in characters, of question and typed
// answer previews.
const previewLen = 200

// textToHTML makes plain text safe to store in an Anki field: HTML special
// characters are escaped, so they are shown literally and cannot inject
// markup or scripts, and newlines become <br>.
func textToHTML(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = html.EscapeString(s)
	return strings.ReplaceAll(s, "\n", "<br>")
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
