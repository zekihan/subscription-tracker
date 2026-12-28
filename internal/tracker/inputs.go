//nolint:tagliatelle // Wire names are snake_case.
package tracker

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/money"
	"github.com/zekihan/subscription-tracker/internal/rules"
	"github.com/zekihan/subscription-tracker/internal/store"
)

const (
	maxName      = 100
	maxListed    = 10
	maxMembers   = 20
	maxSeats     = 1000
	maxAccount   = 200
	maxNotice    = 365
	maxNotes     = 2000
	maxNote      = 200
	maxMethod    = 60
	maxDays      = 3652
	maxMonths    = 120
	daysPerWeek  = 7
	monthsOfYear = 12
)

// Optional distinguishes an absent JSON field from an explicit null.
// Set is true when the field was present; Null is true when it was null.
type Optional[T any] struct {
	Value T
	Set   bool
	Null  bool
}

// IsZero reports whether the field is absent, for JSON tags using omitzero.
func (field Optional[T]) IsZero() bool { return !field.Set }

// MarshalJSON encodes the field value or an explicit null.
func (field Optional[T]) MarshalJSON() ([]byte, error) {
	if !field.Set || field.Null {
		return []byte("null"), nil
	}

	return json.Marshal(field.Value) //nolint:wrapcheck // Match the encoding/json error contract.
}

// UnmarshalJSON records presence and null.
func (field *Optional[T]) UnmarshalJSON(data []byte) error {
	var zero T

	*field = Optional[T]{Set: true, Null: string(data) == "null", Value: zero}
	if field.Null {
		return nil
	}

	return json.Unmarshal(data, &field.Value) //nolint:wrapcheck // Preserve its error types.
}

func none[T any]() Optional[T] {
	return Optional[T]{} //nolint:exhaustruct_v5 // An absent field.
}

func some[T any](value T) Optional[T] { return Optional[T]{Value: value, Set: true, Null: false} }

// AmountInput is an amount as a plain number with a dot. JSON strings and
// numbers are both accepted.
type AmountInput string

// UnmarshalJSON reads a string or a number as it was written.
func (input *AmountInput) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		var text string

		err := json.Unmarshal(data, &text)
		if err != nil {
			return err //nolint:wrapcheck // Preserve its error types.
		}

		*input = AmountInput(text)

		return nil
	}

	*input = AmountInput(data)

	return nil
}

func (input *AmountInput) parse(field, currency string) (int64, error) {
	minor, err := money.Parse(string(*input), currency)
	if err != nil {
		return 0, invalid(field, err.Error())
	}

	return minor, nil
}

// parseCurrency accepts lower case.
func parseCurrency(field, code string) (string, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if _, ok := money.Decimals(code); !ok {
		return "", invalid(field, money.ErrCurrency.Error())
	}

	return code, nil
}

// Details are the fields that a subscription has beside its prices.
type Details struct {
	PaidWith       Optional[string]   `json:"paid_with,omitzero"`
	Account        Optional[string]   `json:"account,omitzero"`
	Notes          Optional[string]   `json:"notes,omitzero"`
	StatementNames Optional[[]string] `json:"statement_names,omitzero"`
	Tags           Optional[[]string] `json:"tags,omitzero"`
	Members        Optional[[]string] `json:"members,omitzero"`
	Seats          Optional[int]      `json:"seats,omitzero"`
	NoticeDays     Optional[int]      `json:"notice_days,omitzero"`
}

// PriceFields are the parts of a price that can change.
type PriceFields struct {
	Kind          *string               `json:"kind,omitempty"`
	Currency      *string               `json:"currency,omitempty"`
	IntervalUnit  *string               `json:"interval_unit,omitempty"`
	IntervalCount *int                  `json:"interval_count,omitempty"`
	BillingDay    *int                  `json:"billing_day,omitempty"`
	Amount        Optional[AmountInput] `json:"amount,omitzero"`
}

func (fields *PriceFields) empty() bool {
	return fields.Kind == nil && !fields.Amount.Set && fields.Currency == nil &&
		fields.IntervalUnit == nil && fields.IntervalCount == nil && fields.BillingDay == nil
}

// apply changes a price and leaves the check of its billing day to checkPrice,
// when the first charge date is known.
//
//nolint:gocyclo // One case for each field.
func (fields *PriceFields) apply(price *rules.Price) error {
	err := fields.applyInterval(price)
	if err != nil {
		return err
	}

	kept := price.Amount

	if fields.Kind != nil && *fields.Kind != price.Kind {
		if *fields.Kind != rules.Fixed && *fields.Kind != rules.Variable {
			return invalid("kind", "must be fixed or variable")
		}

		price.Kind, kept = *fields.Kind, nil
	}

	if fields.Currency != nil {
		code, currencyErr := parseCurrency("currency", *fields.Currency)
		if currencyErr != nil {
			return currencyErr
		}

		if code != price.Currency {
			price.Currency, kept = code, nil
		}
	}

	price.Amount = kept

	switch {
	case fields.Amount.Set && fields.Amount.Null:
		price.Amount = nil
	case fields.Amount.Set:
		amount, amountErr := fields.Amount.Value.parse("amount", price.Currency)
		if amountErr != nil {
			return amountErr
		}

		price.Amount = &amount
	}

	if price.Kind == rules.Fixed && price.Amount == nil {
		return invalid("amount", "is required for a fixed price")
	}

	return nil
}

func (fields *PriceFields) applyInterval(price *rules.Price) error {
	if fields.IntervalUnit != nil && *fields.IntervalUnit != price.Unit {
		price.Unit, price.Count = *fields.IntervalUnit, 1
	}

	if fields.IntervalCount != nil {
		price.Count = *fields.IntervalCount
	}

	if fields.BillingDay != nil {
		price.Day = *fields.BillingDay
	}

	most := map[string]int{
		rules.UnitDay: maxDays, rules.UnitWeek: maxDays / daysPerWeek,
		rules.UnitMonth: maxMonths, rules.UnitYear: maxMonths / monthsOfYear,
	}[price.Unit]

	switch {
	case most == 0:
		return invalid("interval_unit", "must be day, week, month or year")
	case price.Count < 1:
		return invalid("interval_count", "must be at least 1")
	case price.Count > most:
		return invalid("interval_count", "must not make the interval longer than 10 years")
	default:
		return nil
	}
}

// checkPrice checks the billing day: the day of the first charge date, or a
// later one when that date is the last day of its month.
func checkPrice(price *rules.Price) error {
	if price.Unit != rules.UnitMonth && price.Unit != rules.UnitYear {
		if price.Day != 0 {
			return invalid("billing_day", "is only for month and year intervals")
		}

		return nil
	}

	const longest = 31

	first := price.First.Day()
	if price.Day == first ||
		price.Day > first && price.Day <= longest && price.First == price.First.Month().Last() {
		return nil
	}

	return invalid(
		"billing_day",
		"must be the day of the first charge date, or a later one when that is the last day of its month",
	)
}

// apply changes the fields that were given.
func (current *state) applyDetails(sub *subscription, details *Details) error {
	err := applyNumbers(sub, details)
	if err != nil {
		return err
	}

	for _, field := range []struct {
		into  *string
		name  string
		input Optional[string]
		most  int
	}{
		{into: &sub.row.Account, input: details.Account, name: "account", most: maxAccount},
		{into: &sub.row.Notes, input: details.Notes, name: "notes", most: maxNotes},
	} {
		if !field.input.Set {
			continue
		}

		text := strings.TrimSpace(field.input.Value)
		if utf8.RuneCountInString(text) > field.most {
			return invalid(field.name, fmt.Sprintf("must have at most %d characters", field.most))
		}

		*field.into = text
	}

	if details.PaidWith.Set {
		sub.row.PaidWith = nil

		if !details.PaidWith.Null && details.PaidWith.Value != "" {
			method, methodErr := current.findMethod(details.PaidWith.Value)
			if methodErr != nil {
				return methodErr
			}

			sub.row.PaidWith = &method.ID
		}
	}

	return current.applyLists(sub, details)
}

func applyNumbers(sub *subscription, details *Details) error {
	if details.Seats.Set {
		if !details.Seats.Null && (details.Seats.Value < 1 || details.Seats.Value > maxSeats) {
			return invalid("seats", "must be between 1 and 1000")
		}

		sub.row.Seats = details.Seats.pointer()
	}

	if details.NoticeDays.Set {
		if !details.NoticeDays.Null &&
			(details.NoticeDays.Value < 1 || details.NoticeDays.Value > maxNotice) {
			return invalid("notice_days", "must be between 1 and 365, or null for none")
		}

		sub.row.NoticeDays = details.NoticeDays.pointer()
		sub.Notice = details.NoticeDays.Value
	}

	return nil
}

func (field Optional[T]) pointer() *T {
	if !field.Set || field.Null {
		return nil
	}

	value := field.Value

	return &value
}

func (current *state) applyLists(sub *subscription, details *Details) error {
	if details.StatementNames.Set {
		names, err := cleanNames("statement_names", details.StatementNames.Value, maxListed, nil)
		if err != nil {
			return err
		}

		sub.row.StatementNames = names
	}

	if details.Tags.Set {
		names, err := cleanNames("tags", details.Tags.Value, maxListed, current.tags(sub))
		if err != nil {
			return err
		}

		sub.row.Tags = names
	}

	if details.Members.Set {
		names, err := cleanNames("members", details.Members.Value, maxMembers, current.members(sub))
		if err != nil {
			return err
		}

		sub.row.Members = names
	}

	return nil
}

// tags and members return the names that other subscriptions use, so that one
// name is always written in one way.
func (current *state) tags(except *subscription) []string {
	var names []string

	for _, sub := range current.subs {
		if sub != except {
			names = append(names, sub.row.Tags...)
		}
	}

	return names
}

func (current *state) members(except *subscription) []string {
	names := []string{"me"}

	for _, sub := range current.subs {
		if sub != except {
			names = append(names, sub.row.Members...)
		}
	}

	return names
}

func cleanNames(
	field string,
	input []string,
	most int,
	known []string,
) (store.List[string], error) {
	names := store.List[string]{}

	for _, name := range input {
		name = trimName(name)
		if name == "" || utf8.RuneCountInString(name) > maxName {
			return nil, invalid(field, "must have names of 1 to 100 characters")
		}

		if containsName(names, name) {
			continue
		}

		key := normalizeName(name)
		if index := slices.IndexFunc(known, func(other string) bool {
			return normalizeName(other) == key
		}); index >= 0 {
			name = known[index]
		}

		names = append(names, name)
	}

	if len(names) > most {
		return nil, invalid(field, fmt.Sprintf("must have at most %d names", most))
	}

	return names, nil
}

func cleanName(field, input string, most int) (string, error) {
	name := trimName(input)
	if length := utf8.RuneCountInString(name); length < 1 || length > most {
		return "", invalid(field, fmt.Sprintf("must have 1 to %d characters", most))
	}

	return name, nil
}

// findMethod finds a payment method by its ID or name.
func (current *state) findMethod(idOrName string) (*store.PaymentMethod, error) {
	if method := current.method(&idOrName); method != nil {
		return method, nil
	}

	name := normalizeName(idOrName)
	for index := range current.methods {
		if normalizeName(current.methods[index].Name) == name {
			return &current.methods[index], nil
		}
	}

	return nil, notFound("payment method")
}

// longNumber reports more digits in a row than a card's last four, also with
// spaces or dashes between them.
func longNumber(text string) bool {
	const most = 7

	digits := 0

	for _, char := range text {
		switch {
		case unicode.IsDigit(char):
			digits++
		case char != ' ' && char != '-':
			digits = 0
		}

		if digits > most {
			return true
		}
	}

	return false
}

func checkYear(field string, on, today date.Date) error {
	const furthest = 3660 * 3

	if on > today.Add(furthest) {
		return invalid(field, "is too far away")
	}

	return nil
}
