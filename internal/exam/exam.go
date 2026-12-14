// Package exam draws written-exam questions from Anki and runs an exam
// session: it records every graded answer in the exam database as soon as it
// is given, keeps time, and scores the result.
//
// The package is independent of any user interface. It talks to Anki and to
// the exam database through the small interfaces below, so it can be tested
// with fakes. It never changes Anki scheduling: the only write it can make to
// Anki is adding the [WeakTag] tag to notes (see [TagWeak]).
package exam

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/aleemkin/ankitool/internal/ankiconnect"
	"github.com/aleemkin/ankitool/internal/store"
)

// WeakTag is the tag added to notes answered wrong or partially, so they can
// be studied in a filtered deck (search `tag:exam-weak`).
const WeakTag = "exam-weak"

// Tagger adds tags to notes. *ankiconnect.Client implements it.
type Tagger interface {
	AddTags(ctx context.Context, noteIDs []int64, tags []string) error
}

// Anki is what an exam needs from AnkiConnect. *ankiconnect.Client
// implements it.
type Anki interface {
	Tagger
	Check(ctx context.Context) error
	FindCards(ctx context.Context, query string) ([]int64, error)
	CardsInfo(ctx context.Context, ids []int64) ([]ankiconnect.CardInfo, error)
	NotesInfo(ctx context.Context, ids []int64) ([]ankiconnect.NoteInfo, error)
}

// Recorder stores exam sessions and answers. *store.Store implements it.
type Recorder interface {
	StartExam(ctx context.Context, query string, requested int, now time.Time) (store.Exam, error)
	SaveAnswer(ctx context.Context, a store.Answer) error
	FinishExam(ctx context.Context, examID int64, now time.Time) error
}

// TagMode says whether to tag weak notes with [WeakTag] after an exam.
type TagMode string

// Tag modes, as accepted by the --tag-weak flag.
const (
	TagAsk TagMode = "ask"
	TagYes TagMode = "yes"
	TagNo  TagMode = "no"
)

// ParseTagMode parses "ask", "yes" or "no".
func ParseTagMode(s string) (TagMode, error) {
	switch m := TagMode(s); m {
	case TagAsk, TagYes, TagNo:
		return m, nil
	}
	return "", fmt.Errorf("invalid tag mode %q (want ask, yes or no)", s)
}

// TagWeak adds [WeakTag] to the given notes. It only adds a tag; it never
// touches scheduling, fields or other tags.
func TagWeak(ctx context.Context, t Tagger, noteIDs []int64) error {
	if len(noteIDs) == 0 {
		return nil
	}
	if err := t.AddTags(ctx, slices.Clone(noteIDs), []string{WeakTag}); err != nil {
		return fmt.Errorf("tag weak notes: %w", err)
	}
	return nil
}
