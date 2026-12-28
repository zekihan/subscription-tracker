package rules

import (
	"cmp"
	"math/big"
	"slices"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/money"
)

// Kinds of upcoming lines.
const (
	UpcomingCharge   = "charge"
	UpcomingTrialEnd = "trial_ends"
	UpcomingNewPrice = "new_price"
	UpcomingResumes  = "resumes"
	UpcomingEnd      = "ends"
)

// Days that decide when a line is on the To check list.
const (
	UpcomingDays = 30

	missingFrom = 10
	missingTo   = 365
	expiryDays  = 60
)

// Upcoming is a coming charge or end date.
type Upcoming struct {
	// Price is nil for an end date.
	Price *Price
	// Amount is what is expected, in the price's currency, or nil.
	Amount *int64
	Kind   string
	On     date.Date
}

// Upcoming returns everything due within some days, the next charge of a plan
// that bills less often than monthly, new prices and end dates.
func (sub *Subscription) Upcoming(today date.Date, within int) []Upcoming {
	var rows []Upcoming

	expected := make(map[*Price]*int64)
	first := true
	ordered := sub.Ordered()

	for _, billing := range sub.Open(today) {
		price := billing.Price
		if price.Free() {
			continue
		}

		kind := UpcomingCharge
		if billing.On == price.First && price != ordered[0] {
			kind = startKind(ordered, price)
		}

		if billing.On <= today.Add(within) || first && price.LessOftenThanMonthly() ||
			kind != UpcomingCharge {
			if _, known := expected[price]; !known {
				expected[price] = sub.Expected(price)
			}

			rows = append(
				rows, Upcoming{Price: price, Amount: expected[price], Kind: kind, On: billing.On},
			)
		}

		first = false
	}

	for _, end := range sub.EndDates {
		if end > today {
			rows = append(rows, Upcoming{Price: nil, Amount: nil, Kind: UpcomingEnd, On: end})
		}
	}

	slices.SortStableFunc(rows, func(left, right Upcoming) int {
		return cmp.Compare(left.On, right.On)
	})

	return rows
}

func startKind(ordered []*Price, price *Price) string {
	before := ordered[max(slices.Index(ordered, price)-1, 0)]

	switch {
	case price.Resumes:
		return UpcomingResumes
	case before.Free():
		return UpcomingTrialEnd
	default:
		return UpcomingNewPrice
	}
}

// Scheduled returns every charge that is still to come up to a day.
func (sub *Subscription) Scheduled(today, until date.Date) []Upcoming {
	var rows []Upcoming

	expected := make(map[*Price]*int64)

	for _, billing := range sub.Open(today) {
		if billing.On > until {
			break
		}

		if billing.Price.Free() {
			continue
		}

		if _, known := expected[billing.Price]; !known {
			expected[billing.Price] = sub.Expected(billing.Price)
		}

		rows = append(rows, Upcoming{
			Price: billing.Price, Amount: expected[billing.Price], Kind: UpcomingCharge,
			On: billing.On,
		})
	}

	return rows
}

// MissingBills returns the billing dates to ask about: from 10 days to a year
// after a bill that wasn't recorded.
func (sub *Subscription) MissingBills(today date.Date) []Billing {
	_, missing := sub.Timeline(today)

	return slices.DeleteFunc(missing, func(billing Billing) bool {
		days := today.Sub(billing.On)

		return days < missingFrom || days > missingTo
	})
}

// Difference is a charge that differs from the fixed price.
type Difference struct {
	Charge *Charge
	Price  *Price
	For    date.Date
}

// Differs returns the latest regular charge at the current fixed price when it
// differs from the price, or nil. A charge of 0 is passed over: it says that
// nothing was charged.
func (sub *Subscription) Differs(today date.Date) *Difference {
	price := sub.CurrentPrice(today)
	if sub.Ended(today) || price.Kind != Fixed {
		return nil
	}

	var latest *Difference

	until := sub.until(price)

	for _, charge := range sub.Counted() {
		on := sub.BillingDate(charge)
		if on == nil || *on < price.First || *on >= until || charge.nothing() {
			continue
		}

		if latest == nil || *on >= latest.For {
			latest = &Difference{Charge: charge, Price: price, For: *on}
		}
	}

	if latest == nil || latest.Charge.KeepsPrice() || !sub.isOff(latest.Charge, price) {
		return nil
	}

	return latest
}

// isOff compares a charge with a price. Any difference counts in the price's
// own currency, and more than 10% when only another currency is known.
func (sub *Subscription) isOff(charge *Charge, price *Price) bool {
	if known := charge.knownIn(price.Currency); known != nil {
		return known.Minor != *price.Amount
	}

	got := sub.amountIn(charge, price.Currency)
	if got == nil {
		return false
	}

	want := integer(*price.Amount)
	gap := new(big.Rat).Sub(got, want)

	return gap.Abs(gap).Cmp(want.Mul(want, tolerance)) > 0
}

// CardExpires reports whether a card that works until the end of a month is
// about to expire.
func CardExpires(expires date.Month, today date.Date) bool {
	return expires.Last().Sub(today) <= expiryDays
}

// AmountOf returns what a charge says in the currency it was billed in: that
// of the receipt, or else the amount that a statement prints or its TRY amount.
func (charge *Charge) AmountOf() money.Amount { return charge.known()[0] }
