package store

import (
	"bytes"
	"compress/flate"
	"database/sql/driver"
	"fmt"
	"io"
)

// Body is the JSON of what a change did. It repeats the same field names in
// every record, so it is stored compressed; that makes most of the database.
//
//nolint:recvcheck // Only reading changes it.
type Body string

// bodyWords is what bodies have in common. What was stored with it can only be
// read with it, so it never changes.
const bodyWords = `[{"table":"payment_methods","id":"","before":{"last_digits":"","expires":"20",` +
	`"id":"","name":""}},{"table":"prices","id":"01","before":{"amount":null,"billing_day":null,` +
	`"id":"01","subscription_id":"01","kind":"variable","currency":"EUR","interval_unit":"year",` +
	`"interval_count":1,"first_charge_on":"2026-01-01","starts_period":true}},` +
	`{"table":"subscriptions","id":"01","before":{"seats":null,"paid_with":null,` +
	`"notice_days":null,"id":"01","name":"","account":"","notes":"","statement_names":[],` +
	`"tags":[],"members":["me"],"end_dates":[],"created_at":17},"after":{"seats":null,` +
	`"paid_with":"01","notice_days":null,"id":"01"}},{"table":"charges","id":"01",` +
	`"after":{"original_amount":null,"original_currency":null,"billing_date":null,` +
	`"decision":null,"removed_at":null,"id":"01","subscription_id":"01","source":"statement",` +
	`"kind":"regular","currency":"TRY","note":"","amount":1,"recorded_at":17,` +
	`"date":"2026-01-01","keep_price":false}},{"table":"charges","id":"01",` +
	`"after":{"original_amount":null,"original_currency":null,"billing_date":null,` +
	`"decision":null,"removed_at":null,"id":"01","subscription_id":"01","source":"receipt",` +
	`"kind":"regular","currency":"USD","note":"","amount":1,"recorded_at":17,` +
	`"date":"2026-01-01","keep_price":false}}]`

// Value compresses the body.
func (body Body) Value() (driver.Value, error) {
	var packed bytes.Buffer

	writer, err := flate.NewWriterDict(&packed, flate.BestCompression, []byte(bodyWords))
	if err != nil {
		return nil, fmt.Errorf("compress history entry: %w", err)
	}

	_, err = io.WriteString(writer, string(body))
	if err != nil {
		return nil, fmt.Errorf("compress history entry: %w", err)
	}

	err = writer.Close()
	if err != nil {
		return nil, fmt.Errorf("compress history entry: %w", err)
	}

	return packed.Bytes(), nil
}

// Scan reads a body, also one that was stored as text by an earlier version.
func (body *Body) Scan(value any) error {
	switch value := value.(type) {
	case string:
		*body = Body(value)

		return nil
	case []byte:
		reader := flate.NewReaderDict(bytes.NewReader(value), []byte(bodyWords))

		plain, err := io.ReadAll(reader)
		if err != nil {
			return fmt.Errorf("read history entry: %w", err)
		}

		*body = Body(plain)

		return nil
	default:
		return fmt.Errorf("%w: history entry is %T", errColumn, value)
	}
}
