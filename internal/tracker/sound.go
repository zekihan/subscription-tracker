package tracker

import (
	"slices"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/rules"
)

// sound checks what an undo makes of some subscriptions, as a change would:
// no price comes back to life because the one before it goes, no pause comes
// before the first price, and each pair is a receipt and a statement line that
// have no other partner. What was like that before doesn't matter.
func (current *state) sound(reverted rows, subscriptionIDs []string) bool {
	affected := make(rows)

	for name, row := range reverted {
		if slices.Contains(subscriptionIDs, subscriptionOf(row)) {
			affected[name] = row
		}
	}

	for _, sub := range current.at(affected).subs {
		was, err := current.find(sub.row.ID)
		if err != nil {
			continue // It comes back as it was.
		}

		if revives(was, sub) || startsLate(sub) && !startsLate(was) {
			return false
		}

		known := wrongPairs(was)
		if slices.ContainsFunc(wrongPairs(sub), func(id string) bool {
			return !slices.Contains(known, id)
		}) {
			return false
		}
	}

	return true
}

// revives reports a price that applies again only because another one goes, and
// not because of a restart or an end date that the same undo changes.
func revives(was, sub *subscription) bool {
	left := *was.Subscription
	left.Prices = slices.DeleteFunc(slices.Clone(was.Prices), func(price *rules.Price) bool {
		return priceWithID(sub, price.ID) == nil
	})
	left.Touch()

	return slices.ContainsFunc(left.Prices, func(price *rules.Price) bool {
		return !was.Applies(price) && left.Applies(price) &&
			sub.Applies(priceWithID(sub, price.ID))
	})
}

// startsLate reports a pause before the first price.
func startsLate(sub *subscription) bool {
	first := sub.Ordered()[0]

	return first.Resumes || slices.ContainsFunc(sub.EndDates, func(end date.Date) bool {
		return end < first.First
	})
}

// wrongPairs returns the records with an answer that can't be one.
func wrongPairs(sub *subscription) []string {
	var wrong []string

	partners := make(map[string]string)

	for _, record := range sub.Charges {
		if record.Removed() || record.PairWith == "" {
			continue
		}

		other := sub.Find(record.PairWith)
		if other == nil || other.Removed() {
			continue // It counts alone.
		}

		taken := partners[other.ID] != "" || other.PairWith != "" && other.PairWith != record.ID
		if taken || other.Source == record.Source ||
			(other.Kind == rules.Refund) != (record.Kind == rules.Refund) {
			wrong = append(wrong, record.ID)
		}

		partners[other.ID] = record.ID
	}

	return wrong
}

func priceWithID(sub *subscription, id string) *rules.Price {
	index := slices.IndexFunc(sub.Prices, func(price *rules.Price) bool { return price.ID == id })
	if index < 0 {
		return nil
	}

	return sub.Prices[index]
}
