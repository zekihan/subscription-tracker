//nolint:tagliatelle,govet // Wire names are snake_case and fields stay in the order of docs/API.md.
package tracker

import (
	"context"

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

// oldDateNote says whether the last date on the old billing day still counts,
// because only the owner knows whether it was charged.
func (current *state) oldDateNote(sub *subscription, price *rules.Price) *string {
	old := sub.OldDateBefore(price)
	if old == nil {
		return nil
	}

	on, first := current.dayText(old.On), current.dayText(price.First)

	switch {
	case old.Moved:
		return new(on + " is no longer a billing date.")
	case old.On > current.today || old.Price.Kind != rules.Fixed && !old.Paid:
		return new(on + " is still a billing date.")
	case !old.Paid:
		return new(on + " still counts as paid. Record 0 for it if it wasn't taken.")
	case price.First <= current.today && price.Kind == rules.Fixed && !old.NewPaid:
		return new(on + " is paid, and " + first + " counts as well. Record 0 for " + first +
			" if there was only one charge.")
	default:
		return nil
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

		return current.savePrice(ctx, OpChangePrice, sub, price,
			priceText(price)+" from "+current.dayText(price.First))
	})
}

func (current *state) savePrice(
	ctx context.Context, op string, sub *subscription, price *rules.Price, text string,
) (PriceOutput, error) {
	result, err := current.commit(ctx, op, sub.row.Name+": "+text, sub.row.ID)

	return PriceOutput{
		Changed: result, Note: current.oldDateNote(sub, price), Price: sub.priceView(price),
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

		return current.savePrice(ctx, OpUpdatePrice, sub, price,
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

		view := sub.priceView(price)

		err = sub.RemovePrice(price)
		if err != nil {
			return PriceOutput{}, refused(err)
		}

		result, err := current.commit(ctx, OpRemovePrice,
			sub.row.Name+": "+amountText(price)+" from "+current.dayText(price.First)+" removed",
			sub.row.ID)

		return PriceOutput{
			Changed: result, Note: nil, Price: view, Subscription: current.view(sub),
		}, err
	})
}
