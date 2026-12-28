package store

import (
	"context"

	"github.com/zekihan/subscription-tracker/internal/date"
)

// Rate is TRY per whole unit of a currency on a day, as the source wrote it.
type Rate struct {
	Currency string    `db:"currency"`
	Rate     string    `db:"rate"`
	Date     date.Date `db:"date"`
}

// RateRange is the range of days that was fetched for a currency.
type RateRange struct {
	Currency string    `db:"currency"`
	First    date.Date `db:"first_on"`
	Last     date.Date `db:"last_on"`
}

// Rates returns every stored rate by currency and date.
func (tx *Tx) Rates(ctx context.Context) ([]Rate, error) {
	return list[Rate](ctx, tx,
		"SELECT currency, date, rate FROM exchange_rates ORDER BY currency, date")
}

// NewestRate returns the date of the newest stored rate, or nil.
func (tx *Tx) NewestRate(ctx context.Context) (*date.Date, error) {
	return find[date.Date](ctx, tx,
		"SELECT date FROM exchange_rates ORDER BY date DESC LIMIT 1")
}

// RateRanges returns the fetched ranges by currency.
func (tx *Tx) RateRanges(ctx context.Context) (map[string]RateRange, error) {
	rows, err := list[RateRange](ctx, tx,
		"SELECT currency, first_on, last_on FROM exchange_rate_ranges")
	if err != nil {
		return nil, err
	}

	ranges := make(map[string]RateRange, len(rows))
	for _, row := range rows {
		ranges[row.Currency] = row
	}

	return ranges, nil
}

// SaveRates stores new rates and the range they were fetched for, which
// touches the stored range or is the first one. A stored rate never changes.
func (tx *Tx) SaveRates(ctx context.Context, rates []Rate, fetched RateRange) error {
	for _, rate := range rates {
		err := tx.exec(ctx, `
			INSERT INTO exchange_rates (currency, date, rate) VALUES (?, ?, ?)
			ON CONFLICT DO NOTHING`, rate.Currency, rate.Date, rate.Rate)
		if err != nil {
			return err
		}
	}

	return tx.exec(ctx, `
		INSERT INTO exchange_rate_ranges (currency, first_on, last_on) VALUES (?, ?, ?)
		ON CONFLICT(currency) DO UPDATE SET
			first_on = min(first_on, excluded.first_on), last_on = max(last_on, excluded.last_on)`,
		fetched.Currency, fetched.First, fetched.Last)
}
