// Package tracker is the service layer: input checks, storage, history and
// undo around internal/rules, and what the API and the MCP tools return. Wire
// shapes follow docs/API.md and must match web/src/types.ts.
package tracker

import (
	"errors"
	"strconv"

	"github.com/oklog/ulid/v2"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/rules"
)

// Error codes.
const (
	CodeInvalid  = "invalid"
	CodeNotFound = "not_found"
	CodeConflict = "conflict"
	CodeChanged  = "changed"
)

// Error is a refused request.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	// The parts of the message about one field.
	field, rule string
}

func (err *Error) Error() string { return err.Message }

func invalid(field, rule string) *Error {
	return &Error{Code: CodeInvalid, Message: field + " " + rule, field: field, rule: rule}
}

func notFound(what string) *Error {
	return &Error{
		Code: CodeNotFound, Message: what + " not found; it may have been removed",
		field: "", rule: "",
	}
}

func conflict(message string) *Error {
	return &Error{Code: CodeConflict, Message: message, field: "", rule: ""}
}

// refused turns a refusal by the rules into an Error.
func refused(err error) error {
	if err == nil {
		return nil
	}

	if errors.Is(err, rules.ErrBeforeStart) {
		return invalid("the date", err.Error())
	}

	return conflict(err.Error())
}

func validID(id string) bool {
	parsed, err := ulid.ParseStrict(id)

	return err == nil && parsed.String() == id
}

func newID() string { return ulid.Make().String() }

func parseDate(field, text string) (date.Date, error) {
	parsed, err := date.Parse(text)
	if err != nil {
		return 0, invalid(field, err.Error())
	}

	if parsed < date.Of(date.FirstInput, 1, 1) {
		return 0, invalid(field, "must not be before "+strconv.Itoa(date.FirstInput))
	}

	return parsed, nil
}

func parseOptionalDate(field string, text *string) (*date.Date, error) {
	if text == nil {
		return nil, nil //nolint:nilnil // An absent date stays absent.
	}

	parsed, err := parseDate(field, *text)
	if err != nil {
		return nil, err
	}

	return &parsed, nil
}
