// Package notetype owns the "Basic (long answer)" note type: a Basic-style
// card with a multi-line answer box on the front and a side-by-side
// comparison on the back. The templates are embedded in the binary, so the
// note type can be created on any Anki profile from ankitool alone.
package notetype

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/aleemkin/ankitool/internal/ankiconnect"
)

const (
	// Name is the note type's name in Anki.
	Name = "Basic (long answer)"
	// CardName is the name of its only card template.
	CardName = "Card 1"
	// FrontField is the first field: the question. Never rename or reorder
	// the fields: that is a schema change in Anki and forces a full sync.
	FrontField = "Front"
	// BackField is the second field: the correct answer.
	BackField = "Back"
)

var (
	//go:embed templates/front.html
	frontTemplate string
	//go:embed templates/back.html
	backTemplate string
	//go:embed templates/style.css
	css string
)

// ErrDiffers means the note type exists in Anki but its templates or CSS
// differ from the ones embedded in this binary.
var ErrDiffers = errors.New("note type differs from ankitool's version; run `ankitool setup` to update it")

// Anki is the part of the AnkiConnect client this package needs.
type Anki interface {
	ModelNames(ctx context.Context) ([]string, error)
	CreateModel(ctx context.Context, m ankiconnect.Model) error
	ModelTemplates(ctx context.Context, model string) (map[string]ankiconnect.Template, error)
	ModelStyling(ctx context.Context, model string) (string, error)
	UpdateModelTemplates(ctx context.Context, model string, templates map[string]ankiconnect.Template) error
	UpdateModelStyling(ctx context.Context, model, css string) error
}

// Model returns the full note type definition embedded in the binary.
func Model() ankiconnect.Model {
	return ankiconnect.Model{
		Name:      Name,
		Fields:    []string{FrontField, BackField},
		CSS:       css,
		Templates: []ankiconnect.CardTemplate{{Name: CardName, Front: frontTemplate, Back: backTemplate}},
	}
}

// Status is the result of comparing Anki's note type with the embedded one.
type Status int

const (
	// Missing means no note type with this name exists.
	Missing Status = iota
	// UpToDate means it exists and matches the embedded version.
	UpToDate
	// Different means it exists but its templates or CSS differ.
	Different
)

func (s Status) String() string {
	return [...]string{"missing", "up to date", "different"}[s]
}

// Inspect reports how Anki's note type compares with the embedded one.
func Inspect(ctx context.Context, a Anki) (Status, error) {
	names, err := a.ModelNames(ctx)
	if err != nil {
		return 0, err
	}
	if !slices.Contains(names, Name) {
		return Missing, nil
	}
	tmpls, err := a.ModelTemplates(ctx, Name)
	if err != nil {
		return 0, err
	}
	style, err := a.ModelStyling(ctx, Name)
	if err != nil {
		return 0, err
	}
	t, ok := tmpls[CardName]
	if !ok || !Same(t.Front, frontTemplate) || !Same(t.Back, backTemplate) || !Same(style, css) {
		return Different, nil
	}
	return UpToDate, nil
}

// Ensure creates the note type if it is missing. It never overwrites an
// existing one: if Anki's version differs it returns ErrDiffers, leaving the
// decision to the user (`ankitool setup`). Safe to call from the MCP server.
func Ensure(ctx context.Context, a Anki) (created bool, err error) {
	st, err := Inspect(ctx, a)
	if err != nil {
		return false, err
	}
	switch st {
	case Missing:
		if err := a.CreateModel(ctx, Model()); err != nil {
			return false, fmt.Errorf("create note type %q: %w", Name, err)
		}
		return true, nil
	case Different:
		return false, ErrDiffers
	}
	return false, nil
}

// Install creates the note type, or overwrites its templates and CSS with the
// embedded version. Fields are never changed. It returns the status before
// the call. Intended for the interactive `ankitool setup` command only.
func Install(ctx context.Context, a Anki) (before Status, err error) {
	before, err = Inspect(ctx, a)
	if err != nil {
		return before, err
	}
	switch before {
	case Missing:
		if err := a.CreateModel(ctx, Model()); err != nil {
			return before, fmt.Errorf("create note type %q: %w", Name, err)
		}
	case Different:
		t := map[string]ankiconnect.Template{CardName: {Front: frontTemplate, Back: backTemplate}}
		if err := a.UpdateModelTemplates(ctx, Name, t); err != nil {
			return before, fmt.Errorf("update templates of %q: %w", Name, err)
		}
		if err := a.UpdateModelStyling(ctx, Name, css); err != nil {
			return before, fmt.Errorf("update styling of %q: %w", Name, err)
		}
	}
	return before, nil
}

// Same compares two templates, ignoring differences Anki may introduce when
// saving: line endings and leading/trailing whitespace on each line.
func Same(a, b string) bool { return normalize(a) == normalize(b) }

func normalize(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	out := lines[:0]
	for _, l := range lines {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}
