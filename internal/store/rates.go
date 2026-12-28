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

// RateAge is how many days a rate stands in for days without one.
const RateAge = 7

// RateRange is the range of days for which the rates of a currency are known.
type RateRange struct {
	Currency    string
	First, Last date.Date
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

// RateRanges returns the range up to the newest rate by currency, as far back
// as no day is left without a rate.
func (tx *Tx) RateRanges(ctx context.Context) (map[string]RateRange, error) {
	rates, err := tx.Rates(ctx)
	if err != nil {
		return nil, err
	}

	ranges := make(map[string]RateRange)

	for _, rate := range rates {
		known, ok := ranges[rate.Currency]
		if !ok || rate.Date.Sub(known.Last) > RateAge+1 {
			known = RateRange{Currency: rate.Currency, First: rate.Date, Last: rate.Date}
		}

		known.Last = rate.Date
		ranges[rate.Currency] = known
	}

	return ranges, nil
}

// SaveRates stores new rates. A stored rate never changes.
func (tx *Tx) SaveRates(ctx context.Context, rates []Rate) error {
	for _, rate := range rates {
		err := tx.exec(ctx, `
			INSERT INTO exchange_rates (currency, date, rate) VALUES (?, ?, ?)
			ON CONFLICT DO NOTHING`, rate.Currency, rate.Date, rate.Rate)
		if err != nil {
			return err
		}
	}

	return nil
}
