// Package ankiconnecttest provides an in-memory fake AnkiConnect server for
// tests. It implements the subset of actions ankitool uses, with enough
// fidelity (duplicates, missing decks, API keys) to test error paths.
package ankiconnecttest

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/aleemkin/ankitool/internal/ankiconnect"
)

// NoteType is a note type held by the fake.
type NoteType struct {
	Fields []string
	CSS    string
	// Templates are keyed by card name.
	Templates map[string]ankiconnect.CardTemplate
}

// Fake is an in-memory AnkiConnect. Seed it with AddDeck, AddNoteType and
// AddCard, then point an ankiconnect.Client at URL(). All fields may be read
// after calls finish; take Lock/Unlock if a test reads them concurrently.
type Fake struct {
	sync.Mutex

	// Key, when set, must be sent with every request.
	Key string

	Decks     []string
	NoteTypes map[string]NoteType
	Cards     map[int64]ankiconnect.CardInfo
	Notes     map[int64]ankiconnect.NoteInfo
	Reviews   map[int64][]ankiconnect.Review

	// Queries maps an exact findCards query to its result, overriding the
	// built-in matcher (which understands only deck:X and tag:X terms).
	Queries map[string][]int64

	// Calls records every action received, in order.
	Calls []string
	// Syncs counts sync actions.
	Syncs int

	nextID int64
	srv    *httptest.Server
}

// New starts a fake server that is closed when the test ends.
func New(t testing.TB) *Fake {
	t.Helper()
	f := &Fake{
		NoteTypes: map[string]NoteType{},
		Cards:     map[int64]ankiconnect.CardInfo{},
		Notes:     map[int64]ankiconnect.NoteInfo{},
		Reviews:   map[int64][]ankiconnect.Review{},
		Queries:   map[string][]int64{},
		nextID:    1_700_000_000_000,
	}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serveHTTP))
	t.Cleanup(f.srv.Close)
	return f
}

// URL is the fake's endpoint.
func (f *Fake) URL() string { return f.srv.URL }

// Client returns a client for the fake that sends the fake's key.
func (f *Fake) Client() *ankiconnect.Client { return ankiconnect.New(f.srv.URL, f.Key) }

// AddDeck adds a deck if it does not exist.
func (f *Fake) AddDeck(name string) {
	f.Lock()
	defer f.Unlock()
	f.addDeckLocked(name)
}

func (f *Fake) addDeckLocked(name string) {
	if !slices.Contains(f.Decks, name) {
		f.Decks = append(f.Decks, name)
	}
}

// AddNoteType adds a note type with the given card templates.
func (f *Fake) AddNoteType(name string, fields []string, templates ...ankiconnect.CardTemplate) {
	f.Lock()
	defer f.Unlock()
	f.NoteTypes[name] = NoteType{Fields: fields, Templates: byName(templates)}
}

func byName(templates []ankiconnect.CardTemplate) map[string]ankiconnect.CardTemplate {
	m := make(map[string]ankiconnect.CardTemplate, len(templates))
	for _, t := range templates {
		m[t.Name] = t
	}
	return m
}

// AddCard seeds a note with a single card (ord 0) and returns their IDs.
// fields are given in field order as name/value pairs.
func (f *Fake) AddCard(deck, noteType string, fields [][2]string, tags ...string) (cardID, noteID int64) {
	f.Lock()
	defer f.Unlock()
	f.addDeckLocked(deck)
	return f.addNoteLocked(deck, noteType, fields, tags)
}

func (f *Fake) addNoteLocked(deck, noteType string, fields [][2]string, tags []string) (int64, int64) {
	f.nextID++
	noteID := f.nextID
	f.nextID++
	cardID := f.nextID

	nf := make(map[string]ankiconnect.Field, len(fields))
	var q, a string
	for i, kv := range fields {
		nf[kv[0]] = ankiconnect.Field{Value: kv[1], Order: i}
		switch i {
		case 0:
			q = kv[1]
		case 1:
			a = kv[1]
		}
	}
	if tags == nil {
		tags = []string{}
	}
	f.Notes[noteID] = ankiconnect.NoteInfo{NoteID: noteID, NoteType: noteType, Tags: slices.Clone(tags), Fields: nf, Cards: []int64{cardID}}
	f.Cards[cardID] = ankiconnect.CardInfo{
		CardID: cardID, NoteID: noteID, Deck: deck, NoteType: noteType,
		Question: q, Answer: q + `<hr id=answer>` + a, Fields: nf,
		Type: ankiconnect.CardTypeNew,
	}
	return cardID, noteID
}

type request struct {
	Action string          `json:"action"`
	Params json.RawMessage `json:"params"`
	Key    string          `json:"key"`
}

func (f *Fake) serveHTTP(w http.ResponseWriter, r *http.Request) {
	var req request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	f.Lock()
	f.Calls = append(f.Calls, req.Action)
	var (
		result any
		err    error
	)
	if f.Key != "" && req.Key != f.Key {
		err = fmt.Errorf("valid api key must be provided")
	} else {
		result, err = f.dispatch(req.Action, req.Params)
	}
	f.Unlock()

	resp := map[string]any{"result": result, "error": nil}
	if err != nil {
		resp = map[string]any{"result": nil, "error": err.Error()}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func decode[T any](raw json.RawMessage) (T, error) {
	var v T
	if len(raw) == 0 {
		return v, nil
	}
	err := json.Unmarshal(raw, &v)
	return v, err
}

func (f *Fake) dispatch(action string, raw json.RawMessage) (any, error) {
	switch action {
	case "version":
		return ankiconnect.APIVersion, nil
	case "getActiveProfile":
		return "test", nil
	case "sync":
		f.Syncs++
		return nil, nil
	case "deckNames":
		return slices.Clone(f.Decks), nil
	case "modelNames":
		return slices.Sorted(maps.Keys(f.NoteTypes)), nil
	case "getDeckStats":
		p, err := decode[struct{ Decks []string }](raw)
		if err != nil {
			return nil, err
		}
		return f.deckStats(p.Decks), nil
	case "findCards":
		p, err := decode[struct{ Query string }](raw)
		if err != nil {
			return nil, err
		}
		return f.findCards(p.Query), nil
	case "cardsInfo":
		p, err := decode[struct{ Cards []int64 }](raw)
		if err != nil {
			return nil, err
		}
		out := []ankiconnect.CardInfo{}
		for _, id := range p.Cards {
			if c, ok := f.Cards[id]; ok {
				out = append(out, c)
			}
		}
		return out, nil
	case "notesInfo":
		p, err := decode[struct{ Notes []int64 }](raw)
		if err != nil {
			return nil, err
		}
		out := []ankiconnect.NoteInfo{}
		for _, id := range p.Notes {
			if n, ok := f.Notes[id]; ok {
				out = append(out, n)
			}
		}
		return out, nil
	case "getReviewsOfCards":
		p, err := decode[struct{ Cards []string }](raw)
		if err != nil {
			return nil, err
		}
		out := map[string][]ankiconnect.Review{}
		for _, k := range p.Cards {
			id, _ := strconv.ParseInt(k, 10, 64)
			revs := f.Reviews[id]
			if revs == nil {
				revs = []ankiconnect.Review{}
			}
			out[k] = revs
		}
		return out, nil
	case "canAddNotes":
		p, err := decode[struct{ Notes []wireNote }](raw)
		if err != nil {
			return nil, err
		}
		out := make([]bool, len(p.Notes))
		for i, n := range p.Notes {
			out[i] = f.checkNote(n) == nil
		}
		return out, nil
	case "addNote":
		p, err := decode[struct{ Note wireNote }](raw)
		if err != nil {
			return nil, err
		}
		if err := f.checkNote(p.Note); err != nil {
			return nil, err
		}
		m := f.NoteTypes[p.Note.ModelName]
		fields := make([][2]string, len(m.Fields))
		for i, name := range m.Fields {
			fields[i] = [2]string{name, p.Note.Fields[name]}
		}
		_, noteID := f.addNoteLocked(p.Note.DeckName, p.Note.ModelName, fields, p.Note.Tags)
		return noteID, nil
	case "addTags":
		p, err := decode[struct {
			Notes []int64
			Tags  string
		}](raw)
		if err != nil {
			return nil, err
		}
		for _, id := range p.Notes {
			n, ok := f.Notes[id]
			if !ok {
				continue
			}
			for _, t := range strings.Fields(p.Tags) {
				if !slices.Contains(n.Tags, t) {
					n.Tags = append(n.Tags, t)
				}
			}
			f.Notes[id] = n
		}
		return nil, nil
	case "createModel":
		p, err := decode[struct {
			ModelName     string
			InOrderFields []string
			CSS           string
			CardTemplates []ankiconnect.CardTemplate
		}](raw)
		if err != nil {
			return nil, err
		}
		if _, ok := f.NoteTypes[p.ModelName]; ok {
			return nil, fmt.Errorf("Model name already exists") //nolint:staticcheck // AnkiConnect's own message, copied verbatim
		}
		f.NoteTypes[p.ModelName] = NoteType{Fields: p.InOrderFields, CSS: p.CSS, Templates: byName(p.CardTemplates)}
		return map[string]any{"name": p.ModelName}, nil
	case "modelTemplates":
		m, err := f.noteType(raw)
		if err != nil {
			return nil, err
		}
		out := map[string]map[string]string{}
		for name, t := range m.Templates {
			out[name] = map[string]string{"Front": t.Front, "Back": t.Back}
		}
		return out, nil
	case "modelStyling":
		m, err := f.noteType(raw)
		if err != nil {
			return nil, err
		}
		return map[string]string{"css": m.CSS}, nil
	case "updateModelTemplates":
		p, err := decode[struct {
			Model struct {
				Name      string
				Templates map[string]struct{ Front, Back string }
			}
		}](raw)
		if err != nil {
			return nil, err
		}
		m, ok := f.NoteTypes[p.Model.Name]
		if !ok {
			return nil, fmt.Errorf("model was not found: %s", p.Model.Name)
		}
		for name, t := range p.Model.Templates {
			m.Templates[name] = ankiconnect.CardTemplate{Name: name, Front: t.Front, Back: t.Back}
		}
		f.NoteTypes[p.Model.Name] = m
		return nil, nil
	case "updateModelStyling":
		p, err := decode[struct{ Model struct{ Name, CSS string } }](raw)
		if err != nil {
			return nil, err
		}
		m, ok := f.NoteTypes[p.Model.Name]
		if !ok {
			return nil, fmt.Errorf("model was not found: %s", p.Model.Name)
		}
		m.CSS = p.Model.CSS
		f.NoteTypes[p.Model.Name] = m
		return nil, nil
	}
	return nil, fmt.Errorf("unsupported action")
}

type wireNote struct {
	DeckName  string            `json:"deckName"`
	ModelName string            `json:"modelName"`
	Fields    map[string]string `json:"fields"`
	Tags      []string          `json:"tags"`
}

func (f *Fake) checkNote(n wireNote) error {
	if !slices.Contains(f.Decks, n.DeckName) {
		return fmt.Errorf("deck was not found: %s", n.DeckName)
	}
	m, ok := f.NoteTypes[n.ModelName]
	if !ok {
		return fmt.Errorf("model was not found: %s", n.ModelName)
	}
	if len(m.Fields) == 0 || strings.TrimSpace(n.Fields[m.Fields[0]]) == "" {
		return fmt.Errorf("cannot create note because it is empty")
	}
	for _, c := range f.Cards {
		if c.Deck == n.DeckName && c.NoteType == n.ModelName && c.Fields[m.Fields[0]].Value == n.Fields[m.Fields[0]] {
			return fmt.Errorf("cannot create note because it is a duplicate")
		}
	}
	return nil
}

func (f *Fake) noteType(raw json.RawMessage) (NoteType, error) {
	p, err := decode[struct{ ModelName string }](raw)
	if err != nil {
		return NoteType{}, err
	}
	m, ok := f.NoteTypes[p.ModelName]
	if !ok {
		return NoteType{}, fmt.Errorf("model was not found: %s", p.ModelName)
	}
	return m, nil
}

func (f *Fake) deckStats(decks []string) map[string]ankiconnect.DeckStats {
	out := map[string]ankiconnect.DeckStats{}
	for i, d := range decks {
		if !slices.Contains(f.Decks, d) {
			continue
		}
		s := ankiconnect.DeckStats{DeckID: int64(i + 1), Name: d}
		for _, c := range f.Cards {
			if c.Deck != d {
				continue
			}
			s.TotalInDeck++
			switch c.Type {
			case ankiconnect.CardTypeNew:
				s.NewCount++
			case ankiconnect.CardTypeLearning, ankiconnect.CardTypeRelearning:
				s.LearnCount++
			case ankiconnect.CardTypeReview:
				s.ReviewCount++
			}
		}
		out[strconv.FormatInt(s.DeckID, 10)] = s
	}
	return out
}

// findCards understands "deck:X" (or deck:"X Y") and "tag:X" terms, ANDed.
// Other terms are ignored. Results are sorted by card ID.
func (f *Fake) findCards(query string) []int64 {
	if ids, ok := f.Queries[query]; ok {
		return slices.Clone(ids)
	}
	var deck, tag string
	for _, term := range splitQuery(query) {
		switch {
		case strings.HasPrefix(term, "deck:"):
			deck = strings.Trim(strings.TrimPrefix(term, "deck:"), `"`)
		case strings.HasPrefix(term, "tag:"):
			tag = strings.TrimPrefix(term, "tag:")
		}
	}
	out := []int64{}
	for id, c := range f.Cards {
		if deck != "" && c.Deck != deck {
			continue
		}
		if tag != "" && !slices.Contains(f.Notes[c.NoteID].Tags, tag) {
			continue
		}
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func splitQuery(q string) []string {
	var terms []string
	var cur strings.Builder
	inQuote := false
	for _, r := range q {
		switch {
		case r == '"':
			inQuote = !inQuote
			cur.WriteRune(r)
		case r == ' ' && !inQuote:
			if cur.Len() > 0 {
				terms = append(terms, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		terms = append(terms, cur.String())
	}
	return terms
}
