//nolint:tagliatelle,govet // Wire names are snake_case and fields stay in the order of docs/API.md.
package tracker

import (
	"context"
	"strings"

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

// oldDateNotes has a note for each price that starts on another billing day
// than the one before it.
func (current *state) oldDateNotes(sub *subscription) map[string]string {
	notes := make(map[string]string)

	for _, price := range sub.Prices {
		if note := current.oldDateNote(sub, price); note != "" {
			notes[price.ID] = note
		}
	}

	return notes
}

// newNote returns what a change made different about old billing dates, before
// the price itself and before the one that follows it.
func (current *state) newNote(
	sub *subscription, price *rules.Price, before map[string]string, changed bool,
) *string {
	var texts []string

	after := current.oldDateNotes(sub)
	for _, other := range sub.Ordered() {
		// A repeated request gets the note of the price again.
		if note := after[other.ID]; note != "" &&
			(note != before[other.ID] || !changed && other == price) {
			texts = append(texts, note)
		}
	}

	if len(texts) == 0 {
		return nil
	}

	return new(strings.Join(texts, " "))
}

// oldDateNote says whether the last date on the old billing day still counts,
// because only the owner knows whether it was charged.
func (current *state) oldDateNote(sub *subscription, price *rules.Price) string {
	old := sub.OldDateBefore(price)
	if old == nil {
		return ""
	}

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

		before := current.oldDateNotes(sub)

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
	before map[string]string, text string,
) (PriceOutput, error) {
	result, err := current.commit(ctx, op, sub.row.Name+": "+text, sub.row.ID)

	return PriceOutput{
		Changed:      result,
		Note:         current.newNote(sub, price, before, result.Changed),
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

		before := current.oldDateNotes(sub)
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

		view, before := sub.priceView(price), current.oldDateNotes(sub)

		err = sub.RemovePrice(price)
		if err != nil {
			return PriceOutput{}, refused(err)
		}

		result, err := current.commit(ctx, OpRemovePrice,
			sub.row.Name+": "+amountText(price)+" from "+current.dayText(price.First)+" removed",
			sub.row.ID)

		return PriceOutput{
			Changed:      result,
			Note:         current.newNote(sub, price, before, true),
			Price:        view,
			Subscription: current.view(sub),
		}, err
	})
}
