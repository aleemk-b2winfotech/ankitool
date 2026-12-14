package notetype_test

import (
	"context"
	"errors"
	"testing"

	"github.com/aleemkin/ankitool/internal/ankiconnect"
	"github.com/aleemkin/ankitool/internal/ankiconnect/ankiconnecttest"
	"github.com/aleemkin/ankitool/internal/notetype"
)

func TestEnsureCreatesWhenMissing(t *testing.T) {
	ctx := context.Background()
	f := ankiconnecttest.New(t)
	c := f.Client()

	created, err := notetype.Ensure(ctx, c)
	if err != nil || !created {
		t.Fatalf("Ensure() = %v, %v; want true, nil", created, err)
	}
	if st, _ := notetype.Inspect(ctx, c); st != notetype.UpToDate {
		t.Fatalf("after create: status %v", st)
	}
	created, err = notetype.Ensure(ctx, c)
	if err != nil || created {
		t.Fatalf("second Ensure() = %v, %v; want false, nil", created, err)
	}
}

func TestEnsureRefusesToOverwrite(t *testing.T) {
	ctx := context.Background()
	f := ankiconnecttest.New(t)
	f.AddModel(notetype.Name, []string{"Front", "Back"}, map[string]ankiconnect.Template{
		notetype.CardName: {Front: "{{Front}} edited by hand", Back: "{{Back}}"},
	})

	_, err := notetype.Ensure(ctx, f.Client())
	if !errors.Is(err, notetype.ErrDiffers) {
		t.Fatalf("Ensure() err = %v; want ErrDiffers", err)
	}
	if got := f.Models[notetype.Name].Templates[notetype.CardName].Front; got != "{{Front}} edited by hand" {
		t.Fatalf("Ensure() changed the template: %q", got)
	}
}

func TestInstallOverwrites(t *testing.T) {
	ctx := context.Background()
	f := ankiconnecttest.New(t)
	f.AddModel(notetype.Name, []string{"Front", "Back"}, map[string]ankiconnect.Template{
		notetype.CardName: {Front: "old", Back: "old"},
	})

	before, err := notetype.Install(ctx, f.Client())
	if err != nil || before != notetype.Different {
		t.Fatalf("Install() = %v, %v; want Different, nil", before, err)
	}
	if st, _ := notetype.Inspect(ctx, f.Client()); st != notetype.UpToDate {
		t.Fatalf("after install: status %v", st)
	}
}

func TestSameIgnoresWhitespace(t *testing.T) {
	if !notetype.Same("a\r\n  b  \n\n", "a\nb") {
		t.Error("Same() should ignore line endings, indentation and blank lines")
	}
	if notetype.Same("a b", "ab") {
		t.Error("Same() must not ignore spaces inside a line")
	}
}
