package ankiconnect

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// batchSize bounds how many IDs are sent in one cardsInfo/notesInfo/revlog
// request, so huge decks do not produce huge single responses.
const batchSize = 100

// Version returns the AnkiConnect API version.
func (c *Client) Version(ctx context.Context) (int, error) {
	var v int
	err := c.Call(ctx, "version", nil, &v)
	return v, err
}

// ActiveProfile returns the name of the Anki profile that is open. Older
// AnkiConnect versions lack the action; then it returns "" and no error.
func (c *Client) ActiveProfile(ctx context.Context) (string, error) {
	var name string
	err := c.Call(ctx, "getActiveProfile", nil, &name)
	if IsUnsupportedAction(err) {
		return "", nil
	}
	return name, err
}

// DeckNames returns all deck names, sorted.
func (c *Client) DeckNames(ctx context.Context) ([]string, error) {
	var names []string
	if err := c.Call(ctx, "deckNames", nil, &names); err != nil {
		return nil, err
	}
	slices.Sort(names)
	return names, nil
}

// DeckStats returns today's counts for the named decks, sorted by name.
func (c *Client) DeckStats(ctx context.Context, decks []string) ([]DeckStats, error) {
	var byID map[string]DeckStats
	if err := c.Call(ctx, "getDeckStats", map[string]any{"decks": decks}, &byID); err != nil {
		return nil, err
	}
	out := make([]DeckStats, 0, len(byID))
	for _, s := range byID {
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b DeckStats) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// ModelNames returns all note type names, sorted.
func (c *Client) ModelNames(ctx context.Context) ([]string, error) {
	var names []string
	if err := c.Call(ctx, "modelNames", nil, &names); err != nil {
		return nil, err
	}
	slices.Sort(names)
	return names, nil
}

// FindCards returns the IDs of cards matching an Anki search query
// (the same syntax as Anki's browser, e.g. `deck:Redis prop:ivl>=21`).
func (c *Client) FindCards(ctx context.Context, query string) ([]int64, error) {
	var ids []int64
	err := c.Call(ctx, "findCards", map[string]any{"query": query}, &ids)
	return ids, err
}

// CardsInfo returns details for the given cards, in request order.
// Large requests are split into batches.
func (c *Client) CardsInfo(ctx context.Context, ids []int64) ([]CardInfo, error) {
	out := make([]CardInfo, 0, len(ids))
	for batch := range slices.Chunk(ids, batchSize) {
		var part []CardInfo
		if err := c.Call(ctx, "cardsInfo", map[string]any{"cards": batch}, &part); err != nil {
			return nil, err
		}
		out = append(out, part...)
	}
	return out, nil
}

// NotesInfo returns details (fields, tags) for the given notes.
func (c *Client) NotesInfo(ctx context.Context, ids []int64) ([]NoteInfo, error) {
	out := make([]NoteInfo, 0, len(ids))
	for batch := range slices.Chunk(ids, batchSize) {
		var part []NoteInfo
		if err := c.Call(ctx, "notesInfo", map[string]any{"notes": batch}, &part); err != nil {
			return nil, err
		}
		out = append(out, part...)
	}
	return out, nil
}

// ReviewsOfCards returns the review log of each card, oldest first.
func (c *Client) ReviewsOfCards(ctx context.Context, ids []int64) (map[int64][]Review, error) {
	out := make(map[int64][]Review, len(ids))
	for batch := range slices.Chunk(ids, batchSize) {
		keys := make([]string, len(batch))
		for i, id := range batch {
			keys[i] = strconv.FormatInt(id, 10)
		}
		var part map[string][]Review
		if err := c.Call(ctx, "getReviewsOfCards", map[string]any{"cards": keys}, &part); err != nil {
			return nil, err
		}
		for k, revs := range part {
			id, err := strconv.ParseInt(k, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("ankiconnect: getReviewsOfCards: bad card id %q", k)
			}
			out[id] = revs
		}
	}
	return out, nil
}

// CanAddNote reports whether note could be added (it is not empty and not a
// duplicate within its deck).
func (c *Client) CanAddNote(ctx context.Context, note Note) (bool, error) {
	var ok []bool
	if err := c.Call(ctx, "canAddNotes", map[string]any{"notes": []any{note.wire()}}, &ok); err != nil {
		return false, err
	}
	return len(ok) == 1 && ok[0], nil
}

// AddNote adds one note and returns its ID. Duplicates within the deck are
// rejected by AnkiConnect.
func (c *Client) AddNote(ctx context.Context, note Note) (int64, error) {
	var id int64
	err := c.Call(ctx, "addNote", map[string]any{"note": note.wire()}, &id)
	return id, err
}

// AddTags adds tags to notes. It never removes anything.
func (c *Client) AddTags(ctx context.Context, noteIDs []int64, tags []string) error {
	if len(noteIDs) == 0 || len(tags) == 0 {
		return nil
	}
	return c.Call(ctx, "addTags", map[string]any{"notes": noteIDs, "tags": strings.Join(tags, " ")}, nil)
}

// CreateModel creates a note type.
func (c *Client) CreateModel(ctx context.Context, m Model) error {
	tmpls := make([]map[string]string, len(m.Templates))
	for i, t := range m.Templates {
		tmpls[i] = map[string]string{"Name": t.Name, "Front": t.Front, "Back": t.Back}
	}
	params := map[string]any{
		"modelName":     m.Name,
		"inOrderFields": m.Fields,
		"css":           m.CSS,
		"isCloze":       m.IsCloze,
		"cardTemplates": tmpls,
	}
	return c.Call(ctx, "createModel", params, nil)
}

// ModelTemplates returns a note type's card templates, keyed by card name.
func (c *Client) ModelTemplates(ctx context.Context, model string) (map[string]Template, error) {
	var out map[string]Template
	err := c.Call(ctx, "modelTemplates", map[string]any{"modelName": model}, &out)
	return out, err
}

// ModelStyling returns a note type's CSS.
func (c *Client) ModelStyling(ctx context.Context, model string) (string, error) {
	var out struct {
		CSS string `json:"css"`
	}
	err := c.Call(ctx, "modelStyling", map[string]any{"modelName": model}, &out)
	return out.CSS, err
}

// UpdateModelTemplates replaces the given card templates of a note type.
// Changing template HTML does not touch scheduling or review history.
func (c *Client) UpdateModelTemplates(ctx context.Context, model string, templates map[string]Template) error {
	params := map[string]any{"model": map[string]any{"name": model, "templates": templates}}
	return c.Call(ctx, "updateModelTemplates", params, nil)
}

// UpdateModelStyling replaces a note type's CSS.
func (c *Client) UpdateModelStyling(ctx context.Context, model, css string) error {
	params := map[string]any{"model": map[string]any{"name": model, "css": css}}
	return c.Call(ctx, "updateModelStyling", params, nil)
}

// Sync runs Anki's normal sync with whatever server the profile uses
// (AnkiWeb or a self-hosted one). If Anki needs a full sync it asks the user
// in its own window; this client never chooses upload or download.
func (c *Client) Sync(ctx context.Context) error {
	return c.call(ctx, SyncTimeout, "sync", nil, nil)
}
