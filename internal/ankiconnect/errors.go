package ankiconnect

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"syscall"
)

// ErrUnreachable means nothing accepted the connection: Anki is not running,
// or AnkiConnect could not bind its port.
var ErrUnreachable = errors.New("ankiconnect: not reachable")

// ErrTimeout means the server accepted the request but did not answer in
// time. AnkiConnect runs on Anki's main thread, so an open modal dialog in
// Anki is the usual cause.
var ErrTimeout = errors.New("ankiconnect: timed out")

// UnreachableError wraps ErrUnreachable with the URL that was tried.
type UnreachableError struct {
	URL string
	Err error
}

func (e *UnreachableError) Error() string {
	return fmt.Sprintf("ankiconnect: nothing is listening on %s (is Anki running?)", e.URL)
}

func (e *UnreachableError) Unwrap() []error { return []error{ErrUnreachable, e.Err} }

// TimeoutError wraps ErrTimeout with the URL that was tried.
type TimeoutError struct {
	URL string
	Err error
}

func (e *TimeoutError) Error() string {
	return fmt.Sprintf("ankiconnect: %s did not answer in time (close any open dialog in Anki)", e.URL)
}

func (e *TimeoutError) Unwrap() []error { return []error{ErrTimeout, e.Err} }

// NotAnkiConnectError means something answered on the URL, but it is not
// AnkiConnect: usually another program holds the port.
type NotAnkiConnectError struct {
	URL    string
	Reason string
}

func (e *NotAnkiConnectError) Error() string {
	return fmt.Sprintf("ankiconnect: %s is not AnkiConnect (%s); another program may hold the port", e.URL, e.Reason)
}

// APIError is an error reported by AnkiConnect itself, such as a wrong API
// key, an unknown deck or a duplicate note.
type APIError struct {
	Action  string
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("ankiconnect: %s: %s", e.Action, e.Message)
}

// IsUnsupportedAction reports whether err says the installed AnkiConnect does
// not know the action (an older add-on version).
func IsUnsupportedAction(err error) bool {
	apiErr, ok := errorsAsAPI(err)
	return ok && strings.Contains(strings.ToLower(apiErr.Message), "unsupported action")
}

// IsAuthError reports whether err says the API key is missing or wrong.
func IsAuthError(err error) bool {
	apiErr, ok := errorsAsAPI(err)
	return ok && strings.Contains(strings.ToLower(apiErr.Message), "api key")
}

func classifyTransportError(url string, err error) error {
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return &UnreachableError{URL: url, Err: err}
	case errors.Is(err, context.DeadlineExceeded):
		return &TimeoutError{URL: url, Err: err}
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return &TimeoutError{URL: url, Err: err}
	}
	// Any other failure to connect (e.g. WSAECONNREFUSED on Windows, which
	// does not match syscall.ECONNREFUSED) also means nobody is listening.
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		return &UnreachableError{URL: url, Err: err}
	}
	return fmt.Errorf("ankiconnect: request to %s failed: %w", url, err)
}
