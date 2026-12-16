package main

import (
	"bytes"
	"context"
	"net"
	"strings"
	"testing"

	"github.com/aleemkin/ankitool/internal/ankiconnect/ankiconnecttest"
	"github.com/aleemkin/ankitool/internal/notetype"
)

// runWith runs ankitool with args against a fake environment.
func runWith(t *testing.T, env map[string]string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	if env == nil {
		env = map[string]string{}
	}
	if env["ANKITOOL_DB"] == "" {
		env["ANKITOOL_DB"] = t.TempDir() + "/exams.db"
	}
	var out, errb bytes.Buffer
	code = run(context.Background(), args, streams{In: strings.NewReader(""), Out: &out, Err: &errb},
		func(k string) string { return env[k] })
	return code, out.String(), errb.String()
}

func TestUsage(t *testing.T) {
	code, out, _ := runWith(t, nil)
	if code != exitOK || !strings.Contains(out, "Commands:") {
		t.Fatalf("no args: code %d, out %q", code, out)
	}
	code, _, errOut := runWith(t, nil, "nope")
	if code != exitUsage || !strings.Contains(errOut, `unknown command "nope"`) {
		t.Fatalf("unknown command: code %d, err %q", code, errOut)
	}
	code, _, _ = runWith(t, nil, "decks", "extra")
	if code != exitUsage {
		t.Fatalf("extra arg: code %d; want %d", code, exitUsage)
	}
}

func TestUnreachableExitCode(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()

	code, _, errOut := runWith(t, map[string]string{"ANKICONNECT_URL": "http://" + addr}, "decks")
	if code != exitUnreachable || !strings.Contains(errOut, "hint:") {
		t.Fatalf("code %d, err %q; want %d with a hint", code, errOut, exitUnreachable)
	}
}

func TestDecks(t *testing.T) {
	f := ankiconnecttest.New(t)
	f.AddCard("Redis", "Basic", [][2]string{{"Front", "q"}, {"Back", "a"}})
	code, out, errOut := runWith(t, map[string]string{"ANKICONNECT_URL": f.URL()}, "decks")
	if code != exitOK || !strings.Contains(out, "Redis") || !strings.Contains(out, "Profile: test") {
		t.Fatalf("code %d, out %q, err %q", code, out, errOut)
	}
}

func TestSetupAndSync(t *testing.T) {
	f := ankiconnecttest.New(t)
	f.Key = "k"
	env := map[string]string{"ANKICONNECT_URL": f.URL(), "ANKICONNECT_KEY": "k"}

	code, out, errOut := runWith(t, env, "setup")
	if code != exitOK || !strings.Contains(out, "Created") {
		t.Fatalf("setup: code %d, out %q, err %q", code, out, errOut)
	}
	if _, ok := f.NoteTypes[notetype.Name]; !ok {
		t.Fatal("setup did not create the note type")
	}
	if code, out, _ = runWith(t, env, "setup"); !strings.Contains(out, "up to date") {
		t.Fatalf("second setup: code %d, out %q", code, out)
	}
	if code, _, _ = runWith(t, env, "sync"); code != exitOK || f.Syncs != 1 {
		t.Fatalf("sync: code %d, syncs %d", code, f.Syncs)
	}
}

func TestWrongKey(t *testing.T) {
	f := ankiconnecttest.New(t)
	f.Key = "right"
	code, _, errOut := runWith(t, map[string]string{"ANKICONNECT_URL": f.URL(), "ANKICONNECT_KEY": "wrong"}, "decks")
	if code != exitError || !strings.Contains(errOut, "ANKICONNECT_KEY") {
		t.Fatalf("code %d, err %q", code, errOut)
	}
}
