// Package rules is section 5 of docs/DESIGN.md: billing dates, which charges
// count, estimates, upcoming charges, and what changes do to a subscription.
// It has no storage and no input checks. Docs/rules/rules.py is the same
// program in Python, and compare_test.go checks that both always agree.
//
//nolint:funcorder // Helpers follow what uses them.
package rules

import (
	"math/big"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/money"
)

// Price kinds and interval units.
const (
	Fixed    = "fixed"
	Variable = "variable"

	UnitDay   = "day"
	UnitWeek  = "week"
	UnitMonth = "month"
	UnitYear  = "year"
)

const (
	daysPerWeek   = 7
	monthsPerYear = 12

	// A month counts as 365.25 / 12 days, so 48 months are 1,461 days.
	// Intervals are compared in 1/48 of a day.
	parts         = 48
	partsPerMonth = 1461
)

// Rates gives TRY per whole unit of a currency.
type Rates interface {
	// On returns the rate of a day, or nil when it isn't known.
	On(currency string, on date.Date) *big.Rat
	// Latest returns the newest known rate, or nil.
	Latest(currency string) *big.Rat
}

// Price says what is charged and how often, from its first charge date on.
type Price struct {
	Amount   *int64
	ID       string
	Kind     string
	Currency string
	Unit     string
	Count    int
	Day      int
	First    date.Date
	Resumes  bool
}

// Free reports a fixed price of 0, as in a trial. It is due only once.
func (price *Price) Free() bool {
	return price.Kind == Fixed && price.Amount != nil && *price.Amount == 0
}

// At returns the billing date some intervals after the first charge date, or
// before it for a negative count.
func (price *Price) At(index int) date.Date {
	if count := price.days(); count > 0 {
		return price.First.Add(index * count)
	}

	months := date.Month(index * price.months()) //nolint:gosec // At most 10 years at a time.

	return (price.First.Month() + months).On(price.billingDay())
}

// OnOrAfter returns the first billing date from a day on, also before the
// first charge date.
func (price *Price) OnOrAfter(start date.Date) date.Date { return price.At(price.indexFrom(start)) }

func (price *Price) billingDay() int {
	if price.Day > 0 {
		return price.Day
	}

	return price.First.Day()
}

func (price *Price) indexFrom(start date.Date) int {
	var index int

	if count := price.days(); count > 0 {
		index = start.Sub(price.First)/count - 1
	} else {
		index = int(start.Month()-price.First.Month())/price.months() - 1
	}

	for price.At(index) < start {
		index++
	}

	return index
}

func (price *Price) months() int {
	switch price.Unit {
	case UnitMonth:
		return price.Count
	case UnitYear:
		return price.Count * monthsPerYear
	default:
		return 0
	}
}

func (price *Price) days() int {
	switch price.Unit {
	case UnitDay:
		return price.Count
	case UnitWeek:
		return price.Count * daysPerWeek
	default:
		return 0
	}
}

// length returns the interval in 1/48 of a day.
func (price *Price) length() int {
	if months := price.months(); months > 0 {
		return months * partsPerMonth
	}

	return price.days() * parts
}

// intervalMonths returns the interval in months, as a fraction.
func (price *Price) intervalMonths() *big.Rat {
	return big.NewRat(int64(price.length()), partsPerMonth)
}

// LessOftenThanMonthly reports an interval of more than one month or 31 days.
func (price *Price) LessOftenThanMonthly() bool {
	const longestMonth = 31

	if months := price.months(); months > 0 {
		return months > 1
	}

	return price.days() > longestMonth
}

// SameTerms reports whether two prices charge the same amount equally often.
func (price *Price) SameTerms(other *Price) bool {
	return price.Kind == other.Kind && equal(price.Amount, other.Amount) &&
		price.Currency == other.Currency &&
		price.Unit == other.Unit &&
		price.Count == other.Count
}

func (price *Price) reach() int {
	// The nearest billing date can be 31 days or a quarter of the interval away.
	const (
		shortest = 31
		quarter  = 4
	)

	return max(shortest, price.length()/(parts*quarter))
}

func convert(amount *big.Rat, source, target string, sourceRate, targetRate *big.Rat) *big.Rat {
	if amount.Sign() == 0 {
		return new(big.Rat)
	}

	if sourceRate == nil || targetRate == nil {
		return nil
	}

	return money.Convert(amount, source, target, sourceRate, targetRate)
}

func integer(value int64) *big.Rat { return new(big.Rat).SetInt64(value) }

func equal[T comparable](left, right *T) bool {
	return left == right || left != nil && right != nil && *left == *right
}
