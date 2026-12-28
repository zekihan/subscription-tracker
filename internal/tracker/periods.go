package tracker

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/rules"
)

// periodNote says which end dates and prices that were recorded before a
// cancellation or a restart are gone, or apply again. A request that is
// repeated gets the same note.
func (current *state) periodNote(
	ctx context.Context, op string, sub *subscription, before rows, result Changed,
) (*string, error) {
	if !result.Changed {
		if result.ChangeID == nil {
			return nil, nil //nolint:nilnil // There is nothing to say.
		}

		var err error

		before, err = current.rowsBefore(ctx, *result.ChangeID)
		if err != nil || before == nil {
			return nil, err
		}
	}

	was, err := current.at(before).find(sub.row.ID)
	if err != nil {
		return nil, err
	}

	// Without a price of its own the plan goes on, and that is what was asked for.
	goesOn := op == OpResumeSubscription &&
		!slices.ContainsFunc(sub.Prices, func(price *rules.Price) bool {
			return priceWithID(was, price.ID) == nil
		})

	texts := append(changedEnds(was, sub, goesOn), changedPrices(was, sub)...)
	if len(texts) == 0 {
		return nil, nil //nolint:nilnil // There is nothing to say.
	}

	return new(strings.Join(texts, " ")), nil
}

func changedEnds(was, sub *subscription, goesOn bool) []string {
	var texts []string

	for _, end := range was.EndDates {
		switch {
		case slices.Contains(sub.EndDates, end):
			if !stops(was, end) && stops(sub, end) {
				texts = append(texts, "The end date "+dateText(end)+" applies again.")
			}
		case !goesOn:
			texts = append(texts, "Its end date was "+dateText(end)+".")
		}
	}

	return texts
}

func changedPrices(was, sub *subscription) []string {
	var texts []string

	for _, price := range was.Ordered() {
		text := "The price from " + dateText(price.First) + " (" + priceText(price) + ") "
		now := priceWithID(sub, price.ID)

		switch {
		case now == nil:
			texts = append(texts, text+"was removed.")
		case !was.Applies(price) && sub.Applies(now):
			texts = append(texts, text+"applies again.")
		}
	}

	return texts
}

// stops reports whether a price that applies ends on a day.
func stops(sub *subscription, on date.Date) bool {
	return slices.ContainsFunc(sub.Prices, func(price *rules.Price) bool {
		stop, ends := sub.Stop(price)

		return sub.Applies(price) && ends && *stop == on
	})
}

func dateText(on date.Date) string {
	year, month, day := on.Civil()

	return strconv.Itoa(day) + " " + monthNames[month-1] + " " + strconv.Itoa(year)
}
