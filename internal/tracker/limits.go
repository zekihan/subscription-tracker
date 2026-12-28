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

func (older *OlderCharges) add(on date.Date) {
	older.From, older.To = min(older.From, on), max(older.To, on)
}

type period struct{ from, to date.Date }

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
	kept := 0

	detail.Charges = slices.DeleteFunc(detail.Charges, func(charge Charge) bool {
		switch {
		case charge.Waiting != nil:
			return false
		case charge.Date > shown.to:
			return true
		case charge.Date >= shown.from && kept < maxShown:
			kept++

			return false
		}

		older.add(charge.Date)
		older.Count++

		return true
	})

	kept = 0

	slices.SortStableFunc(detail.Removed, func(left, right Record) int {
		return cmp.Compare(right.Date, left.Date)
	})

	detail.Removed = slices.DeleteFunc(detail.Removed, func(record Record) bool {
		switch {
		case record.Date > shown.to:
			return true
		case record.Date >= shown.from && kept < maxShown:
			kept++

			return false
		}

		older.add(record.Date)
		older.Removed++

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

	later := LaterCharges{From: date.Max, Count: 0}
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

	slices.Reverse(left)

	return left, &later
}
