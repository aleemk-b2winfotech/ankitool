package ankiconnect_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aleemkin/ankitool/internal/ankiconnect"
)

func serve(t *testing.T, h http.HandlerFunc) *ankiconnect.Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return ankiconnect.New(srv.URL, "secret")
}

func TestCallSendsActionVersionAndKey(t *testing.T) {
	var got map[string]any
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &got); err != nil {
			t.Errorf("bad request body: %v", err)
		}
		_, _ = io.WriteString(w, `{"result": 6, "error": null}`)
	})
	v, err := c.Version(context.Background())
	if err != nil || v != 6 {
		t.Fatalf("Version() = %d, %v; want 6, nil", v, err)
	}
	if got["action"] != "version" || got["version"] != float64(6) || got["key"] != "secret" {
		t.Errorf("request = %v", got)
	}
}

func TestAPIError(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"result": null, "error": "valid api key must be provided"}`)
	})
	_, err := c.DeckNames(context.Background())
	var apiErr *ankiconnect.APIError
	if !errors.As(err, &apiErr) || !ankiconnect.IsAuthError(err) {
		t.Fatalf("err = %v; want auth APIError", err)
	}
}

func TestNotAnkiConnect(t *testing.T) {
	cases := map[string]struct {
		status int
		body   string
	}{
		"html page":     {200, `<html>hello</html>`},
		"other json":    {200, `{"ok": true}`},
		"extra keys":    {200, `{"result": 1, "error": null, "x": 2}`},
		"error status":  {404, `{"result": 6, "error": null}`},
		"non-string er": {200, `{"result": null, "error": 5}`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			err := c.Check(context.Background())
			var nac *ankiconnect.NotAnkiConnectError
			if !errors.As(err, &nac) {
				t.Fatalf("err = %v; want NotAnkiConnectError", err)
			}
		})
	}
}

func TestUnreachable(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close() // nothing listens here now

	err = ankiconnect.New("http://"+addr, "").Check(context.Background())
	if !errors.Is(err, ankiconnect.ErrUnreachable) {
		t.Fatalf("err = %v; want ErrUnreachable", err)
	}
}

func TestTimeout(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		<-block
	}))
	// Cleanups run last-in first-out: unblock the handler before closing.
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(block) })

	c := ankiconnect.New(srv.URL, "", ankiconnect.WithTimeout(50*time.Millisecond))
	err := c.Check(context.Background())
	if !errors.Is(err, ankiconnect.ErrTimeout) {
		t.Fatalf("err = %v; want ErrTimeout", err)
	}
}

func TestCheckRejectsOldVersion(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"result": 5, "error": null}`)
	})
	if err := c.Check(context.Background()); err == nil {
		t.Fatal("Check() accepted API version 5")
	}
}

func TestUnsupportedAction(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"result": null, "error": "unsupported action"}`)
	})
	name, err := c.ActiveProfile(context.Background())
	if err != nil || name != "" {
		t.Fatalf("ActiveProfile() = %q, %v; want \"\", nil", name, err)
	}
}
