package rules

import (
	"cmp"
	"math/big"
	"slices"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/money"
)

// Record sources and kinds.
const (
	Receipt   = "receipt"
	Statement = "statement"

	Regular = "regular"
	Extra   = "extra"
	Refund  = "refund"
	// Assumed is a fixed price that counts without a record.
	Assumed = "assumed"
)

// Answers the owner can give about a waiting charge.
const (
	AnswerPair    = "pair"
	AnswerAdd     = "add"
	AnswerReplace = "replace"
	AnswerDismiss = "dismiss"
)

const (
	joinDays       = 7
	refundJoinDays = 14
	// Plans that bill more often than every four weeks have no repeats.
	fourWeeks = 28 * parts
)

// Record is one receipt, or one line on a card statement, which is always in
// TRY.
type Record struct {
	ID       string
	Source   string
	Kind     string
	Currency string
	Note     string
	// Original is the foreign amount that a statement prints.
	Original *money.Amount
	// BillingDate is the one the owner named.
	BillingDate *date.Date
	// PairWith is the ID of the record that the owner said is the same charge.
	PairWith string
	// VersionOf is the ID of the corrected record that this is an earlier
	// version of.
	VersionOf string
	// ApartFrom lists the IDs of those that the owner said are other charges.
	ApartFrom []string
	Amount    int64
	// RecordedAt and RemovedAt are increasing times. RemovedAt is 0 while the
	// record isn't removed.
	RecordedAt int64
	RemovedAt  int64
	On         date.Date
	// Accepted is true once the owner has decided about it.
	Accepted  bool
	KeepPrice bool
}

// Removed reports whether the record counts nowhere any more.
func (record *Record) Removed() bool { return record.RemovedAt != 0 }

func (record *Record) refund() bool { return record.Kind == Refund }

// Charge is a receipt, a statement line, or a pair of them.
type Charge struct {
	Receipt *Record
	Line    *Record
	// Repeats are further mails about the same receipt.
	Repeats []*Record
}

// Records returns the receipt and the line, as far as there are any.
func (charge *Charge) Records() []*Record {
	records := make([]*Record, 0, 2) //nolint:mnd // A charge has at most two.
	if charge.Receipt != nil {
		records = append(records, charge.Receipt)
	}

	if charge.Line != nil {
		records = append(records, charge.Line)
	}

	return records
}

// Has reports whether a record is the receipt or the line of the charge.
func (charge *Charge) Has(record *Record) bool {
	return record != nil && (charge.Receipt == record || charge.Line == record)
}

// Kind returns extra or refund when either half is one.
func (charge *Charge) Kind() string {
	for _, record := range charge.Records() {
		if record.Kind != Regular {
			return record.Kind
		}
	}

	return Regular
}

// On returns the date that counts, which is that of the statement line.
func (charge *Charge) On() date.Date {
	if charge.Line != nil {
		return charge.Line.On
	}

	return charge.Receipt.On
}

// KeepsPrice reports whether the owner has seen that it differs from the price.
func (charge *Charge) KeepsPrice() bool {
	return slices.ContainsFunc(charge.Records(), func(r *Record) bool { return r.KeepPrice })
}

// Decided reports whether the owner has decided about either half.
func (charge *Charge) Decided() bool {
	return slices.ContainsFunc(charge.Records(), func(r *Record) bool { return r.Accepted })
}

// nothing reports that nothing was charged, as in a free month.
func (charge *Charge) nothing() bool {
	return !slices.ContainsFunc(charge.Records(), func(r *Record) bool { return r.Amount != 0 })
}

func (charge *Charge) dates() []date.Date {
	if charge.Receipt == nil {
		return nil
	}

	return datesOf(append([]*Record{charge.Receipt}, charge.Repeats...))
}

// known returns the amounts as written, the receipt first.
func (charge *Charge) known() []money.Amount {
	var amounts []money.Amount
	if charge.Receipt != nil {
		amounts = append(
			amounts,
			money.Amount{Minor: charge.Receipt.Amount, Currency: charge.Receipt.Currency},
		)
	}

	if charge.Line != nil {
		if charge.Line.Original != nil {
			amounts = append(amounts, *charge.Line.Original)
		}

		amounts = append(amounts, money.Amount{Minor: charge.Line.Amount, Currency: money.Home})
	}

	return amounts
}

func (charge *Charge) knownIn(currency string) *money.Amount {
	for _, amount := range charge.known() {
		if amount.Currency == currency {
			return &amount
		}
	}

	return nil
}

func single(record *Record) *Charge {
	if record.Source == Receipt {
		return &Charge{Receipt: record, Line: nil, Repeats: nil}
	}

	return &Charge{Receipt: nil, Line: record, Repeats: nil}
}

// Cost returns what a charge costs in TRY, negative for a refund, or nil when
// its rate isn't known.
func (sub *Subscription) Cost(charge *Charge) *int64 {
	var value int64

	if charge.Line != nil {
		value = charge.Line.Amount
	} else {
		receipt := charge.Receipt

		exact := sub.toHome(integer(receipt.Amount), receipt.Currency, receipt.On)
		if exact == nil {
			return nil
		}

		value = money.Round(exact)
	}

	if charge.Kind() == Refund {
		value = -value
	}

	return &value
}

// amountIn returns a charge in a currency: as written, or else converted from
// what it costs at the rate of its date. It is nil when a rate isn't known.
func (sub *Subscription) amountIn(charge *Charge, currency string) *big.Rat {
	if known := charge.knownIn(currency); known != nil {
		return integer(known.Minor)
	}

	cost := sub.Cost(charge)
	if cost == nil {
		return nil
	}

	return convert(new(big.Rat).Abs(integer(*cost)), money.Home, currency,
		sub.rate(money.Home, charge.On()), sub.rate(currency, charge.On()))
}

func (sub *Subscription) toHome(amount *big.Rat, currency string, on date.Date) *big.Rat {
	return convert(amount, currency, money.Home, sub.rate(currency, on), sub.rate(money.Home, on))
}

func (sub *Subscription) toHomeNow(amount *big.Rat, currency string) *big.Rat {
	return convert(amount, currency, money.Home, sub.latest(currency), sub.latest(money.Home))
}

func (sub *Subscription) rate(currency string, on date.Date) *big.Rat {
	if currency == money.Home {
		return integer(1)
	}

	return sub.Rates.On(currency, on)
}

func (sub *Subscription) latest(currency string) *big.Rat {
	if currency == money.Home {
		return integer(1)
	}

	return sub.Rates.Latest(currency)
}

// compareRecords puts the earlier date first, then regular before extra, then
// the lower amount.
func compareRecords(left, right *Record) int {
	return cmp.Or(
		cmp.Compare(left.On, right.On),
		compareBools(left.Kind != Regular, right.Kind != Regular),
		cmp.Compare(left.Amount, right.Amount),
		cmp.Compare(left.Currency, right.Currency),
		compareOriginals(left.Original, right.Original),
		cmp.Compare(left.Source, right.Source),
	)
}

func compareOriginals(left, right *money.Amount) int {
	var none money.Amount
	if left == nil {
		left = &none
	}

	if right == nil {
		right = &none
	}

	return cmp.Or(
		cmp.Compare(left.Minor, right.Minor),
		cmp.Compare(left.Currency, right.Currency),
	)
}

func compareBools(left, right bool) int {
	switch {
	case left == right:
		return 0
	case right:
		return -1
	default:
		return 1
	}
}

func datesOf(records []*Record) []date.Date {
	dates := make([]date.Date, 0, len(records))
	for _, record := range records {
		dates = append(dates, record.On)
	}

	return dates
}

func distance(left, right date.Date) int { return max(left.Sub(right), right.Sub(left)) }

func nearest(dates []date.Date, to date.Date) int {
	best := distance(dates[0], to)
	for _, on := range dates[1:] {
		best = min(best, distance(on, to))
	}

	return best
}

// sameEntry reports the same source, date, amount and currency.
func sameEntry(left, right *Record) bool {
	return left.Source == right.Source && left.On == right.On && left.Amount == right.Amount &&
		left.Currency == right.Currency
}

// conflict reports that both name the foreign amount that the statement
// prints, and that it differs.
func conflict(left, right *Record) bool {
	return left.Original != nil && right.Original != nil && *left.Original != *right.Original
}

func apart(left, right *Record) bool {
	return slices.Contains(left.ApartFrom, right.ID) || slices.Contains(right.ApartFrom, left.ID)
}
