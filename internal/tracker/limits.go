//nolint:tagliatelle // Wire names are snake_case.
package tracker

import (
	"cmp"
	"slices"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/rules"
)

// An agent takes answers of a limited size, about 25,000 tokens.
const (
	// How far back charges go when nothing else is asked for.
	usualMonths = 13
	// How many charges of a subscription one answer has, beside
	// those that wait. A year of a weekly plan fits.
	maxShown = 60
	// How many lines to check the overview has, and how many of them are for
	// charges that wait when there are many of both.
	maxToCheck, minWaiting = 40, 20
	// How many upcoming lines one answer has.
	maxUpcoming = 100
)

// OlderCharges says what an answer leaves out. To is the newest day of it.
type OlderCharges struct {
	From    date.Date `json:"from"`
	To      date.Date `json:"to"`
	Count   int       `json:"count"`
	Removed int       `json:"removed"`
}

type period struct{ from, to date.Date }

// firstShown returns the first day of a page that ends on a day: the newest
// entries of a period, whole days of them. Dates come newest first.
func (shown period) firstShown(dates []date.Date) date.Date {
	var (
		last  date.Date
		count int
	)

	for _, on := range dates {
		switch {
		case on > shown.to:
			continue
		case on < shown.from:
			return shown.from
		case count >= maxShown && on != last:
			return last
		}

		last = on
		count++
	}

	return shown.from
}

func (older *OlderCharges) add(on date.Date) {
	older.From, older.To = min(older.From, on), max(older.To, on)
}

func (input *GetInput) period(today date.Date) (period, error) {
	from, err := parseOptionalDate("charges_from", input.ChargesFrom)
	if err != nil {
		return period{}, err
	}

	to, err := parseOptionalDate("charges_to", input.ChargesTo)
	if err != nil {
		return period{}, err
	}

	shown := period{from: date.Min, to: date.Max}

	switch {
	case from != nil:
		shown.from = *from
	case to == nil:
		shown.from = (today.Month() - usualMonths).On(today.Day())
	}

	if to != nil {
		shown.to = *to
	}

	if shown.from > shown.to {
		return period{}, invalid("charges_from", "must not be after charges_to")
	}

	return shown, nil
}

// show keeps the newest charges of a period and all that wait, and says how
// many older ones there are, or returns nil.
func (detail *SubscriptionDetail) show(shown period) *OlderCharges {
	older := OlderCharges{From: date.Max, To: date.Min, Count: 0, Removed: 0}
	slices.SortStableFunc(detail.Removed, func(left, right Record) int {
		return cmp.Compare(right.Date, left.Date)
	})

	charges := make([]date.Date, 0, len(detail.Charges))
	removed := make([]date.Date, 0, len(detail.Removed))

	for index := range detail.Charges {
		if detail.Charges[index].Waiting == nil {
			charges = append(charges, detail.Charges[index].Date)
		}
	}

	for index := range detail.Removed {
		removed = append(removed, detail.Removed[index].Date)
	}

	// Both have the same first day, so that the next page repeats nothing.
	from := max(shown.firstShown(charges), shown.firstShown(removed))

	detail.Charges = slices.DeleteFunc(detail.Charges, func(charge Charge) bool {
		if charge.Waiting != nil || charge.Date >= from && charge.Date <= shown.to {
			return false
		}

		if charge.Date < from {
			older.add(charge.Date)
			older.Count++
		}

		return true
	})
	detail.Removed = slices.DeleteFunc(detail.Removed, func(record Record) bool {
		if record.Date >= from && record.Date <= shown.to {
			return false
		}

		if record.Date < from {
			older.add(record.Date)
			older.Removed++
		}

		return true
	})

	if older.Count+older.Removed == 0 {
		return nil
	}

	return &older
}

// LaterCharges says which upcoming charges an answer leaves out.
type LaterCharges struct {
	From  date.Date `json:"from"`
	Count int       `json:"count"`
}

// nearest leaves the last of the routine charges out when there are too many.
// What has to be known early, such as a yearly charge, stays.
func nearest(lines []Upcoming) ([]Upcoming, *LaterCharges) {
	if len(lines) <= maxUpcoming {
		return lines, nil
	}

	var later LaterCharges

	most := len(lines) - maxUpcoming
	left := make([]Upcoming, 0, maxUpcoming)

	for _, line := range slices.Backward(lines) {
		if later.Count < most && line.Kind == rules.UpcomingCharge && !line.LessOften &&
			line.CancelBy == nil {
			later.From = line.Date
			later.Count++

			continue
		}

		left = append(left, line)
	}

	if later.Count == 0 {
		return lines, nil
	}

	slices.Reverse(left)

	return left, &later
}

// MoreToCheck says how many lines about a subscription, or about a payment
// method, the overview leaves out.
type MoreToCheck struct {
	SubscriptionID *string `json:"subscription_id"`
	Name           string  `json:"name"`
	Count          int     `json:"count"`
}

// mostUrgent puts the charges that wait first, the oldest first, and leaves out
// what is too much for one answer.
func mostUrgent(lines []ToCheck) ([]ToCheck, []MoreToCheck) {
	var waiting, others []ToCheck

	for index := range lines {
		if lines[index].Type == CheckWaiting {
			waiting = append(waiting, lines[index])
		} else {
			others = append(others, lines[index])
		}
	}

	slices.SortStableFunc(waiting, func(left, right ToCheck) int {
		return cmp.Compare(left.Charge.Date, right.Charge.Date)
	})

	shown := min(len(waiting), max(maxToCheck-len(others), minWaiting))
	rest := min(len(others), maxToCheck-shown)
	more := []MoreToCheck{}

	left := slices.Concat(waiting[shown:], others[rest:])
	for place := range left {
		line := &left[place]

		index := slices.IndexFunc(more, func(known MoreToCheck) bool {
			return known.Name == line.Name && samePointer(known.SubscriptionID, line.SubscriptionID)
		})
		if index < 0 {
			index = len(more)
			more = append(more, MoreToCheck{
				SubscriptionID: line.SubscriptionID, Name: line.Name, Count: 0,
			})
		}

		more[index].Count++
	}

	return append(append([]ToCheck{}, waiting[:shown]...), others[:rest]...), more
}
