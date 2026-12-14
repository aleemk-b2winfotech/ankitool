// Package ankiconnect is a small, typed client for the AnkiConnect add-on
// (https://foosoft.net/projects/anki-connect/), API version 6.
//
// The client only talks HTTP to a running Anki desktop. It never reads Anki's
// database directly. Every call has a deadline, so a busy or blocked Anki can
// never hang the caller forever.
package ankiconnect

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	// DefaultURL is where AnkiConnect listens unless its config is changed.
	DefaultURL = "http://127.0.0.1:8765"

	// APIVersion is the AnkiConnect API version this client speaks.
	APIVersion = 6

	// DefaultTimeout bounds ordinary calls.
	DefaultTimeout = 10 * time.Second

	// SyncTimeout bounds the sync action, which talks to a remote server.
	SyncTimeout = 2 * time.Minute

	// maxResponseBytes caps how much of a response body is read.
	maxResponseBytes = 64 << 20
)

// Client calls AnkiConnect. The zero value is not usable; use New.
// A Client is safe for concurrent use.
type Client struct {
	url     string
	key     string
	http    *http.Client
	timeout time.Duration
}

// Option configures a Client.
type Option func(*Client)

// WithHTTPClient replaces the underlying HTTP client (useful in tests).
func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.http = h } }

// WithTimeout changes the default per-call timeout.
func WithTimeout(d time.Duration) Option { return func(c *Client) { c.timeout = d } }

// New returns a client for the AnkiConnect server at url. key is the
// AnkiConnect apiKey and may be empty when none is configured.
func New(url, key string, opts ...Option) *Client {
	if url == "" {
		url = DefaultURL
	}
	c := &Client{url: url, key: key, http: &http.Client{}, timeout: DefaultTimeout}
	for _, o := range opts {
		o(c)
	}
	return c
}

// URL returns the AnkiConnect endpoint this client talks to.
func (c *Client) URL() string { return c.url }

type request struct {
	Action  string `json:"action"`
	Version int    `json:"version"`
	Params  any    `json:"params,omitempty"`
	Key     string `json:"key,omitempty"`
}

// Call invokes an AnkiConnect action with the default timeout and decodes the
// result into out (which may be nil). Prefer the typed methods; Call exists
// for actions this package does not wrap yet.
func (c *Client) Call(ctx context.Context, action string, params, out any) error {
	return c.call(ctx, c.timeout, action, params, out)
}

func (c *Client) call(ctx context.Context, timeout time.Duration, action string, params, out any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	body, err := json.Marshal(request{Action: action, Version: APIVersion, Params: params, Key: c.key})
	if err != nil {
		return fmt.Errorf("ankiconnect: encode %s: %w", action, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("ankiconnect: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return classifyTransportError(c.url, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return classifyTransportError(c.url, err)
	}
	if resp.StatusCode != http.StatusOK {
		return &NotAnkiConnectError{URL: c.url, Reason: fmt.Sprintf("HTTP status %d", resp.StatusCode)}
	}
	return decodeEnvelope(c.url, action, raw, out)
}

// decodeEnvelope checks that raw is an AnkiConnect v6 response
// ({"result": ..., "error": ...}) and decodes the result into out.
func decodeEnvelope(url, action string, raw []byte, out any) error {
	var env map[string]json.RawMessage
	if err := json.Unmarshal(raw, &env); err != nil {
		return &NotAnkiConnectError{URL: url, Reason: "response is not a JSON object"}
	}
	rawResult, hasResult := env["result"]
	rawErr, hasErr := env["error"]
	if !hasResult || !hasErr || len(env) != 2 {
		return &NotAnkiConnectError{URL: url, Reason: "response is not an AnkiConnect v6 envelope"}
	}
	var msg *string
	if err := json.Unmarshal(rawErr, &msg); err != nil {
		return &NotAnkiConnectError{URL: url, Reason: "error field is not a string"}
	}
	if msg != nil {
		return &APIError{Action: action, Message: *msg}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(rawResult, out); err != nil {
		return fmt.Errorf("ankiconnect: decode %s result: %w", action, err)
	}
	return nil
}

// Check verifies that the endpoint is AnkiConnect and speaks API version 6
// or newer. Call it before sending anything that matters.
func (c *Client) Check(ctx context.Context) error {
	v, err := c.Version(ctx)
	if err != nil {
		return err
	}
	if v < APIVersion {
		return fmt.Errorf("ankiconnect: server speaks API version %d, need %d or newer", v, APIVersion)
	}
	return nil
}

// errorsAsAPI reports whether err is an *APIError and returns it.
func errorsAsAPI(err error) (*APIError, bool) {
	var apiErr *APIError
	ok := errors.As(err, &apiErr)
	return apiErr, ok
}
