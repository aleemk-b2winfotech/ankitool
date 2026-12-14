package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aleemkin/ankitool/internal/ankiconnect/ankiconnecttest"
	"github.com/aleemkin/ankitool/internal/store"
)

// syncBuffer is a bytes.Buffer safe for concurrent writes and reads.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// mcpRun starts `ankitool mcp` with pipes for stdin and stdout and returns
// a connected client session, everything written to stdout and stderr, and
// a channel with the exit code.
func mcpRun(t *testing.T, ctx context.Context, env map[string]string) (*mcp.ClientSession, *syncBuffer, *syncBuffer, <-chan int) {
	t.Helper()
	stdinR, stdinW := io.Pipe()
	stdoutR, stdoutW := io.Pipe()
	var stdout, stderr syncBuffer

	code := make(chan int, 1)
	go func() {
		c := run(ctx, []string{"mcp"},
			streams{In: stdinR, Out: io.MultiWriter(&stdout, stdoutW), Err: &stderr},
			func(k string) string { return env[k] })
		_ = stdoutW.Close()
		code <- c
	}()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0.0.1"}, nil)
	cs, err := client.Connect(ctx, &mcp.IOTransport{Reader: stdoutR, Writer: stdinW}, nil)
	if err != nil {
		t.Fatalf("connect: %v (stderr: %s)", err, stderr.String())
	}
	return cs, &stdout, &stderr, code
}

func waitCode(t *testing.T, code <-chan int) int {
	t.Helper()
	select {
	case c := <-code:
		return c
	case <-time.After(10 * time.Second):
		t.Fatal("ankitool mcp did not exit")
		return -1
	}
}

func TestMCPStdoutCarriesOnlyProtocol(t *testing.T) {
	f := ankiconnecttest.New(t)
	f.AddCard("Redis", "Basic", [][2]string{{"Front", "q"}, {"Back", "a"}})
	dbPath := filepath.Join(t.TempDir(), "exams.db")
	env := map[string]string{"ANKICONNECT_URL": f.URL(), "ANKITOOL_DB": dbPath}

	cs, stdout, stderr, code := mcpRun(t, context.Background(), env)
	ctx := context.Background()
	for _, call := range []mcp.CallToolParams{
		{Name: "list_decks"},
		{Name: "add_card", Arguments: map[string]any{"deck": "Redis", "front": "new q", "back": "a"}},
		{Name: "add_card", Arguments: map[string]any{"deck": "Nope", "front": "x", "back": "y"}},
		{Name: "exam_results"},
	} {
		if _, err := cs.CallTool(ctx, &call); err != nil {
			t.Fatalf("%s: %v", call.Name, err)
		}
	}
	if err := cs.Close(); err != nil {
		t.Fatal(err)
	}
	if c := waitCode(t, code); c != exitOK {
		t.Fatalf("exit code %d; stderr: %s", c, stderr.String())
	}

	sc := bufio.NewScanner(strings.NewReader(stdout.String()))
	sc.Buffer(nil, 1<<20)
	lines := 0
	for sc.Scan() {
		lines++
		var msg struct {
			JSONRPC string `json:"jsonrpc"`
		}
		if err := json.Unmarshal(sc.Bytes(), &msg); err != nil || msg.JSONRPC != "2.0" {
			t.Errorf("stdout line %d is not a JSON-RPC message: %q", lines, sc.Text())
		}
	}
	if lines == 0 {
		t.Error("nothing was written to stdout")
	}
	if !strings.Contains(stderr.String(), "serving MCP on stdio") || !strings.Contains(stderr.String(), "added note") {
		t.Errorf("stderr lacks the expected logs: %s", stderr.String())
	}
	if _, err := os.Stat(dbPath); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("exam database was created (stat: %v); want it left alone", err)
	}
}

func TestMCPStopsOnCancel(t *testing.T) {
	env := map[string]string{"ANKICONNECT_URL": "http://127.0.0.1:1", "ANKITOOL_DB": filepath.Join(t.TempDir(), "exams.db")}
	ctx, cancel := context.WithCancel(context.Background())
	cs, _, stderr, code := mcpRun(t, ctx, env)
	defer cs.Close()
	cancel()
	if c := waitCode(t, code); c != exitOK {
		t.Fatalf("exit code %d; stderr: %s", c, stderr.String())
	}
}

func TestMCPRejectsArguments(t *testing.T) {
	code, out, _ := runWith(t, nil, "mcp", "extra")
	if code != exitUsage || out != "" {
		t.Fatalf("code %d, stdout %q; want %d and no output", code, out, exitUsage)
	}
}

func TestLazyExams(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sub", "exams.db")
	l := &lazyExams{path: path}
	t.Cleanup(func() { _ = l.Close() })

	exams, err := l.RecentExams(ctx, 5)
	if err != nil || len(exams) != 0 {
		t.Fatalf("missing database: %v, %v; want no exams", exams, err)
	}
	if answers, err := l.Answers(ctx, store.AnswerFilter{}); err != nil || len(answers) != 0 {
		t.Fatalf("missing database: %v, %v; want no answers", answers, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("database was created: %v", err)
	}

	// An exam taken while the server runs shows up on the next call.
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.StartExam(ctx, "deck:Redis", 3, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	exams, err = l.RecentExams(ctx, 5)
	if err != nil || len(exams) != 1 || exams[0].Query != "deck:Redis" {
		t.Fatalf("got %v, %v; want the new exam", exams, err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
}
