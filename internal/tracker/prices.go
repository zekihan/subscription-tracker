//nolint:tagliatelle,govet // Wire names are snake_case and fields stay in the order of docs/API.md.
package tracker

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/rules"
)

// Names of the operations on prices.
const (
	OpChangePrice = "change_price"
	OpUpdatePrice = "update_price"
	OpRemovePrice = "remove_price"
)

// ChangePriceInput is the input of change_price.
type ChangePriceInput struct {
	PriceFields

	ID            string  `json:"id"`
	From          *string `json:"from,omitempty"`
	FirstChargeOn *string `json:"first_charge_on,omitempty"`
}

// PriceOutput is a price after a change, and its subscription.
type PriceOutput struct {
	Changed

	// Note says what became of the last billing date before the new price, when
	// the billing day isn't the same.
	Note         *string      `json:"note"`
	Price        Price        `json:"price"`
	Subscription Subscription `json:"subscription"`
}

// oldDates is what there is to say about the old billing dates of a
// subscription.
type oldDates struct {
	// Notes has a sentence for each price that starts on another billing day
	// than the one before it.
	notes map[string]string
	// Moved has the dates that aren't billing dates any more.
	moved []date.Date
}

func (current *state) oldDates(sub *subscription) oldDates {
	dates := oldDates{notes: make(map[string]string), moved: nil}

	for _, price := range sub.Ordered() {
		old := sub.OldDateBefore(price)
		if old == nil {
			continue
		}

		if note := current.oldDateNote(old, price); note != "" {
			dates.notes[price.ID] = note
		}

		if old.Moved {
			dates.moved = append(dates.moved, old.On)
		}
	}

	return dates
}

// newNote returns what a change made different about old billing dates, before
// the price itself and before the one that follows it.
func (current *state) newNote(
	ctx context.Context, sub *subscription, price *rules.Price, before oldDates, result Changed,
) (*string, error) {
	// A price that was like that already gets its own note, and a request that
	// is repeated what it was told the first time.
	own := !result.Changed

	if own && result.ChangeID != nil {
		earlier, err := current.oldDatesBefore(ctx, *result.ChangeID, sub.row.ID)
		if err != nil {
			return nil, err
		}

		if earlier != nil {
			before, own = *earlier, false
		}
	}

	var texts []string

	after, said := current.oldDates(sub), make(map[date.Date]bool)

	for _, other := range sub.Ordered() {
		note := after.notes[other.ID]
		if note != "" && (note != before.notes[other.ID] || own && other == price) {
			texts = append(texts, note)
			said[sub.OldDateBefore(other).On] = true
		}
	}

	for _, on := range before.moved {
		again := slices.ContainsFunc(sub.Due(on), func(billing rules.Billing) bool {
			return billing.On == on
		})
		if again && !said[on] {
			texts = append(texts, current.dayText(on)+" is a billing date again.")
		}
	}

	if len(texts) == 0 {
		return nil, nil //nolint:nilnil // There is nothing to say.
	}

	return new(strings.Join(texts, " ")), nil
}

// oldDatesBefore returns the old billing dates of a subscription as they were
// before a change, or nil when something changed since.
func (current *state) oldDatesBefore(
	ctx context.Context, changeID, subscriptionID string,
) (*oldDates, error) {
	change, err := current.tx.Change(ctx, changeID)
	if err != nil {
		return nil, fmt.Errorf("read latest change: %w", err)
	}

	edits, err := current.unedited(change)
	if err != nil {
		return nil, nil //nolint:nilnil,nilerr // It can't be told any more.
	}

	stored, err := current.without(edits)
	if err != nil {
		return nil, err
	}

	earlier := *current
	earlier.build(stored)

	sub, err := earlier.find(subscriptionID)
	if err != nil {
		return nil, err
	}

	dates := earlier.oldDates(sub)

	return &dates, nil
}

// oldDateNote says whether the last date on the old billing day still counts,
// because only the owner knows whether it was charged.
func (current *state) oldDateNote(old *rules.OldDate, price *rules.Price) string {
	on, first := current.dayText(old.On), current.dayText(price.First)

	switch {
	case old.Moved:
		return on + " is no longer a billing date."
	case old.Recorded && !old.Paid:
		return "" // The owner said that nothing was taken.
	case old.On > current.today || old.Price.Kind != rules.Fixed && !old.Recorded:
		return on + " is still a billing date."
	case !old.Recorded:
		return on + " still counts as paid. Record 0 for it if it wasn't taken."
	case price.First <= current.today && price.Kind == rules.Fixed && !old.NewRecorded:
		return on + " is paid, and " + first + " counts as well. Record 0 for " + first +
			" if there was only one charge."
	default:
		return ""
	}
}

// ChangePrice adds a price from a day on. Earlier months keep the old one.
//
//nolint:gocyclo // Each check is one line.
func (svc *Service) ChangePrice(
	ctx context.Context, input *ChangePriceInput,
) (PriceOutput, error) {
	return write(ctx, svc, func(ctx context.Context, current *state) (PriceOutput, error) {
		sub, err := current.find(input.ID)
		if err != nil {
			return PriceOutput{}, err
		}

		if input.empty() && input.FirstChargeOn == nil {
			return PriceOutput{}, invalid("a price field or first_charge_on", "is needed")
		}

		if input.From != nil && input.FirstChargeOn != nil {
			return PriceOutput{}, invalid("from", "can't be combined with first_charge_on")
		}

		start := sub.NextBillingDate(current.today)

		for name, text := range map[string]*string{
			"from": input.From, "first_charge_on": input.FirstChargeOn,
		} {
			if text == nil {
				continue
			}

			start, err = parseDate(name, *text)
			if err != nil {
				return PriceOutput{}, err
			}

			err = checkYear(name, start, current.today)
			if err != nil {
				return PriceOutput{}, err
			}
		}

		before := current.oldDates(sub)

		var fieldErr error

		price, _, err := sub.ChangePrice(
			start, input.FirstChargeOn != nil, newID,
			func(price *rules.Price) { fieldErr = input.apply(price) },
		)

		if fieldErr != nil {
			return PriceOutput{}, fieldErr
		}

		if err != nil {
			return PriceOutput{}, refused(err)
		}

		if input.BillingDay != nil && price.Day != *input.BillingDay {
			return PriceOutput{}, invalid("billing_day", "only moves together with first_charge_on")
		}

		err = checkPrice(price)
		if err != nil {
			return PriceOutput{}, err
		}

		return current.savePrice(ctx, OpChangePrice, sub, price, before,
			priceText(price)+" from "+current.dayText(price.First))
	})
}

func (current *state) savePrice(
	ctx context.Context, op string, sub *subscription, price *rules.Price,
	before oldDates, text string,
) (PriceOutput, error) {
	result, err := current.commit(ctx, op, sub.row.Name+": "+text, sub.row.ID)
	if err != nil {
		return PriceOutput{}, err
	}

	note, err := current.newNote(ctx, sub, price, before, result)

	return PriceOutput{
		Changed:      result,
		Note:         note,
		Price:        sub.priceView(price),
		Subscription: current.view(sub),
	}, err
}

// UpdatePriceInput is the input of update_price.
type UpdatePriceInput struct {
	PriceFields

	PriceID       string  `json:"price_id"`
	FirstChargeOn *string `json:"first_charge_on,omitempty"`
}

// UpdatePrice corrects a price that was entered wrongly. The months that it
// covers recalculate.
func (svc *Service) UpdatePrice(
	ctx context.Context, input *UpdatePriceInput,
) (PriceOutput, error) {
	return write(ctx, svc, func(ctx context.Context, current *state) (PriceOutput, error) {
		sub, price, err := current.findPrice(input.PriceID)
		if err != nil {
			return PriceOutput{}, err
		}

		first, err := parseOptionalDate("first_charge_on", input.FirstChargeOn)
		if err != nil {
			return PriceOutput{}, err
		}

		if input.empty() && first == nil {
			return PriceOutput{}, invalid("a price field or first_charge_on", "is needed")
		}

		before := current.oldDates(sub)
		corrected := *price

		err = input.apply(&corrected)
		if err != nil {
			return PriceOutput{}, err
		}

		if first != nil {
			err = checkYear("first_charge_on", *first, current.today)
			if err != nil {
				return PriceOutput{}, err
			}

			err = sub.MovePrice(price, *first)
			if err != nil {
				return PriceOutput{}, refused(err)
			}

			corrected.First = *first
			if input.BillingDay == nil {
				corrected.Day = 0
			}
		}

		if input.BillingDay == nil {
			corrected.FixDay()
		}

		err = checkPrice(&corrected)
		if err != nil {
			return PriceOutput{}, err
		}

		*price = corrected

		sub.Touch()

		return current.savePrice(ctx, OpUpdatePrice, sub, price, before,
			"corrected to "+priceText(price)+" from "+current.dayText(price.First))
	})
}

// PriceIDInput names a price.
type PriceIDInput struct {
	PriceID string `json:"price_id"`
}

// RemovePrice deletes a price that never applied.
func (svc *Service) RemovePrice(ctx context.Context, input *PriceIDInput) (PriceOutput, error) {
	return write(ctx, svc, func(ctx context.Context, current *state) (PriceOutput, error) {
		sub, price, err := current.findPrice(input.PriceID)
		if err != nil {
			return PriceOutput{}, err
		}

		view, before := sub.priceView(price), current.oldDates(sub)

		err = sub.RemovePrice(price)
		if err != nil {
			return PriceOutput{}, refused(err)
		}

		result, err := current.commit(ctx, OpRemovePrice,
			sub.row.Name+": "+amountText(price)+" from "+current.dayText(price.First)+" removed",
			sub.row.ID)
		if err != nil {
			return PriceOutput{}, err
		}

		note, err := current.newNote(ctx, sub, price, before, result)

		return PriceOutput{
			Changed:      result,
			Note:         note,
			Price:        view,
			Subscription: current.view(sub),
		}, err
	})
}
