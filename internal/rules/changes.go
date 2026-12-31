package rules

import (
	"errors"
	"slices"

	"github.com/zekihan/subscription-tracker/internal/date"
)

// Reasons to refuse a change.
var (
	ErrResumeInstead = errors.New("the plan has ended before that day; resume it instead")
	ErrAcrossEnd     = errors.New("a price can't move across an end date; resume the plan instead")
	ErrLastPrice     = errors.New("a subscription keeps at least one price")
	ErrRevives       = errors.New(
		"the plan ended before the next price, so it would start again without this one; " +
			"correct the price or the end date instead",
	)
	ErrNotWaiting     = errors.New("the charge doesn't wait for an answer")
	ErrNotInTheWay    = errors.New("the other charge no longer stands in the way")
	ErrPaired         = errors.New("the other charge already has a partner from an earlier answer")
	ErrSameSource     = errors.New("only a receipt and a statement line can be the same charge")
	ErrBeforeStart    = errors.New("is before the first charge date")
	ErrPriceDateTaken = errors.New("another price already starts on that day")
)

// Recorded says what became of an entry.
type Recorded struct {
	// Added holds the new records, one for each further copy.
	Added []*Record
	// Matches holds those that were there already.
	Matches []*Record
	// Filled holds matches that got the printed foreign amount.
	Filled []*Record
}

// Record stores an entry unless it is there already. Copies says how many
// identical ones there are in all. An earlier version of a corrected charge
// also recognizes the entry, but it is the same charge as the corrected one.
func (sub *Subscription) Record(entry *Record, copies int, newID func() string) Recorded {
	var result Recorded

	places := make(map[string]int)

	for _, record := range sub.Charges {
		if !sameEntry(record, entry) || record.Kind != entry.Kind || conflict(record, entry) {
			continue
		}

		// What was taken out of it before stays out.
		if record.Original == nil && entry.Original != nil && !sub.hadOriginal(record, entry) {
			original := *entry.Original
			record.Original = &original
			result.Filled = append(result.Filled, record)
		}

		place, ok := places[record.charge()]

		switch {
		case !ok:
			places[record.charge()] = len(result.Matches)
			result.Matches = append(result.Matches, record)
		case record.VersionOf == "":
			result.Matches[place] = record
		}
	}

	for range copies - len(result.Matches) {
		record := *entry
		record.ID = newID()
		sub.Charges = append(sub.Charges, &record)
		result.Added = append(result.Added, &record)
	}

	sub.Touch()

	return result
}

// hadOriginal reports that some version of a charge has had the printed amount
// of an entry.
func (sub *Subscription) hadOriginal(record, entry *Record) bool {
	return slices.ContainsFunc(sub.Charges, func(version *Record) bool {
		return version.charge() == record.charge() && equal(version.Original, entry.Original)
	})
}

// charge returns the ID of the corrected record when this is an earlier
// version of it, or else its own.
func (record *Record) charge() string {
	if record.VersionOf != "" {
		return record.VersionOf
	}

	return record.ID
}

// found is a charge that an answer can be about, with what it collides with.
type found struct {
	charge *Charge
	hits   []*Charge
}

// Asked returns the charge that a record belongs to when the owner can answer
// about it: a waiting one, a repeat or a removed one.
func (sub *Subscription) asked(record *Record) *found {
	for _, waiting := range sub.Waiting() {
		if waiting.Has(record) {
			return &found{charge: waiting.Charge, hits: waiting.Hits}
		}
	}

	if !record.Removed() && sub.RepeatOf(record) == nil {
		return nil
	}

	alone := single(record)
	mine := sub.BillingDate(alone)

	var hits []*Charge

	for _, other := range sub.Counted() {
		if sub.collide(alone, other, mine, sub.BillingDate(other)) != "" {
			hits = append(hits, other)
		}
	}

	return &found{charge: alone, hits: hits}
}

// Add says that a charge is another one than those in its way. It also makes a
// repeat count and brings back a removed one.
func (sub *Subscription) Add(record *Record) error {
	asked := sub.asked(record)
	if asked == nil {
		return ErrNotWaiting
	}

	sub.accept(asked)

	return nil
}

func (sub *Subscription) accept(asked *found) {
	for _, record := range asked.charge.Records() {
		if record.VersionOf != "" { // The corrected one keeps its partner.
			record.PairWith = ""
		}

		record.RemovedAt, record.Accepted, record.VersionOf = 0, true, ""

		for _, hit := range asked.hits {
			for _, other := range hit.Records() {
				if !other.Removed() && !slices.Contains(record.ApartFrom, other.ID) {
					record.ApartFrom = append(slices.Clone(record.ApartFrom), other.ID)
				}
			}
		}
	}

	sub.Touch()
}

// Pair says that a receipt and a statement line are one charge.
func (sub *Subscription) Pair(record, other *Record) error {
	asked := sub.asked(record)

	switch {
	case asked == nil:
		return ErrNotWaiting
	case record.Source == other.Source || record.refund() != other.refund():
		return ErrSameSource
	case other.Removed() || !sub.canPair(asked, other):
		return ErrNotInTheWay
	}

	for _, partner := range sub.Charges {
		if partner.Removed() || partner == record {
			continue
		}

		if partner.PairWith == other.ID || partner == other && partner.PairWith != "" {
			return ErrPaired
		}
	}

	record.PairWith, record.Accepted = other.ID, true
	record.RemovedAt, record.VersionOf = 0, ""

	sub.Touch()

	return nil
}

// canPair reports whether another record stands in the way of a charge or
// waits itself.
func (sub *Subscription) canPair(asked *found, other *Record) bool {
	return slices.ContainsFunc(asked.hits, func(hit *Charge) bool { return hit.Has(other) }) ||
		slices.ContainsFunc(
			sub.Waiting(),
			func(waiting *Waiting) bool { return waiting.Has(other) },
		)
}

// Replace says that the other charge was wrong. It is removed and this one
// counts.
func (sub *Subscription) Replace(record, other *Record, now int64) error {
	asked := sub.asked(record)
	if asked == nil {
		return ErrNotWaiting
	}

	index := slices.IndexFunc(asked.hits, func(hit *Charge) bool { return hit.Has(other) })
	if index < 0 {
		return ErrNotInTheWay
	}

	wrong := asked.hits[index]
	remove(now, wrong.Records()...)
	remove(now, wrong.Repeats...)
	sub.accept(asked)

	return nil
}

// Dismiss says that a waiting charge or a repeat is wrong and removes it.
func (sub *Subscription) Dismiss(record *Record, now int64) error {
	asked := sub.asked(record)
	if asked == nil {
		return ErrNotWaiting
	}

	if !record.Removed() {
		remove(now, asked.charge.Records()...)
		remove(now, asked.charge.Repeats...)
		sub.Touch()
	}

	return nil
}

func remove(now int64, records ...*Record) {
	for _, record := range records {
		if !record.Removed() {
			record.RemovedAt = now
		}
	}
}

// lastPrice returns the price that applied last by a day, or the one after a
// trial that ended before it cost anything.
func (sub *Subscription) lastPrice(on date.Date) *Price {
	ordered := sub.Ordered()
	last := 0

	for index, price := range ordered {
		if price.First <= on && sub.Applies(price) {
			last = index
		}
	}

	if ordered[last].Free() && last+1 < len(ordered) {
		last++
	}

	return ordered[last]
}

// Correct changes a record. It keeps its ID, its answers and the time it was
// recorded. The earlier version stays as a removed copy, to recognize the same
// mail, unless only the owner's remarks about it change. An answer that it is
// the same charge as another one goes when they can't be any more.
func (sub *Subscription) Correct(
	record *Record,
	now int64,
	newID func() string,
	change func(*Record),
) {
	earlier := *record
	change(record)

	if !sameEntry(&earlier, record) || earlier.Kind != record.Kind ||
		!equal(earlier.Original, record.Original) {
		earlier.ID, earlier.RemovedAt, earlier.VersionOf = newID(), now, record.ID
		// The corrected version goes last, as if it had just been written.
		sub.Charges = append(slices.Clone(sub.Charges), record)
		sub.Charges[slices.Index(sub.Charges, record)] = &earlier
	}

	if earlier.Source != record.Source || earlier.refund() != record.refund() {
		sub.unpair(record)
	}

	sub.Touch()
}

// unpair takes back that a record is the same charge as another one. Only a
// receipt and a statement line of the same direction can be.
func (sub *Subscription) unpair(record *Record) {
	for _, other := range sub.Charges {
		if other.Removed() || other.PairWith == "" {
			continue
		}

		if other == record || other.PairWith == record.ID {
			other.PairWith, other.Accepted = "", false
		}
	}
}

// RemoveCharges removes records, a receipt with its repeats.
func (sub *Subscription) RemoveCharges(now int64, records ...*Record) {
	gone := slices.Clone(records)

	for _, record := range sub.Charges {
		if first := sub.RepeatOf(record); first != nil && slices.Contains(records, first) {
			gone = append(gone, record)
		}
	}

	remove(now, gone...)
	sub.Touch()
}

// NextBillingDate returns the next date that nothing has been paid for yet, or
// today when nothing is due.
func (sub *Subscription) NextBillingDate(today date.Date) date.Date {
	if open := sub.Open(today); len(open) > 0 {
		return open[0].On
	}

	return today
}

// billingForChange keeps the old schedule for backdated prices. Otherwise a
// trial or a move can put the next bill on a later price's first charge date.
func (sub *Subscription) billingForChange(base *Price, start date.Date) Billing {
	bill := Billing{Price: base, On: base.OnOrAfter(start)}
	if start < base.First {
		return bill
	}

	for _, next := range sub.Ordered() {
		if next.First <= bill.Price.First || !sub.Applies(next) {
			continue
		}

		if _, ends := sub.Stop(bill.Price); ends {
			break
		}

		free := bill.Price.Free() && bill.On > bill.Price.First
		if bill.On < next.First && !free && !sub.moved(bill) {
			break
		}

		bill = Billing{Price: next, On: next.First}
	}

	return bill
}

// ChangePrice adds a price from a day on, or replaces the one that starts on
// the same day. The billing day stays unless the interval changes or move is
// set. The flag is false when the price is like that already.
//
//nolint:gocyclo // The steps depend on each other.
func (sub *Subscription) ChangePrice(
	start date.Date, move bool, newID func() string, terms func(*Price),
) (*Price, bool, error) {
	base := sub.Ordered()[0]

	for _, price := range sub.Ordered() {
		if price.First <= start && sub.Applies(price) {
			base = price
		}
	}

	price := *base
	price.Day = 0
	terms(&price)

	keeps := !move && price.Unit == base.Unit && price.Count == base.Count
	if keeps {
		bill := sub.billingForChange(base, start)
		if bill.Price != base {
			base = bill.Price
			price = *base
			terms(&price)
		}

		price.First, price.Day = bill.On, base.billingDay()
	} else {
		price.First = start
	}

	price.FixDay()

	if stop, ends := sub.Stop(base); ends && *stop <= price.First {
		return nil, false, ErrResumeInstead
	}

	price.ID, price.Resumes = "", false

	index := slices.IndexFunc(sub.Prices, func(old *Price) bool { return old.First == price.First })
	there := base

	switch {
	case index >= 0:
		there = sub.Prices[index]
		price.ID, price.Resumes = there.ID, there.Resumes
	case !keeps || base.First > price.First:
		there = nil
	}

	monthly := price.Unit == UnitMonth || price.Unit == UnitYear
	if there != nil && there.SameTerms(&price) &&
		(!monthly || there.billingDay() == price.billingDay()) {
		return there, false, nil
	}

	if index >= 0 {
		sub.Prices[index] = &price
	} else {
		price.ID = newID()
		sub.Prices = append(sub.Prices, &price)
	}

	sub.Touch()

	return &price, true, nil
}

// FixDay gives a month or year interval a billing day, and takes it from the
// others.
func (price *Price) FixDay() {
	switch {
	case price.months() == 0:
		price.Day = 0
	case price.Day == 0:
		price.Day = price.First.Day()
	}
}

// MovePrice corrects a first charge date. A price never moves across an end
// date.
func (sub *Subscription) MovePrice(price *Price, first date.Date) error {
	low, high := min(price.First, first), max(price.First, first)

	if slices.ContainsFunc(
		sub.EndDates,
		func(end date.Date) bool { return low < end && end <= high },
	) {
		return ErrAcrossEnd
	}

	if slices.ContainsFunc(sub.Prices, func(other *Price) bool {
		return other != price && other.First == first
	}) {
		return ErrPriceDateTaken
	}

	price.First = first

	sub.Touch()

	return nil
}

// revives reports a price that would apply with other prices although the plan
// ended before it.
func (sub *Subscription) revives(left *Subscription) bool {
	return slices.ContainsFunc(left.Prices, func(price *Price) bool {
		return left.Applies(price) && !sub.Applies(price)
	})
}

// RemovePrice deletes a price. The next price of the same period starts it
// when its first price is removed, if it is ever charged. After the very first
// price the next one is simply the start, without a pause before it.
func (sub *Subscription) RemovePrice(price *Price) error {
	ordered := sub.Ordered()
	if len(ordered) == 1 {
		return ErrLastPrice
	}

	index := slices.Index(ordered, price)
	left := &Subscription{
		Rates: sub.Rates, sorted: nil, grid: nil, Charges: nil, EndDates: sub.EndDates,
		Prices: slices.DeleteFunc(
			slices.Clone(ordered), func(p *Price) bool { return p == price },
		),
		Notice: sub.Notice,
	}

	if !price.Resumes && sub.revives(left) {
		return ErrRevives
	}

	if price.Resumes && index+1 < len(ordered) && sub.Applies(ordered[index+1]) {
		ordered[index+1].Resumes = true
	}

	sub.Prices = left.Prices

	if index == 0 {
		start := left.Prices[0]
		start.Resumes = false
		sub.EndDates = slices.DeleteFunc(slices.Clone(sub.EndDates), func(end date.Date) bool {
			return end < start.First
		})
	}

	sub.Touch()

	return nil
}

// End sets the end date, the first day without the subscription. Without one
// it is the first billing date that can still be avoided, or today for a free
// plan. A plan that already has an end date ahead keeps it, and only a planned
// resumption is called off. It returns the end date.
func (sub *Subscription) End(today date.Date, on *date.Date) (date.Date, error) {
	if on != nil {
		return sub.endOn(*on)
	}

	there := sub.EndDate(today)

	var restart *date.Date

	for _, price := range sub.planned(today) {
		if price.Resumes {
			restart = &price.First

			break
		}
	}

	if there != nil && restart == nil {
		return *there, nil
	}

	// Whatever the notice, a restart can be called off until it is paid.
	if restart != nil && !sub.settled()[*restart] {
		if before := sub.callOff(*restart); before != nil {
			return *before, nil
		}
	}

	after := today
	if there != nil {
		after = *restart
	}

	end := today
	if avoided := sub.firstAvoidable(today, after); avoided != nil {
		end = *avoided
	}

	return sub.addEnd(end), nil
}

// callOff removes a planned resumption with everything after it, and returns
// the end date before it. Without one, or a price before it, it changes
// nothing.
func (sub *Subscription) callOff(restart date.Date) *date.Date {
	before := slices.DeleteFunc(slices.Clone(sub.EndDates), func(end date.Date) bool {
		return end >= restart
	})
	left := slices.DeleteFunc(slices.Clone(sub.Prices), func(price *Price) bool {
		return price.First >= restart
	})

	if len(before) == 0 || len(left) == 0 {
		return nil
	}

	sub.EndDates, sub.Prices = before, left
	sub.Touch()

	last := slices.Max(before)

	return &last
}

func (sub *Subscription) endOn(on date.Date) (date.Date, error) {
	opened := sub.opened(on)
	if opened == nil {
		return 0, ErrBeforeStart
	}

	after := date.Max

	for _, price := range sub.Prices {
		if price.Resumes && price.First > *opened {
			after = min(after, price.First)
		}
	}

	sub.EndDates = slices.DeleteFunc(slices.Clone(sub.EndDates), func(end date.Date) bool {
		return *opened <= end && end < after
	})

	return sub.addEnd(on), nil
}

func (sub *Subscription) addEnd(on date.Date) date.Date {
	if !slices.Contains(sub.EndDates, on) {
		sub.EndDates = append(slices.Clone(sub.EndDates), on)
		slices.Sort(sub.EndDates)
	}

	sub.Touch()

	from := on
	if opened := sub.opened(on); opened != nil {
		from = *opened
	}

	for _, end := range sub.EndDates {
		if end >= from {
			return end
		}
	}

	return on
}

// Resume removes the end date when the plan goes on by then, as if it had not
// ended. Later it starts a new period with a price of its own, and what is
// still planned after today is removed. What has started since that day stays,
// so that a pause can be added to the past. It returns that price, or nil.
func (sub *Subscription) Resume(
	on, today date.Date, newID func() string, terms func(*Price),
) (*Price, error) {
	ordered := sub.Ordered()

	for _, end := range sub.EndDates { // The first one from that day on.
		if end < on {
			continue
		}

		from := end
		if opened := sub.opened(end); opened != nil {
			from = *opened
		}

		if from <= max(on, ordered[0].First) {
			sub.EndDates = slices.DeleteFunc(
				slices.Clone(sub.EndDates),
				func(other date.Date) bool {
					return other == end
				},
			)
			sub.Touch()

			return nil, nil //nolint:nilnil // The plan goes on without a new price.
		}

		break
	}

	if sub.running(on) != nil {
		return nil, nil //nolint:nilnil // Nothing to resume.
	}

	if on < ordered[0].First {
		return nil, ErrBeforeStart
	}

	price := *sub.lastPrice(on)
	price.ID, price.First, price.Resumes, price.Day = newID(), on, true, 0
	terms(&price)

	price.FixDay()

	gone := func(day date.Date) bool { return day == on || day > max(on, today) }

	sub.Prices = append(
		slices.DeleteFunc(
			slices.Clone(sub.Prices),
			func(p *Price) bool { return gone(p.First) },
		),
		&price,
	)
	sub.EndDates = slices.DeleteFunc(slices.Clone(sub.EndDates), gone)
	sub.Touch()

	return &price, nil
}
