package rules

import (
	"cmp"
	"math/big"
	"slices"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/money"
)

// Reasons why a charge waits for the owner.
const (
	NoBillingDate    = "no_billing_date"
	FreePeriod       = "free_period"
	AfterEnd         = "after_end"
	BillingDateTaken = "billing_date_taken"
	AmountsDiffer    = "amounts_differ"
	RateUnknown      = "rate_unknown"
	SameRefund       = "same_refund"
	RemovedEarlier   = "removed_earlier"
	ReadTwice        = "read_twice"
)

// Waiting is a charge that waits for the owner, with those in its way.
type Waiting struct {
	*Charge

	Reason string
	Hits   []*Charge
}

// sorting is what the records come to: charges that count, charges that wait,
// and repeats, each with the receipt it repeats.
type sorting struct {
	repeats map[*Record]*Record
	where   map[*Charge]place
	counted []*Charge
	waiting []*Waiting
}

// place is the billing date a charge is for, or why it has none.
type place struct {
	on    *date.Date
	being string
}

type pairing struct {
	receipt, line *Record
	gap           *big.Rat
	days, i, j    int
}

// sort works out what the records come to, from them and the owner's
// decisions alone and never from their order.
func (sub *Subscription) sort() *sorting {
	if sub.sorted != nil {
		return sub.sorted
	}

	confirmed := sub.confirmedPairs()
	receipts, mails, repeats := sub.receipts(confirmed)

	twice := make(map[*Record]bool)

	var lines []*Record

	for _, record := range sub.Charges {
		if record.Removed() {
			continue
		}

		if sub.readTwice(record) {
			twice[record] = true
		} else if record.Source == Statement {
			lines = append(lines, record)
		}
	}

	receipts = slices.DeleteFunc(receipts, func(r *Record) bool { return twice[r] })

	slices.SortStableFunc(lines, compareRecords)

	result := &sorting{
		counted: nil, waiting: nil, repeats: repeats, where: make(map[*Charge]place),
	}
	// Set before the checks below, which use the billing dates found so far.
	sub.sorted = result

	sub.check(result, sub.pair(receipts, lines, mails, confirmed))

	for _, record := range sub.Charges {
		if !twice[record] || repeats[record] != nil {
			continue
		}

		alone := single(record)
		if record.Source == Receipt {
			alone.Repeats = mails[record][1:]
		}

		waiting := &Waiting{Charge: alone, Reason: ReadTwice, Hits: nil}

		for _, charge := range result.counted {
			if slices.ContainsFunc(charge.Records(), func(other *Record) bool {
				return sameEntry(other, record)
			}) {
				waiting.Hits = append(waiting.Hits, charge)
			}
		}

		result.waiting = append(result.waiting, waiting)
	}

	slices.SortStableFunc(result.counted, func(left, right *Charge) int {
		return cmp.Compare(left.On(), right.On())
	})

	return result
}

// confirmedPairs returns the line for each receipt the owner paired. The
// answer can be on either record and a correction can make it inapplicable.
func (sub *Subscription) confirmedPairs() map[*Record]*Record {
	pairs := make(map[*Record]*Record)

	for _, one := range sub.Charges {
		if one.Removed() || one.PairWith == "" {
			continue
		}

		other := sub.Find(one.PairWith)
		if other == nil || other.Removed() || one.Source == other.Source ||
			one.refund() != other.refund() {
			continue
		}

		if one.Source == Receipt {
			pairs[one] = other
		} else if other.PairWith == "" {
			pairs[other] = one
		}
	}

	return pairs
}

// receipts returns the receipts without repeats, each with all its mails.
func (sub *Subscription) receipts(
	confirmed map[*Record]*Record,
) ([]*Record, map[*Record][]*Record, map[*Record]*Record) {
	var all, kept []*Record

	for _, record := range sub.Charges {
		if record.Source == Receipt && !record.Removed() {
			all = append(all, record)
		}
	}

	slices.SortStableFunc(all, compareRecords)

	mails := make(map[*Record][]*Record)
	repeats := make(map[*Record]*Record)

	for _, record := range all {
		index := -1
		if !record.Accepted && record.PairWith == "" || confirmed[record] != nil {
			index = slices.IndexFunc(kept, func(first *Record) bool {
				if confirmed[record] != nil && (first.Accepted || confirmed[first] != nil) {
					return false
				}

				return slices.ContainsFunc(mails[first], func(mail *Record) bool {
					return sub.repeats(first, record, mail.On)
				})
			})
		}

		switch {
		case index < 0:
			kept = append(kept, record)
			mails[record] = []*Record{record}
		case confirmed[record] != nil:
			// Keep the paired receipt even when another mail came earlier.
			first := kept[index]
			kept[index] = record
			mails[record] = append([]*Record{record}, mails[first]...)

			for _, mail := range mails[first] {
				repeats[mail] = record
			}

			delete(mails, first)
		default:
			repeats[record] = kept[index]
			mails[kept[index]] = append(mails[kept[index]], record)
		}
	}

	return kept, mails, repeats
}

// pair joins receipts and statement lines that are one charge.
func (sub *Subscription) pair(
	receipts, lines []*Record, mails map[*Record][]*Record, confirmed map[*Record]*Record,
) []*Charge {
	var charges []*Charge

	used := make(map[*Record]bool)
	join := func(receipt, line *Record) {
		used[receipt], used[line] = true, true
		charges = append(
			charges,
			&Charge{Receipt: receipt, Line: line, Repeats: mails[receipt][1:]},
		)
	}

	for _, receipt := range receipts {
		if line := confirmed[receipt]; line != nil && !used[line] {
			join(receipt, line)
		}
	}

	for _, fit := range sub.fits(receipts, lines, mails) {
		if !used[fit.receipt] && !used[fit.line] {
			join(fit.receipt, fit.line)
		}
	}

	for _, receipt := range receipts {
		if !used[receipt] {
			charges = append(
				charges,
				&Charge{Receipt: receipt, Line: nil, Repeats: mails[receipt][1:]},
			)
		}
	}

	for _, line := range lines {
		if !used[line] {
			charges = append(charges, single(line))
		}
	}

	return charges
}

// mixed reports an extra receipt with a line that isn't recorded as extra.
func (fit pairing) mixed() bool { return fit.receipt.Kind != fit.line.Kind }

// fits returns the possible pairs, those of the same kind first, then the
// closest in time, then the closest in amount.
func (sub *Subscription) fits(receipts, lines []*Record, mails map[*Record][]*Record) []pairing {
	var fits []pairing

	for i, receipt := range receipts {
		dates := datesOf(mails[receipt])

		for j, line := range lines {
			if !sub.near(receipt, line, dates) || apart(receipt, line) {
				continue
			}

			gap, _ := sub.difference(receipt, line)
			if gap == nil || gap.Cmp(tolerance) > 0 {
				continue
			}

			fits = append(fits, pairing{
				receipt: receipt, line: line, gap: gap, days: nearest(dates, line.On), i: i, j: j,
			})
		}
	}

	slices.SortFunc(fits, func(left, right pairing) int {
		return cmp.Or(
			compareBools(left.mixed(), right.mixed()),
			cmp.Compare(left.days, right.days),
			left.gap.Cmp(right.gap),
			compareRecords(left.receipt, right.receipt),
			compareRecords(left.line, right.line),
			cmp.Compare(left.i, right.i),
			cmp.Compare(left.j, right.j),
		)
	})

	return fits
}

// check goes through the charges one by one, those the owner decided about
// first, then those on a statement, then the receipts.
func (sub *Subscription) check(result *sorting, charges []*Charge) {
	for _, charge := range charges {
		result.where[charge] = sub.place(charge)
	}

	slices.SortStableFunc(charges, func(left, right *Charge) int {
		return cmp.Or(
			compareBools(!left.Decided(), !right.Decided()),
			compareBools(left.Line == nil, right.Line == nil),
			cmp.Compare(left.On(), right.On()),
			slices.CompareFunc(left.Records(), right.Records(), compareRecords),
		)
	})

	for _, charge := range charges {
		hits, reason := sub.hits(result, charge)

		if where := result.where[charge]; charge.Kind() == Regular && where.on == nil &&
			reason != AmountsDiffer && reason != RateUnknown {
			reason = where.being
		}

		if reason == "" && sub.lost(charge) {
			reason = RemovedEarlier
		}

		if reason == "" || charge.Decided() {
			result.counted = append(result.counted, charge)
		} else {
			result.waiting = append(
				result.waiting, &Waiting{Charge: charge, Reason: reason, Hits: hits},
			)
		}
	}
}

// hits returns the counted charges that a charge collides with, and the reason
// that says most about it.
func (sub *Subscription) hits(result *sorting, charge *Charge) ([]*Charge, string) {
	var (
		hits   []*Charge
		reason string
	)

	for _, other := range result.counted {
		why := sub.collide(charge, other, result.where[charge].on, result.where[other].on)
		if why == "" {
			continue
		}

		hits = append(hits, other)

		if reason == "" || why == AmountsDiffer || why == RateUnknown {
			reason = why
		}
	}

	return hits, reason
}

// collide returns why a charge can't count beside another one, or "".
//
//nolint:gocyclo // Each case is one sentence of the design.
func (sub *Subscription) collide(charge, other *Charge, mine, theirs *date.Date) string {
	if toldApart(charge, other) {
		return ""
	}

	// A receipt that is close enough to a line without one.
	if charge.Receipt != nil && charge.Line == nil && other.Line != nil && other.Receipt == nil &&
		sub.near(charge.Receipt, other.Line, charge.dates()) {
		if _, known := sub.difference(charge.Receipt, other.Line); !known {
			return RateUnknown
		}

		return AmountsDiffer
	}

	if mine != nil && theirs != nil && *mine == *theirs {
		return BillingDateTaken
	}

	if charge.Line == nil && other.Receipt != nil &&
		charge.Kind() == Refund && other.Kind() == Refund &&
		charge.Receipt.Amount == other.Receipt.Amount &&
		charge.Receipt.Currency == other.Receipt.Currency {
		return SameRefund
	}

	return ""
}

func toldApart(charge, other *Charge) bool {
	return slices.ContainsFunc(charge.Records(), func(record *Record) bool {
		return slices.ContainsFunc(other.Records(), func(against *Record) bool {
			return apart(record, against)
		})
	})
}

// lost reports a charge without a partner that was first recorded after the
// removal of one that it would repeat or pair with.
func (sub *Subscription) lost(charge *Charge) bool {
	records := charge.Records()
	if len(records) != 1 {
		return false
	}

	record := records[0]

	return slices.ContainsFunc(sub.Charges, func(gone *Record) bool {
		if !gone.Removed() || gone.RemovedAt >= record.RecordedAt {
			return false
		}

		if gone.Source == record.Source {
			return sub.repeats(gone, record, gone.On)
		}

		return sub.couple(gone, record)
	})
}

// readTwice reports one item read in two ways: as regular and extra, or with
// two printed amounts.
func (sub *Subscription) readTwice(record *Record) bool {
	return !record.Accepted && slices.ContainsFunc(sub.Charges, func(other *Record) bool {
		return !other.Removed() && sameEntry(other, record) &&
			(other.Kind == Regular && record.Kind == Extra ||
				other.Kind == record.Kind && conflict(other, record) &&
					compareOriginals(other.Original, record.Original) < 0)
	})
}

// window is 7 days, and always less than half the interval: 3 for a weekly
// plan.
func (sub *Subscription) window(on date.Date) int {
	const half = 2

	return min(joinDays, (sub.CurrentPrice(on).length()-parts)/(half*parts))
}

// near reports whether a receipt and a statement line can belong together by
// kind and date.
func (sub *Subscription) near(receipt, line *Record, dates []date.Date) bool {
	if receipt.refund() != line.refund() || line.Kind == Extra && receipt.Kind != Extra {
		return false
	}

	if receipt.refund() {
		return nearest(dates, line.On) <= refundJoinDays
	}

	return nearest(dates, line.On) <= sub.window(line.On)
}

var tolerance = big.NewRat(1, 10) //nolint:mnd // 10%.

// difference returns how far a statement line is from a receipt, or nil when
// the amounts can't agree. The flag is false when the rate isn't known.
func (sub *Subscription) difference(receipt, line *Record) (*big.Rat, bool) {
	same := func(left, right int64) *big.Rat {
		if left == right {
			return new(big.Rat)
		}

		return nil
	}

	if line.Original != nil && line.Original.Currency == receipt.Currency {
		return same(line.Original.Minor, receipt.Amount), true
	}

	if receipt.Currency == money.Home {
		return same(line.Amount, receipt.Amount), true
	}

	want := sub.toHome(integer(receipt.Amount), receipt.Currency, receipt.On)
	if want == nil {
		return nil, false
	}

	if want.Sign() == 0 {
		return same(line.Amount, 0), true
	}

	gap := new(big.Rat).Sub(integer(line.Amount), want)

	return gap.Quo(gap.Abs(gap), want), true
}

// repeats reports whether a receipt is another mail about the same charge as
// an older one, of which one mail came on a given day.
func (sub *Subscription) repeats(older, newer *Record, on date.Date) bool {
	return newer.Source == Receipt && !newer.refund() && !older.refund() &&
		(newer.Kind == Extra) == (older.Kind == Extra) &&
		older.Amount == newer.Amount && older.Currency == newer.Currency &&
		distance(on, newer.On) <= joinDays &&
		sub.CurrentPrice(newer.On).length() >= fourWeeks
}

func (sub *Subscription) couple(one, other *Record) bool {
	receipt, line := one, other
	if one.Source != Receipt {
		receipt, line = other, one
	}

	if !sub.near(receipt, line, []date.Date{receipt.On}) || apart(receipt, line) {
		return false
	}

	gap, _ := sub.difference(receipt, line)

	return gap != nil && gap.Cmp(tolerance) <= 0
}
