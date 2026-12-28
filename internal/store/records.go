//nolint:tagliatelle // Stored rows and exports use snake_case field names.
package store

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/zekihan/subscription-tracker/internal/date"
)

// Tables that hold the owner's records.
const (
	PaymentMethods = "payment_methods"
	Subscriptions  = "subscriptions"
	Prices         = "prices"
	Charges        = "charges"
)

var errColumn = errors.New("column does not hold text")

// List is stored as a JSON array.
type List[T any] []T

// Value encodes the list.
func (list List[T]) Value() (driver.Value, error) {
	if list == nil {
		return "[]", nil
	}

	encoded, err := json.Marshal([]T(list))
	if err != nil {
		return nil, fmt.Errorf("encode list: %w", err)
	}

	return string(encoded), nil
}

// Scan decodes the list.
func (list *List[T]) Scan(value any) error { return scanJSON(value, (*[]T)(list)) }

// MarshalJSON writes an empty list as [].
func (list List[T]) MarshalJSON() ([]byte, error) {
	if list == nil {
		return []byte("[]"), nil
	}

	return json.Marshal([]T(list)) //nolint:wrapcheck // Match the encoding/json error contract.
}

func scanJSON(value, into any) error {
	text, ok := value.(string)
	if !ok {
		return fmt.Errorf("scan %T: %w", value, errColumn)
	}

	err := json.Unmarshal([]byte(text), into)
	if err != nil {
		return fmt.Errorf("decode column: %w", err)
	}

	return nil
}

// Subscription is a stored subscription.
type Subscription struct {
	Seats          *int            `json:"seats"           db:"seats"`
	PaidWith       *string         `json:"paid_with"       db:"paid_with"`
	NoticeDays     *int            `json:"notice_days"     db:"notice_days"`
	ID             string          `json:"id"              db:"id"`
	Name           string          `json:"name"            db:"name"`
	Account        string          `json:"account"         db:"account"`
	Notes          string          `json:"notes"           db:"notes"`
	StatementNames List[string]    `json:"statement_names" db:"statement_names"`
	Tags           List[string]    `json:"tags"            db:"tags"`
	Members        List[string]    `json:"members"         db:"members"`
	EndDates       List[date.Date] `json:"end_dates"       db:"end_dates"`
	CreatedAt      int64           `json:"created_at"      db:"created_at"`
}

// Price is a stored price.
type Price struct {
	Amount         *int64    `json:"amount"          db:"amount"`
	BillingDay     *int      `json:"billing_day"     db:"billing_day"`
	ID             string    `json:"id"              db:"id"`
	SubscriptionID string    `json:"subscription_id" db:"subscription_id"`
	Kind           string    `json:"kind"            db:"kind"`
	Currency       string    `json:"currency"        db:"currency"`
	IntervalUnit   string    `json:"interval_unit"   db:"interval_unit"`
	IntervalCount  int       `json:"interval_count"  db:"interval_count"`
	FirstChargeOn  date.Date `json:"first_charge_on" db:"first_charge_on"`
	StartsPeriod   bool      `json:"starts_period"   db:"starts_period"`
}

// Decision is what the owner answered about a charge that waited.
//
//nolint:recvcheck // Only reading changes it.
type Decision struct {
	PairWith  string   `json:"pair_with,omitempty"`
	ApartFrom []string `json:"apart_from,omitempty"`
}

// Value encodes the decision.
func (decision Decision) Value() (driver.Value, error) {
	encoded, err := json.Marshal(decision)
	if err != nil {
		return nil, fmt.Errorf("encode decision: %w", err)
	}

	return string(encoded), nil
}

// Scan decodes the decision.
func (decision *Decision) Scan(value any) error { return scanJSON(value, decision) }

// Charge is a stored receipt or statement line.
type Charge struct {
	OriginalAmount   *int64     `json:"original_amount"      db:"original_amount"`
	OriginalCurrency *string    `json:"original_currency"    db:"original_currency"`
	BillingDate      *date.Date `json:"billing_date"         db:"billing_date"`
	Decision         *Decision  `json:"decision"             db:"decision"`
	VersionOf        *string    `json:"version_of,omitempty" db:"version_of"`
	RemovedAt        *int64     `json:"removed_at"           db:"removed_at"`
	ID               string     `json:"id"                   db:"id"`
	SubscriptionID   string     `json:"subscription_id"      db:"subscription_id"`
	Source           string     `json:"source"               db:"source"`
	Kind             string     `json:"kind"                 db:"kind"`
	Currency         string     `json:"currency"             db:"currency"`
	Note             string     `json:"note"                 db:"note"`
	Amount           int64      `json:"amount"               db:"amount"`
	RecordedAt       int64      `json:"recorded_at"          db:"recorded_at"`
	Date             date.Date  `json:"date"                 db:"date"`
	KeepPrice        bool       `json:"keep_price"           db:"keep_price"`
}

// PaymentMethod is a stored payment method.
type PaymentMethod struct {
	LastDigits *string     `json:"last_digits" db:"last_digits"`
	Expires    *date.Month `json:"expires"     db:"expires"`
	ID         string      `json:"id"          db:"id"`
	Name       string      `json:"name"        db:"name"`
}

var columns = map[string][]string{
	PaymentMethods: {"id", "name", "last_digits", "expires"},
	Subscriptions: {
		"id", "name", "statement_names", "tags", "members", "seats", "paid_with", "account",
		"end_dates", "notice_days", "notes", "created_at",
	},
	Prices: {
		"id", "subscription_id", "first_charge_on", "kind", "amount", "currency", "interval_unit",
		"interval_count", "billing_day", "starts_period",
	},
	Charges: {
		"id",
		"subscription_id",
		"source",
		"kind",
		"date",
		"amount",
		"currency",
		"original_amount",
		"original_currency",
		"billing_date",
		"decision",
		"keep_price",
		"recorded_at",
		"removed_at",
		"version_of",
		"note",
	},
}

func selectAll(table, order string) string {
	return "SELECT " + strings.Join(columns[table], ", ") + " FROM " + table + " ORDER BY " + order
}

// Subscriptions returns all subscriptions, the oldest first.
func (tx *Tx) Subscriptions(ctx context.Context) ([]Subscription, error) {
	return list[Subscription](ctx, tx, selectAll(Subscriptions, "created_at, id"))
}

// Prices returns all prices by first charge date.
func (tx *Tx) Prices(ctx context.Context) ([]Price, error) {
	return list[Price](ctx, tx, selectAll(Prices, "subscription_id, first_charge_on"))
}

// Charges returns all charges in the order they were recorded.
func (tx *Tx) Charges(ctx context.Context) ([]Charge, error) {
	return list[Charge](ctx, tx, selectAll(Charges, "subscription_id, recorded_at, id"))
}

// PaymentMethods returns all payment methods by name.
func (tx *Tx) PaymentMethods(ctx context.Context) ([]PaymentMethod, error) {
	return list[PaymentMethod](ctx, tx, selectAll(PaymentMethods, "name, id"))
}

// Save inserts or updates a row of a table.
func (tx *Tx) Save(ctx context.Context, table string, row any) error {
	names := columns[table]

	updates := make([]string, 0, len(names))
	for _, name := range names[1:] {
		updates = append(updates, name+" = excluded."+name)
	}

	query := "INSERT INTO " + table + " (" + strings.Join(names, ", ") +
		") VALUES (:" + strings.Join(names, ", :") +
		") ON CONFLICT(id) DO UPDATE SET " + strings.Join(updates, ", ")

	_, err := tx.inner.Inner().NamedExecContext(ctx, query, row)
	if err != nil {
		return fmt.Errorf("save %s: %w", table, err)
	}

	return nil
}

// Delete removes a row of a table.
func (tx *Tx) Delete(ctx context.Context, table, id string) error {
	return tx.exec(ctx, "DELETE FROM "+table+" WHERE id = ?", id)
}
