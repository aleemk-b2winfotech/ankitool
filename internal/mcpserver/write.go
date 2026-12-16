package mcpserver

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aleemkin/ankitool/internal/ankiconnect"
	"github.com/aleemkin/ankitool/internal/notetype"
)

const (
	// AgentTag is added to every note created through the MCP server, so
	// the user can find (and review or delete) them in Anki.
	AgentTag = "agent-added"

	// maxFieldLen bounds Front and Back, in characters.
	maxFieldLen = 20_000
	// maxTags bounds the number of tags an agent may set on one note.
	maxTags = 20

	formatText = "text"
	formatHTML = "html"
)

type addCardInput struct {
	Deck   string   `json:"deck" jsonschema:"exact name of an existing deck (see list_decks); decks are never created"`
	Front  string   `json:"front" jsonschema:"question side; at most 20000 characters"`
	Back   string   `json:"back" jsonschema:"answer side; at most 20000 characters"`
	Tags   []string `json:"tags,omitempty" jsonschema:"extra tags, each a single word without spaces (e.g. redis::aof); agent-added is always added"`
	Format string   `json:"format,omitempty" jsonschema:"text (default): shown literally, newlines become line breaks; html: front and back are Anki HTML"`
}

type addCardOutput struct {
	NoteID int64    `json:"note_id"`
	Deck   string   `json:"deck"`
	Tags   []string `json:"tags"`
}

func (s *Server) addCard(ctx context.Context, _ *mcp.CallToolRequest, in addCardInput) (*mcp.CallToolResult, addCardOutput, error) {
	var zero addCardOutput
	note, err := buildNote(in)
	if err != nil {
		return nil, zero, err
	}
	if err := s.ensureNoteType(ctx); err != nil {
		return nil, zero, err
	}
	if err := s.requireDeck(ctx, note.Deck); err != nil {
		return nil, zero, err
	}
	ok, err := s.anki.CanAddNote(ctx, note)
	if err != nil {
		return nil, zero, ankiError(err)
	}
	if !ok {
		return nil, zero, invalidf("duplicate: deck %q already has a note with this front, so it was not added; "+
			"use find_cards to look at the existing card", note.Deck)
	}
	id, err := s.anki.AddNote(ctx, note)
	if err != nil {
		return nil, zero, ankiError(err)
	}
	s.log.InfoContext(ctx, "added note", "note_id", id, "deck", note.Deck)
	return nil, addCardOutput{NoteID: id, Deck: note.Deck, Tags: note.Tags}, nil
}

// buildNote validates add_card's input and builds the note to add.
func buildNote(in addCardInput) (ankiconnect.Note, error) {
	var zero ankiconnect.Note
	deck := in.Deck
	if strings.TrimSpace(deck) == "" {
		return zero, invalidf("deck is required; call list_decks for the deck names")
	}
	format := in.Format
	if format == "" {
		format = formatText
	}
	if format != formatText && format != formatHTML {
		return zero, invalidf("format must be %q or %q, not %q", formatText, formatHTML, in.Format)
	}
	fields := map[string]string{}
	for _, f := range []struct{ name, field, value string }{
		{"front", notetype.FrontField, in.Front},
		{"back", notetype.BackField, in.Back},
	} {
		if strings.TrimSpace(f.value) == "" {
			return zero, invalidf("%s must not be empty", f.name)
		}
		if n := utf8.RuneCountInString(f.value); n > maxFieldLen {
			return zero, invalidf("%s is too long: %d characters, at most %d", f.name, n, maxFieldLen)
		}
		v := f.value
		if format == formatText {
			v = textToHTML(v)
		}
		fields[f.field] = v
	}
	tags, err := noteTags(in.Tags)
	if err != nil {
		return zero, err
	}
	return ankiconnect.Note{Deck: deck, NoteType: notetype.Name, Fields: fields, Tags: tags}, nil
}

// noteTags validates the agent's tags and appends AgentTag. Duplicates are
// dropped.
func noteTags(in []string) ([]string, error) {
	if len(in) > maxTags {
		return nil, invalidf("too many tags: %d, at most %d", len(in), maxTags)
	}
	tags := make([]string, 0, len(in)+1)
	for _, t := range in {
		switch {
		case t == "":
			return nil, invalidf("tags must not be empty")
		case strings.ContainsFunc(t, unicode.IsSpace):
			return nil, invalidf("tag %q contains a space; tags must be single words (use - or :: instead)", t)
		}
		if !slices.Contains(tags, t) {
			tags = append(tags, t)
		}
	}
	if !slices.Contains(tags, AgentTag) {
		tags = append(tags, AgentTag)
	}
	return tags, nil
}

// ensureNoteType makes sure the note type exists, creating it if missing.
// It succeeds at most once per Server; after a failure the next call tries
// again. It never overwrites a note type that differs.
func (s *Server) ensureNoteType(ctx context.Context) error {
	s.noteTypeMu.Lock()
	defer s.noteTypeMu.Unlock()
	if s.noteTypeReady {
		return nil
	}
	created, err := notetype.Ensure(ctx, s.anki)
	if err != nil {
		return ankiError(err)
	}
	if created {
		s.log.InfoContext(ctx, "created note type", "name", notetype.Name)
	}
	s.noteTypeReady = true
	return nil
}

type syncOutput struct {
	Status string `json:"status" jsonschema:"synced"`
}

func (s *Server) sync(ctx context.Context, _ *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, syncOutput, error) {
	if err := s.anki.Sync(ctx); err != nil {
		return nil, syncOutput{}, fmt.Errorf("sync failed: %w. If Anki shows a dialog (for example login, or choosing upload or "+
			"download for a full sync), ask the user to resolve it in Anki, then retry", ankiError(err))
	}
	s.log.InfoContext(ctx, "synced")
	return nil, syncOutput{Status: "synced"}, nil
}
