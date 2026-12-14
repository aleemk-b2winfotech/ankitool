package mcpserver

import (
	"errors"
	"fmt"

	"github.com/aleemkin/ankitool/internal/ankiconnect"
	"github.com/aleemkin/ankitool/internal/config"
	"github.com/aleemkin/ankitool/internal/notetype"
)

// toolError is an error whose text is written for the agent: it says what
// went wrong and what to do about it. It wraps the underlying error so
// callers can still use errors.Is and errors.As.
type toolError struct {
	msg string
	err error
}

func (e *toolError) Error() string {
	if e.err == nil {
		return e.msg
	}
	return e.msg + " (" + e.err.Error() + ")"
}

func (e *toolError) Unwrap() error { return e.err }

// invalidf reports bad tool input.
func invalidf(format string, args ...any) error {
	return &toolError{msg: fmt.Sprintf(format, args...)}
}

// ankiError turns a failed Anki call into an actionable message. The SDK
// returns it to the agent as a tool error result (IsError), so the server
// keeps running whatever Anki does.
func ankiError(err error) error {
	var (
		nac *ankiconnect.NotAnkiConnectError
		api *ankiconnect.APIError
	)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, notetype.ErrDiffers):
		return &toolError{
			msg: "the \"" + notetype.Name + "\" note type in Anki differs from ankitool's version, " +
				"and the MCP server never overwrites it. Ask the user to run `ankitool setup` in a terminal, then retry",
			err: err,
		}
	case errors.Is(err, ankiconnect.ErrUnreachable):
		return &toolError{
			msg: "Anki is not running, or the AnkiConnect add-on is not installed. " +
				"Ask the user to start Anki, then retry",
			err: err,
		}
	case errors.Is(err, ankiconnect.ErrTimeout):
		return &toolError{
			msg: "Anki did not answer in time; usually a dialog is open in Anki. " +
				"Ask the user to close any open dialog in Anki, then retry",
			err: err,
		}
	case errors.As(err, &nac):
		return &toolError{
			msg: "another program is answering on AnkiConnect's port. " +
				"Ask the user to run `ankitool port` in a terminal to see which one",
			err: err,
		}
	case ankiconnect.IsAuthError(err):
		return &toolError{
			msg: "AnkiConnect refused the API key. Ask the user to set " + config.EnvKey +
				" in this MCP server's configuration to AnkiConnect's apiKey",
			err: err,
		}
	case errors.As(err, &api):
		return &toolError{msg: "Anki refused the request: " + api.Message, err: err}
	}
	return &toolError{msg: "talking to Anki failed", err: err}
}
