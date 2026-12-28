//nolint:exhaustruct_v5 // Omitted fields are the usual values.
package rules

import (
	"fmt"
	"math/big"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/money"
)

// The checks of docs/rules/check.py use these names and one rate for every day.
const (
	today = "2026-12-28"
	jan   = "2027-01-05"

	counted = "counted"
	waits   = "waiting"
	known   = "already recorded"
	before  = "removed before"
	repeat  = "repeat"
)

type fixedRates map[string]*big.Rat

func (rates fixedRates) On(currency string, _ date.Date) *big.Rat { return rates[currency] }
func (rates fixedRates) Latest(currency string) *big.Rat          { return rates[currency] }

func usualRates() fixedRates {
	return fixedRates{
		"USD": big.NewRat(50, 1), "EUR": big.NewRat(58, 1), "JPY": big.NewRat(1, 4),
	}
}

var ticks atomic.Int64

func tick() int64 { return ticks.Add(1) }

func newID() string { return strconv.FormatInt(ticks.Add(1), 10) }

func day(text string) date.Date {
	parsed, err := date.Parse(text)
	if err != nil {
		panic(text)
	}

	return parsed
}

func priced(first, kind string, amount int64, currency, unit string, count int) *Price {
	price := &Price{
		ID: newID(), First: day(first), Kind: kind, Amount: &amount, Currency: currency,
		Unit: unit, Count: count,
	}
	if amount < 0 {
		price.Amount = nil
	}

	return price
}

func monthly(first string, amount int64, currency string) *Price {
	return priced(first, Fixed, amount, currency, UnitMonth, 1)
}

func withPrices(prices ...*Price) *Subscription {
	return &Subscription{Rates: usualRates(), Prices: prices}
}

// variable is a monthly plan without an expected amount.
func variable(first, currency string) *Subscription {
	return withPrices(priced(first, Variable, -1, currency, UnitMonth, 1))
}

func usual() *Subscription { return withPrices(monthly("2026-01-03", 1000, "USD")) }

func trialPlan(start, first string) *Subscription {
	return withPrices(monthly(start, 0, "USD"), monthly(first, 2000, "USD"))
}

func gap() *Subscription {
	resumed := monthly("2027-07-05", 100, "TRY")
	resumed.Resumes = true
	sub := withPrices(monthly("2027-01-05", 100, "TRY"), resumed)
	sub.EndDates = []date.Date{day("2027-04-05")}

	return sub
}

type option func(*Record)

func kind(value string) option { return func(r *Record) { r.Kind = value } }

func printed(minor int64) option {
	return func(r *Record) { r.Original = &money.Amount{Minor: minor, Currency: "USD"} }
}

func billed(on string) option {
	return func(r *Record) {
		named := day(on)
		r.BillingDate = &named
	}
}

func receiptIn(on string, amount int64, currency string, options ...option) *Record {
	record := &Record{
		Source: Receipt, On: day(on), Amount: amount, Currency: currency, Kind: Regular,
	}
	for _, set := range options {
		set(record)
	}

	return record
}

func receipt(on string, amount int64, options ...option) *Record {
	return receiptIn(on, amount, "USD", options...)
}

func line(on string, amount int64, options ...option) *Record {
	record := receiptIn(on, amount, "TRY", options...)
	record.Source = Statement

	return record
}

func record(sub *Subscription, entry *Record) string { return recordCopies(sub, entry, 1) }

func recordCopies(sub *Subscription, entry *Record, copies int) string {
	stored := *entry
	stored.RecordedAt = tick()
	result := sub.Record(&stored, copies, newID)

	if len(result.Added) == 0 {
		if slices.ContainsFunc(result.Matches, func(r *Record) bool { return !r.Removed() }) {
			return known
		}

		return before
	}

	return stateOf(sub, result.Added[len(result.Added)-1])
}

func stateOf(sub *Subscription, one *Record) string {
	switch {
	case slices.ContainsFunc(sub.Counted(), func(c *Charge) bool { return c.Has(one) }):
		return counted
	case slices.ContainsFunc(sub.Waiting(), func(w *Waiting) bool { return w.Has(one) }):
		return waits
	default:
		return repeat
	}
}

func last(sub *Subscription) *Record { return sub.Charges[len(sub.Charges)-1] }

func removeOne(sub *Subscription, one *Record) {
	one.RemovedAt = tick()

	sub.Touch()
}

func inMonth(sub *Subscription, month, on string) int64 {
	var sum int64

	rows, _ := sub.Timeline(day(on))
	for _, row := range rows {
		if row.On.Month().String() == month {
			sum += *row.Cost
		}
	}

	return sum
}

func months(sub *Subscription, on string, list ...string) []int64 {
	sums := make([]int64, 0, len(list))
	for _, month := range list {
		sums = append(sums, inMonth(sub, month, on))
	}

	return sums
}

func charges(sub *Subscription, list []*Charge) string {
	lines := make([]string, 0, len(list))
	for _, charge := range list {
		lines = append(
			lines,
			fmt.Sprintf("%s %d %s", charge.On(), *sub.Cost(charge), charge.Kind()),
		)
	}

	slices.Sort(lines)

	return strings.Join(lines, ", ")
}

func state(sub *Subscription) string {
	waiting := make([]*Charge, 0, len(sub.Waiting()))
	for _, one := range sub.Waiting() {
		waiting = append(waiting, one.Charge)
	}

	return charges(sub, sub.Counted()) + " / " + charges(sub, waiting)
}

func check(t *testing.T, label string, got, want any) {
	t.Helper()

	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %v, want %v", label, got, want)
	}
}

func accept(t *testing.T, label string, err error) {
	t.Helper()

	if err != nil {
		t.Errorf("%s: %v", label, err)
	}
}

// inAnyOrder records the entries in every order and expects one outcome.
func inAnyOrder(
	t *testing.T, label string, create func() *Subscription, entries []*Record,
	look func(*Subscription) string, want string,
) {
	t.Helper()

	permutations(entries, func(order []*Record) {
		sub := create()
		for _, entry := range order {
			record(sub, entry)
		}

		check(t, label, look(sub), want)
	})
}

func permutations(entries []*Record, visit func([]*Record)) {
	var step func(int)

	order := slices.Clone(entries)
	step = func(index int) {
		if index == len(order) {
			visit(order)

			return
		}

		for other := index; other < len(order); other++ {
			order[index], order[other] = order[other], order[index]
			step(index + 1)
			order[index], order[other] = order[other], order[index]
		}
	}
	step(0)
}

func paidMonths(sub *Subscription) []int {
	billings := sub.BillingDates(day("2027-12-31"))
	list := make([]int, 0, len(billings))

	for _, billing := range billings {
		_, month, _ := billing.On.Civil()
		list = append(list, month)
	}

	return list
}

func fromTo(from, to int) []int {
	list := make([]int, 0, to-from+1)
	for value := from; value <= to; value++ {
		list = append(list, value)
	}

	return list
}

func endOf(t *testing.T, sub *Subscription, on string, ends ...string) string {
	t.Helper()

	var wanted *date.Date

	if len(ends) > 0 {
		end := day(ends[0])
		wanted = &end
	}

	end, err := sub.End(day(on), wanted)
	accept(t, "end", err)

	return end.String()
}

func amountOf(value int64) func(*Price) { return func(price *Price) { price.Amount = &value } }

func change(sub *Subscription, start string, move bool, terms func(*Price)) error {
	_, _, err := sub.ChangePrice(day(start), move, newID, terms)

	return err
}

func resume(t *testing.T, sub *Subscription, on string, terms func(*Price)) {
	t.Helper()

	_, err := sub.Resume(day(on), day(on), newID, terms)
	accept(t, "resume", err)
}

func same(*Price) {}

func toCheck(
	sub *Subscription,
	on string,
) string {
	return strings.Join(checks(sub, day(on)), ", ")
}

func upcomingDates(sub *Subscription, on string, within int) []string {
	lines := sub.Upcoming(day(on), within)

	dates := make([]string, 0, len(lines))
	for _, one := range lines {
		dates = append(dates, one.On.String())
	}

	return dates
}

func orNone(on *date.Date) string {
	if on == nil {
		return ""
	}

	return on.String()
}

func number(value *int64) int64 {
	if value == nil {
		return -1
	}

	return *value
}
