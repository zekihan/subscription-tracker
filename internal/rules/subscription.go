//nolint:funcorder // Helpers follow what uses them.
package rules

import (
	"cmp"
	"math"
	"math/big"
	"slices"
	"sort"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/money"
)

// Statuses.
const (
	StatusTrial  = "trial"
	StatusActive = "active"
	StatusEnding = "ending"
	StatusPaused = "paused"
	StatusEnded  = "ended"
)

const (
	// Beside the longest interval of the plan, this finds the billing date after
	// the next one too, for a plan of 10 years and a notice of one.
	horizonDays = 4000
	// A quarter of 10 years stays below this.
	gridDays = 1000
)

// Subscription is what the rules need to know about one.
type Subscription struct {
	Rates    Rates
	sorted   *sorting
	grid     *grid
	Prices   []*Price
	Charges  []*Record
	EndDates []date.Date
	Notice   int
}

// Touch forgets what was worked out. It is called after every change.
func (sub *Subscription) Touch() { sub.sorted, sub.grid = nil, nil }

// Counted returns the charges that count, by date.
func (sub *Subscription) Counted() []*Charge { return sub.sort().counted }

// Waiting returns the charges that wait for the owner.
func (sub *Subscription) Waiting() []*Waiting { return sub.sort().waiting }

// RepeatOf returns the receipt that a record repeats, or nil.
func (sub *Subscription) RepeatOf(record *Record) *Record { return sub.sort().repeats[record] }

// Find returns a record by its ID, or nil.
func (sub *Subscription) Find(id string) *Record {
	for _, record := range sub.Charges {
		if record.ID == id {
			return record
		}
	}

	return nil
}

// Ordered returns the prices by first charge date.
func (sub *Subscription) Ordered() []*Price {
	return slices.SortedStableFunc(slices.Values(sub.Prices), func(left, right *Price) int {
		return cmp.Compare(left.First, right.First)
	})
}

// opened returns the first charge date of the period that a day belongs to.
func (sub *Subscription) opened(on date.Date) *date.Date {
	var (
		latest *date.Date
		first  = sub.Ordered()[0]
	)

	for _, price := range sub.Prices {
		if price.First <= on && (price.Resumes || price == first) &&
			(latest == nil || price.First > *latest) {
			latest = &price.First
		}
	}

	return latest
}

// Applies reports false for a price whose period ends on or before its start.
func (sub *Subscription) Applies(price *Price) bool {
	opened := sub.opened(price.First)

	return !slices.ContainsFunc(sub.EndDates, func(end date.Date) bool {
		return *opened <= end && end <= price.First
	})
}

// Stop returns when a price stops, or nil: at the next price that applies, or
// at the first end date on or after its start. The flag is true for the latter.
func (sub *Subscription) Stop(price *Price) (*date.Date, bool) {
	stop := sub.until(price)
	ends := false

	for _, end := range sub.EndDates {
		if end >= price.First && end <= stop {
			stop, ends = end, true
		}
	}

	if stop == date.Max {
		return nil, false
	}

	return &stop, ends
}

// until returns the first charge date of the next price that applies.
func (sub *Subscription) until(price *Price) date.Date {
	next := date.Max

	for _, other := range sub.Prices {
		if other.First > price.First && other.First < next && sub.Applies(other) {
			next = other.First
		}
	}

	return next
}

// Billing is a billing date and the price it is charged at.
type Billing struct {
	Price *Price
	On    date.Date
}

// BillingDates returns the dates up to a day on which the plan bills.
func (sub *Subscription) BillingDates(until date.Date) []Billing {
	var dates []Billing

	for _, price := range sub.Ordered() {
		if !sub.Applies(price) {
			continue
		}

		stop, _ := sub.Stop(price)

		for index := 0; ; index++ {
			on := price.At(index)
			if on > until || stop != nil && on >= *stop {
				break
			}

			dates = append(dates, Billing{Price: price, On: on})

			if price.Free() { // Nothing is due until the next price.
				break
			}
		}
	}

	return dates
}

// moved reports the last old billing date, at most half an interval before the
// day to which only the billing day moved. It was taken on the new day, so it
// isn't a billing date any more. One further away was taken itself.
func (sub *Subscription) moved(billing Billing) bool {
	next := sub.until(billing.Price)

	for _, price := range sub.Prices {
		if price.First == next {
			return !price.Resumes && price.SameTerms(billing.Price) && billing.On < price.First &&
				2*parts*price.First.Sub(billing.On) <= billing.Price.length()
		}
	}

	return false
}

// OldDate is the last billing date before a price that starts on another day
// than the one before it would have billed on.
type OldDate struct {
	Billing

	// Moved is true when it isn't a billing date any more.
	Moved bool
	// Recorded is true when a charge is recorded for it, and NewRecorded when
	// one is recorded for the first date of the new price. Paid is false when
	// all that is recorded for the old date is 0.
	Recorded, NewRecorded, Paid bool
}

// OldDateBefore returns the last billing date of the price before another one,
// when it is less than an interval away, or nil when the billing day stays.
func (sub *Subscription) OldDateBefore(price *Price) *OldDate {
	if price.Resumes || !sub.Applies(price) {
		return nil
	}

	dates := sub.BillingDates(price.First)
	index := slices.IndexFunc(dates, func(billing Billing) bool { return billing.Price == price })

	if index < 1 {
		return nil
	}

	last := dates[index-1]

	next := last.Price.OnOrAfter(price.First)
	if last.Price.Free() || next == price.First ||
		last.Price.OnOrAfter(last.On.Add(1)) != next {
		return nil
	}

	settled := sub.settled()

	return &OldDate{
		Billing: last, Moved: sub.moved(last),
		Recorded: settled[last.On], NewRecorded: settled[price.First],
		Paid: slices.ContainsFunc(sub.Counted(), func(charge *Charge) bool {
			on := sub.BillingDate(charge)

			return on != nil && *on == last.On && !charge.nothing()
		}),
	}
}

// Due returns the billing dates up to a day on which something is expected
// even if nothing is recorded.
func (sub *Subscription) Due(until date.Date) []Billing {
	return slices.DeleteFunc(sub.BillingDates(until), sub.moved)
}

type gridRow struct {
	price *Price
	on    date.Date
	// Means is the billing date that this one stands for: itself, or the new
	// one when it has moved.
	means date.Date
	// Over is true when nothing was due any more: the plan had ended at a
	// fixed price.
	over bool
}

type grid struct {
	rows      []gridRow
	low, high date.Date
}

// gridAround returns billing dates around a day. They run on before the first
// charge date and after an end, as if the plan had not ended.
func (sub *Subscription) gridAround(around date.Date) []gridRow {
	low, high := around-gridDays, around+gridDays
	if sub.grid == nil || low < sub.grid.low || high > sub.grid.high {
		for _, record := range sub.Charges {
			low, high = min(low, record.On-gridDays), max(high, record.On+gridDays)
			if record.BillingDate != nil {
				low = min(low, *record.BillingDate-gridDays)
				high = max(high, *record.BillingDate+gridDays)
			}
		}

		sub.grid = &grid{rows: sub.gridRows(low, high), low: low, high: high}
	}

	rows := sub.grid.rows
	start := sort.Search(len(rows), func(i int) bool { return rows[i].on >= around-gridDays })
	end := sort.Search(len(rows), func(i int) bool { return rows[i].on > around+gridDays })

	return rows[start:end]
}

func (sub *Subscription) gridRows(low, high date.Date) []gridRow {
	prices := sub.applying()
	rows := make([]gridRow, 0, len(sub.Charges))
	due := make(map[date.Date]bool)
	add := func(row gridRow) {
		rows = append(rows, row)
		due[row.on] = true
	}

	moved := make(map[date.Date]date.Date)

	for _, billing := range sub.BillingDates(high) {
		if sub.moved(billing) {
			moved[billing.On] = sub.until(billing.Price)
		}

		add(gridRow{price: billing.Price, on: billing.On, means: billing.On, over: false})
	}

	for index := -1; prices[0].At(index) >= low; index-- {
		on := prices[0].At(index)
		add(gridRow{price: prices[0], on: on, means: on, over: false})
	}

	endless := *sub
	endless.EndDates = nil

	for _, billing := range endless.BillingDates(high) {
		if due[billing.On] {
			continue
		}

		last := billing.Price

		for _, price := range prices {
			if price.First <= billing.On {
				last = price
			}
		}

		rows = append(rows, gridRow{
			price: billing.Price, on: billing.On, means: billing.On, over: last.Kind == Fixed,
		})
	}

	for index := range rows {
		// It can have moved more than once.
		for on, ok := moved[rows[index].on]; ok; on, ok = moved[on] {
			rows[index].means = on
		}
	}

	slices.SortStableFunc(rows, func(left, right gridRow) int {
		return cmp.Compare(left.on, right.on)
	})

	return rows
}

// applying returns the prices that apply, by date, or the first one if none
// does.
func (sub *Subscription) applying() []*Price {
	ordered := sub.Ordered()

	prices := make([]*Price, 0, len(ordered))
	for _, price := range ordered {
		if sub.Applies(price) {
			prices = append(prices, price)
		}
	}

	if len(prices) == 0 {
		return ordered[:1]
	}

	return prices
}

// NearestBillingDate returns the billing date nearest to a day, the earlier one
// halfway, or why there is none. Paid is false for an amount of 0.
func (sub *Subscription) nearestBillingDate(on date.Date, paid bool) place {
	var (
		best  *gridRow
		shift = math.MaxInt
	)

	for _, row := range sub.gridAround(on) {
		if gap := distance(row.on, on); gap < shift && gap <= row.price.reach() {
			best, shift = &row, gap
		}
	}

	switch {
	case best == nil:
		return place{on: nil, being: NoBillingDate}
	case best.over:
		return place{on: nil, being: AfterEnd}
	case paid && best.price.Free():
		return place{on: nil, being: FreePeriod}
	case !paid:
		// Nothing was taken on the old date, which says nothing about a new one.
		return place{on: &best.on, being: ""}
	default:
		return place{on: &best.means, being: ""}
	}
}

func (sub *Subscription) place(charge *Charge) place {
	if charge.Kind() != Regular {
		return place{on: nil, being: ""}
	}

	paper := charge.Receipt
	if paper == nil {
		paper = charge.Line
	}

	on := paper.On

	for _, record := range charge.Records() {
		if record.BillingDate != nil {
			on = *record.BillingDate

			break
		}
	}

	return sub.nearestBillingDate(on, paper.Amount > 0)
}

// BillingDate returns the billing date that a charge is for, or nil.
func (sub *Subscription) BillingDate(charge *Charge) *date.Date {
	if where, ok := sub.sort().where[charge]; ok {
		return where.on
	}

	return sub.place(charge).on
}

func (sub *Subscription) settled() map[date.Date]bool {
	settled := make(map[date.Date]bool)

	for _, charge := range sub.Counted() {
		if on := sub.BillingDate(charge); on != nil {
			settled[*on] = true
		}
	}

	return settled
}

// Row is something that counts in the month of its date.
type Row struct {
	// Charge is nil for an assumed charge.
	Charge *Charge
	// Price is the one an assumed charge is made at.
	Price *Price
	// Cost is in TRY and negative for a refund. It is nil when the rate isn't
	// known.
	Cost *int64
	Kind string
	On   date.Date
}

// Timeline returns what counts up to a day, and the billing dates of variable
// prices without an amount.
func (sub *Subscription) Timeline(today date.Date) ([]Row, []Billing) {
	var (
		rows    []Row
		missing []Billing
		settled = sub.settled()
	)

	for _, charge := range sub.Counted() {
		rows = append(rows, Row{
			Charge: charge,
			Price:  nil,
			Cost:   sub.Cost(charge),
			Kind:   charge.Kind(),
			On:     charge.On(),
		})
	}

	for _, billing := range sub.Due(today) {
		if settled[billing.On] {
			continue
		}

		if billing.Price.Kind != Fixed {
			missing = append(missing, billing)

			continue
		}

		rows = append(rows, Row{
			Charge: nil, Price: billing.Price, Kind: Assumed, On: billing.On,
			Cost: rounded(
				sub.toHome(integer(*billing.Price.Amount), billing.Price.Currency, billing.On),
			),
		})
	}

	slices.SortStableFunc(rows, func(left, right Row) int { return cmp.Compare(left.On, right.On) })

	return rows, missing
}

// CurrentPrice returns the price in effect on a day, or the first one if none
// has started. During a free trial it is the price that follows.
func (sub *Subscription) CurrentPrice(today date.Date) *Price {
	prices := sub.applying()
	current := 0

	for index, price := range prices {
		if price.First <= today {
			current = index
		}
	}

	if prices[current].Free() && current+1 < len(prices) {
		return prices[current+1]
	}

	return prices[current]
}

// Expected returns what the next charge at a price is expected to be, in its
// own currency, or nil.
func (sub *Subscription) Expected(price *Price) *int64 {
	if price.Kind == Fixed {
		return price.Amount
	}

	since, until := date.Min, sub.until(price)
	if price != sub.Ordered()[0] {
		since = price.First
	}

	bills := make(map[date.Date]*big.Rat)

	for _, charge := range sub.Counted() {
		on := sub.BillingDate(charge)
		// A 0 on a date that moved is no bill.
		if on == nil || *on < since || *on >= until || sub.moved(Billing{On: *on, Price: price}) {
			continue
		}

		amount := sub.amountIn(charge, price.Currency)
		if amount == nil {
			continue
		}

		if bills[*on] == nil {
			bills[*on] = new(big.Rat)
		}

		bills[*on].Add(bills[*on], amount)
	}

	if len(bills) == 0 {
		return price.Amount
	}

	return average(bills, price)
}

// average takes the last three bills, or the last one of a price that bills
// yearly or less often.
func average(bills map[date.Date]*big.Rat, price *Price) *int64 {
	const recent = 3

	dates := make([]date.Date, 0, len(bills))
	for on := range bills {
		dates = append(dates, on)
	}

	slices.Sort(dates)

	count := min(recent, len(dates))
	if price.length() >= monthsPerYear*partsPerMonth {
		count = 1
	}

	sum := new(big.Rat)
	for _, on := range dates[len(dates)-count:] {
		sum.Add(sum, bills[on])
	}

	return rounded(sum.Quo(sum, integer(int64(count))))
}

// running returns the price in effect on a day, or nil before the first one
// and in a pause.
func (sub *Subscription) running(today date.Date) *Price {
	var running *Price

	for _, price := range sub.Ordered() {
		if price.First <= today && sub.Applies(price) {
			running = price
		}
	}

	if running == nil {
		return nil
	}

	if stop, _ := sub.Stop(running); stop != nil && *stop <= today {
		return nil
	}

	return running
}

func (sub *Subscription) planned(today date.Date) []*Price {
	return slices.DeleteFunc(sub.Ordered(), func(price *Price) bool {
		return price.First <= today || !sub.Applies(price)
	})
}

// Status works the status out from the dates.
func (sub *Subscription) Status(today date.Date) string {
	now, later := sub.running(today), sub.planned(today)

	switch {
	case now == nil && len(later) == 0:
		return StatusEnded
	case now == nil && sub.Ordered()[0].First > today:
		return StatusActive
	case now == nil:
		return StatusPaused
	case now.Free() && len(later) > 0:
		return StatusTrial
	}

	goesOn := slices.ContainsFunc(later, func(price *Price) bool { return price.Resumes })
	if sub.EndDate(today) != nil && !goesOn {
		return StatusEnding
	}

	return StatusActive
}

// Ended reports whether the plan has ended for good.
func (sub *Subscription) Ended(today date.Date) bool { return sub.Status(today) == StatusEnded }

// EndDate returns the end date of the period that is running or comes next.
func (sub *Subscription) EndDate(today date.Date) *date.Date {
	running := sub.running(today)

	for _, price := range sub.Ordered() {
		if price != running && price.First <= today {
			continue
		}

		if stop, ends := sub.Stop(price); ends {
			return stop
		}
	}

	return nil
}

// MonthlyEstimate returns what the plan costs per month in TRY, or nil when
// its amount or its rate isn't known.
func (sub *Subscription) MonthlyEstimate(today date.Date) *int64 {
	if status := sub.Status(today); status == StatusEnded || status == StatusPaused {
		return new(int64)
	}

	price := sub.CurrentPrice(today)

	amount := sub.Expected(price)
	if amount == nil {
		return nil
	}

	home := sub.toHomeNow(integer(*amount), price.Currency)
	if home == nil {
		return nil
	}

	return rounded(home.Quo(home, price.intervalMonths()))
}

// AtLatestRate converts an amount to TRY at the latest rate, or returns nil.
func (sub *Subscription) AtLatestRate(amount int64, currency string) *int64 {
	return rounded(sub.toHomeNow(integer(amount), currency))
}

// AtRateOf converts an amount to TRY at the rate of a day, or returns nil.
func (sub *Subscription) AtRateOf(on date.Date, amount int64, currency string) *int64 {
	return rounded(sub.toHome(integer(amount), currency, on))
}

// Open returns the billing dates from tomorrow on that nothing has been paid
// for yet.
func (sub *Subscription) Open(today date.Date) []Billing {
	settled := sub.settled()
	longest := 0

	for _, price := range sub.Prices {
		longest = max(longest, price.length()/parts)
	}

	return slices.DeleteFunc(sub.Due(today.Add(horizonDays+longest)), func(billing Billing) bool {
		return billing.On <= today || settled[billing.On]
	})
}

// ResumesOn reports that the plan starts again on a day.
func (sub *Subscription) ResumesOn(on date.Date) bool {
	return slices.ContainsFunc(sub.Prices, func(price *Price) bool {
		return price.Resumes && price.First == on && sub.Applies(price)
	})
}

func (sub *Subscription) firstAvoidable(today, after date.Date) *date.Date {
	for _, billing := range sub.Open(today) {
		if billing.On.Add(-sub.Notice) >= today && billing.On >= after {
			return &billing.On
		}
	}

	return nil
}

// CancelBy returns the last day to cancel and the charge that this avoids, or
// nil without a notice or with an end date.
func (sub *Subscription) CancelBy(today date.Date) (*date.Date, *date.Date) {
	if sub.Notice == 0 || sub.EndDate(today) != nil {
		return nil, nil
	}

	avoided := sub.firstAvoidable(today, today)
	if avoided == nil {
		return nil, nil
	}

	last := avoided.Add(-sub.Notice)

	return &last, avoided
}

func rounded(value *big.Rat) *int64 {
	if value == nil {
		return nil
	}

	result := money.Round(value)

	return &result
}
