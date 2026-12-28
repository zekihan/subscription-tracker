package tracker

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"
)

// maxProblems is how many wrong entries one answer names.
const maxProblems = 10

// wholeInput is the field of what is wrong with all of the input.
const wholeInput = "the input"

// problems collects what is wrong with the entries of a request's lists, so
// that all of them can be corrected at once.
type problems []*Error

// at adds what is wrong with one entry, such as charges[3].
func (found *problems) at(list string, index int, errs ...error) {
	path := fmt.Sprintf("%s[%d]", list, index)

	for _, err := range errs {
		if err == nil {
			continue
		}

		named := &Error{Code: CodeInvalid, Message: path + ": " + err.Error(), field: "", rule: ""}

		if refusal, ok := errors.AsType[*Error](err); ok {
			named.Code = refusal.Code

			switch refusal.field {
			case "":
			case wholeInput:
				named.Message = path + ": " + refusal.rule
			default:
				named.Message = path + "." + refusal.field + ": " + refusal.rule
			}
		}

		*found = append(*found, named)
	}
}

// names adds the names of a list that are empty or too long.
func (found *problems) names(list string, names []string) {
	for index, name := range names {
		if length := utf8.RuneCountInString(trimName(name)); length < 1 || length > maxName {
			found.at(list, index, errNameLength)
		}
	}
}

var errNameLength = errors.New("must have 1 to 100 characters")

// refusal returns one error with a line for each problem, or nil.
func (found *problems) refusal() error {
	if len(*found) == 0 {
		return nil
	}

	code := (*found)[0].Code
	lines := make([]string, 0, maxProblems+1)

	for index, problem := range *found {
		if problem.Code != code {
			code = CodeInvalid
		}

		if index < maxProblems {
			lines = append(lines, problem.Message)
		}
	}

	if more := len(*found) - maxProblems; more > 0 {
		lines = append(lines, fmt.Sprintf("and %d more", more))
	}

	return &Error{Code: code, Message: strings.Join(lines, "\n"), field: "", rule: ""}
}

// inputError names the field that JSON input has wrong, where the decoder
// knows it.
func inputError(err error) *Error {
	if refusal, ok := errors.AsType[*Error](err); ok {
		return refusal
	}

	if wrong, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
		return invalid(cmp.Or(wrong.Field, wholeInput), typeRule(wrong.Type))
	}

	if quoted, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
		return invalid(strings.Trim(quoted, `"`), "is an unknown field")
	}

	return invalid(wholeInput, "is not valid: "+strings.TrimPrefix(err.Error(), "json: "))
}

func typeRule(want reflect.Type) string {
	if want == nil {
		return "has the wrong type"
	}

	switch want.Kind() { //nolint:exhaustive // The other kinds share a text.
	case reflect.Int, reflect.Int64:
		return "must be a whole number"
	case reflect.String:
		return "must be a text"
	case reflect.Bool:
		return "must be true or false"
	case reflect.Slice:
		return "must be a list"
	case reflect.Struct:
		return "must be an object"
	default:
		return "has the wrong type"
	}
}

// UnmarshalJSON decodes each entry on its own and keeps what is wrong with it,
// to name it together with wrong values.
func (input *RecordInput) UnmarshalJSON(data []byte) error {
	var outer struct {
		ID      string            `json:"id"`
		Charges []json.RawMessage `json:"charges"`
	}

	err := decodeStrictly(data, &outer)
	if err != nil {
		return err
	}

	input.ID, input.Charges = outer.ID, make([]ChargeInput, len(outer.Charges))
	input.wrong = make([]*Error, len(outer.Charges))

	for index, entry := range outer.Charges {
		err = decodeStrictly(entry, &input.Charges[index])
		if err != nil {
			input.wrong[index] = inputError(err)
		}
	}

	return nil
}

// problemsOf returns what is wrong with an entry: a field of the wrong type or
// an unknown one, and then the values of the others.
func (input *RecordInput) problemsOf(index int, values []error) []error {
	if index >= len(input.wrong) || input.wrong[index] == nil {
		return values
	}

	wrong := input.wrong[index]
	if wrong.field == wholeInput {
		return []error{wrong}
	}

	return append([]error{wrong}, slices.DeleteFunc(values, func(err error) bool {
		refusal, ok := errors.AsType[*Error](err)

		return ok && refusal.field == wrong.field
	})...)
}
