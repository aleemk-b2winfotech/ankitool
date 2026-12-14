package mcpserver

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aleemkin/ankitool/internal/ankiconnect"
	"github.com/aleemkin/ankitool/internal/ankiconnect/ankiconnecttest"
	"github.com/aleemkin/ankitool/internal/notetype"
)

// connect starts s on an in-memory transport and returns a connected client
// session. The session and server are shut down when the test ends.
func connect(t *testing.T, s *Server) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	serverT, clientT := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx, serverT) }()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0.0.1"}, nil)
	cs, err := client.Connect(ctx, clientT, nil)
	if err != nil {
		cancel()
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() {
		_ = cs.Close()
		cancel()
		if err := <-done; err != nil {
			t.Logf("server exited: %v", err) // expected after Close
		}
	})
	return cs
}

// newFake returns a fake AnkiConnect and a session to a server using it.
func newFake(t *testing.T, exams ExamSource) (*ankiconnecttest.Fake, *mcp.ClientSession) {
	t.Helper()
	f := ankiconnecttest.New(t)
	return f, connect(t, New(f.Client(), exams))
}

// callTool calls a tool and fails the test on protocol errors. It returns
// the result's text and whether it was a tool error.
func callTool(t *testing.T, cs *mcp.ClientSession, name string, args any) (text string, isError bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: protocol error: %v", name, err)
	}
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String(), res.IsError
}

// callOK calls a tool that must succeed and decodes its structured output.
func callOK[T any](t *testing.T, cs *mcp.ClientSession, name string, args any) T {
	t.Helper()
	text, isErr := callTool(t, cs, name, args)
	if isErr {
		t.Fatalf("%s: tool error: %s", name, text)
	}
	var out T
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%s: decode %q: %v", name, text, err)
	}
	return out
}

// callErr calls a tool that must fail and returns the error text.
func callErr(t *testing.T, cs *mcp.ClientSession, name string, args any) string {
	t.Helper()
	text, isErr := callTool(t, cs, name, args)
	if !isErr {
		t.Fatalf("%s: succeeded with %s; want a tool error", name, text)
	}
	return text
}

// closedURL returns a URL on which nothing listens.
func closedURL(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	return "http://" + addr
}

// seedCard adds a Front/Back card and lets edit change its scheduling state.
func seedCard(f *ankiconnecttest.Fake, deck, front, back string, edit func(*ankiconnect.CardInfo)) int64 {
	id, _ := f.AddCard(deck, "Basic", [][2]string{{notetype.FrontField, front}, {notetype.BackField, back}})
	if edit != nil {
		f.Lock()
		c := f.Cards[id]
		edit(&c)
		f.Cards[id] = c
		f.Unlock()
	}
	return id
}
