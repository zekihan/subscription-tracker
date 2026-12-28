//nolint:tagliatelle,govet // Wire names are snake_case and fields stay in the order of docs/API.md.
package tracker

import (
	"context"
	"slices"
	"strings"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/store"
)

// Names of the operations on payment methods.
const (
	OpSavePaymentMethod   = "save_payment_method"
	OpMoveSubscriptions   = "move_subscriptions"
	OpRemovePaymentMethod = "remove_payment_method"
)

// SaveMethodInput is the input of save_payment_method.
type SaveMethodInput struct {
	ID         string           `json:"id,omitempty"`
	Name       string           `json:"name,omitempty"`
	LastDigits Optional[string] `json:"last_digits,omitzero"`
	Expires    Optional[string] `json:"expires,omitzero"`
}

// MethodOutput is a payment method after a change.
type MethodOutput struct {
	Changed

	PaymentMethod PaymentMethod `json:"payment_method"`
}

// SavePaymentMethod adds a payment method, or changes the one with an ID.
func (svc *Service) SavePaymentMethod(
	ctx context.Context, input *SaveMethodInput,
) (MethodOutput, error) {
	return write(ctx, svc, func(ctx context.Context, current *state) (MethodOutput, error) {
		method := &store.PaymentMethod{LastDigits: nil, Expires: nil, ID: newID(), Name: ""}
		text := "added"

		if input.ID != "" {
			method = current.method(&input.ID)
			text = "changed"

			if method == nil {
				return MethodOutput{}, notFound("payment method")
			}
		}

		err := applyMethod(method, input)
		if err != nil {
			return MethodOutput{}, err
		}

		same := slices.IndexFunc(current.methods, func(other store.PaymentMethod) bool {
			return other.ID != method.ID && normalizeName(other.Name) == normalizeName(method.Name)
		})

		if same >= 0 {
			there := current.methods[same]
			if input.ID != "" || !samePointer(there.LastDigits, method.LastDigits) ||
				!samePointer(there.Expires, method.Expires) {
				return MethodOutput{}, conflict(
					"there is a payment method with this name; pass its id to change it",
				)
			}

			method = &there
		} else if input.ID == "" {
			current.methods = append(current.methods, *method)
		}

		result, err := current.commit(ctx, OpSavePaymentMethod, methodLabel(method)+": "+text)

		return MethodOutput{Changed: result, PaymentMethod: *methodView(method)}, err
	})
}

func applyMethod(method *store.PaymentMethod, input *SaveMethodInput) error {
	if input.Name != "" || input.ID == "" {
		name, err := cleanName("name", input.Name, maxMethod)
		if err != nil {
			return err
		}

		if longNumber(name) {
			return invalid(
				"name",
				"must not contain a card number; only its last four digits are kept",
			)
		}

		method.Name = name
	}

	if input.LastDigits.Set {
		method.LastDigits = input.LastDigits.pointer()

		if digits := method.LastDigits; digits != nil && (len(*digits) != 4 ||
			strings.ContainsFunc(*digits, func(char rune) bool { return char < '0' || char > '9' })) {
			return invalid("last_digits", "must be the last four digits of the card")
		}
	}

	if input.Expires.Set {
		method.Expires = nil

		if text := input.Expires.pointer(); text != nil {
			month, err := date.ParseMonth(*text)
			if err != nil {
				return invalid("expires", err.Error())
			}

			method.Expires = &month
		}
	}

	return nil
}

// MoveInput is the input of move_subscriptions.
type MoveInput struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// MoveOutput names what was moved.
type MoveOutput struct {
	Changed

	Moved         []Named       `json:"moved"`
	PaymentMethod PaymentMethod `json:"payment_method"`
}

// MoveSubscriptions moves every current subscription from one payment method
// to another. Ended ones keep the old one.
func (svc *Service) MoveSubscriptions(ctx context.Context, input *MoveInput) (MoveOutput, error) {
	return write(ctx, svc, func(ctx context.Context, current *state) (MoveOutput, error) {
		from, err := current.findMethod(input.From)
		if err != nil {
			return MoveOutput{}, err
		}

		into, err := current.findMethod(input.To)
		if err != nil {
			return MoveOutput{}, err
		}

		if from.ID == into.ID {
			return MoveOutput{}, invalid("to", "must be another payment method")
		}

		output := MoveOutput{
			Changed:       noChange(),
			Moved:         []Named{},
			PaymentMethod: *methodView(into),
		}

		var ids []string

		for _, sub := range current.subs {
			if sub.row.PaidWith == nil || *sub.row.PaidWith != from.ID || sub.Ended(current.today) {
				continue
			}

			sub.row.PaidWith = &into.ID
			output.Moved = append(output.Moved, sub.named())
			ids = append(ids, sub.row.ID)
		}

		if len(ids) == 0 {
			output.Changed, err = current.movedBefore(ctx)

			return output, err
		}

		output.Changed, err = current.commit(ctx, OpMoveSubscriptions,
			methodLabel(from)+": "+counted(len(ids), "subscription", "subscriptions")+
				" moved to "+methodLabel(into), ids...)

		return output, err
	})
}

// movedBefore names the move that a repeated call already made.
func (current *state) movedBefore(ctx context.Context) (Changed, error) {
	actor := callerOf(ctx).Actor

	latest, err := current.tx.LatestChange(ctx, actor)
	if err != nil || latest == nil {
		return Changed{
			ChangeID: nil,
			Changed:  false,
		}, err //nolint:wrapcheck // write adds the context.
	}

	return current.unchanged(ctx, actor, OpMoveSubscriptions, latest.SubscriptionIDs)
}

// RemoveMethodOutput names the removed payment method and what it paid for.
type RemoveMethodOutput struct {
	Changed

	Removed       PaymentMethod `json:"removed"`
	Subscriptions []Named       `json:"subscriptions"`
}

// RemovePaymentMethod deletes a payment method and leaves its subscriptions
// without one.
func (svc *Service) RemovePaymentMethod(
	ctx context.Context, input *IDInput,
) (RemoveMethodOutput, error) {
	return write(ctx, svc, func(ctx context.Context, current *state) (RemoveMethodOutput, error) {
		method := current.method(&input.ID)
		if method == nil {
			return RemoveMethodOutput{}, notFound("payment method")
		}

		output := RemoveMethodOutput{
			Changed: noChange(), Removed: *methodView(method), Subscriptions: []Named{},
		}
		text := methodLabel(method) + ": removed"

		var ids []string

		for _, sub := range current.subs {
			if sub.row.PaidWith != nil && *sub.row.PaidWith == input.ID {
				sub.row.PaidWith = nil
				output.Subscriptions = append(output.Subscriptions, sub.named())
				ids = append(ids, sub.row.ID)
			}
		}

		current.methods = slices.DeleteFunc(current.methods, func(other store.PaymentMethod) bool {
			return other.ID == input.ID
		})

		var err error

		output.Changed, err = current.commit(ctx, OpRemovePaymentMethod, text, ids...)

		return output, err
	})
}
