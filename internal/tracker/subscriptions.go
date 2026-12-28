//nolint:tagliatelle,govet // Wire names are snake_case and fields stay in the order of docs/API.md.
package tracker

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/money"
	"github.com/zekihan/subscription-tracker/internal/rules"
	"github.com/zekihan/subscription-tracker/internal/store"
)

// Names of the operations, which are also those of the MCP tools.
const (
	OpAddSubscription    = "add_subscription"
	OpUpdateSubscription = "update_subscription"
	OpRemoveSubscription = "remove_subscription"
	OpEndSubscription    = "end_subscription"
	OpResumeSubscription = "resume_subscription"
)

// AddInput is the input of add_subscription.
type AddInput struct {
	Details

	Name           string       `json:"name"`
	Kind           string       `json:"kind,omitempty"`
	Amount         *AmountInput `json:"amount,omitempty"`
	Currency       string       `json:"currency,omitempty"`
	IntervalUnit   string       `json:"interval_unit"`
	IntervalCount  *int         `json:"interval_count,omitempty"`
	FirstChargeOn  string       `json:"first_charge_on"`
	BillingDay     *int         `json:"billing_day,omitempty"`
	TrialStartedOn *string      `json:"trial_started_on,omitempty"`
	EndsOn         *string      `json:"ends_on,omitempty"`
	AllowSimilar   bool         `json:"allow_similar,omitempty"`
}

// Results of add_subscription.
const (
	Added        = "added"
	AlreadyThere = "already_there"
	SimilarFound = "similar"
)

// AddOutput is the new subscription, the same one that was there already, or
// similar ones that the owner has to be asked about.
type AddOutput struct {
	Changed

	Result       string         `json:"result"`
	Subscription *Subscription  `json:"subscription"`
	Similar      []Subscription `json:"similar"`
}

// AddSubscription adds a subscription, unless it is there already or has a
// similar name.
func (svc *Service) AddSubscription(ctx context.Context, input *AddInput) (AddOutput, error) {
	return write(ctx, svc, func(ctx context.Context, current *state) (AddOutput, error) {
		sub, err := current.newInput(input)
		if err != nil {
			return AddOutput{}, err
		}

		output := AddOutput{
			Changed: Changed{ChangeID: nil, Changed: false}, Result: AlreadyThere,
			Subscription: nil, Similar: []Subscription{},
		}

		if there := current.sameSubscription(sub); there != nil {
			view := current.view(there)
			output.Subscription = &view
			output.Changed, err = current.unchanged(ctx, callerOf(ctx), OpAddSubscription)

			return output, err
		}

		if !input.AllowSimilar {
			output.Similar = current.similar(
				append([]string{sub.row.Name}, sub.row.StatementNames...),
			)
			if len(output.Similar) > 0 {
				output.Result = SimilarFound

				return output, nil
			}
		}

		current.subs = append(current.subs, sub)
		output.Result = Added
		output.Changed, err = current.commit(
			ctx, OpAddSubscription, sub.row.Name+": added", sub.row.ID,
		)
		view := current.view(sub)
		output.Subscription = &view

		return output, err
	})
}

func (current *state) newInput(input *AddInput) (*subscription, error) {
	name, err := cleanName("name", input.Name, maxName)
	if err != nil {
		return nil, err
	}

	found := input.wrongNames()

	err = found.refusal()
	if err != nil {
		return nil, err
	}

	sub := current.newSubscription(&store.Subscription{
		Seats: nil, PaidWith: nil, NoticeDays: nil, ID: newID(), Name: name, Account: "", Notes: "",
		StatementNames: nil, Tags: nil, Members: nil, EndDates: nil, CreatedAt: current.stamp,
	})

	err = current.applyDetails(sub, &input.Details)
	if err != nil {
		return nil, err
	}

	price, err := current.firstPrice(input)
	if err != nil {
		return nil, err
	}

	sub.Prices = []*rules.Price{price}

	trial, err := parseOptionalDate("trial_started_on", input.TrialStartedOn)
	if err != nil {
		return nil, err
	}

	if trial != nil {
		if *trial >= price.First {
			return nil, invalid("trial_started_on", "must be before first_charge_on")
		}

		free := *price
		free.ID, free.Kind, free.First, free.Day = newID(), rules.Fixed, *trial, 0
		free.Amount = new(int64)
		free.FixDay()
		sub.Prices = []*rules.Price{&free, price}
	}

	ends, err := parseOptionalDate("ends_on", input.EndsOn)
	if err != nil || ends == nil {
		return sub, err
	}

	err = checkYear("ends_on", *ends, current.today)
	if err != nil {
		return nil, err
	}

	_, err = sub.End(current.today, ends)
	if err != nil {
		return nil, invalid("ends_on", err.Error())
	}

	return sub, nil
}

func (current *state) firstPrice(input *AddInput) (*rules.Price, error) {
	first, err := parseDate("first_charge_on", input.FirstChargeOn)
	if err != nil {
		return nil, err
	}

	err = checkYear("first_charge_on", first, current.today)
	if err != nil {
		return nil, err
	}

	fields := PriceFields{
		Kind:          nil,
		Amount:        none[AmountInput](),
		Currency:      nil,
		IntervalUnit:  &input.IntervalUnit,
		IntervalCount: input.IntervalCount,
		BillingDay:    input.BillingDay,
	}
	if input.Kind != "" {
		fields.Kind = &input.Kind
	}

	if input.Amount != nil {
		fields.Amount = some(*input.Amount)
	}

	if input.Currency != "" {
		fields.Currency = &input.Currency
	}

	price := &rules.Price{
		ID: newID(), Kind: rules.Fixed, Currency: money.Home, Unit: "", Amount: nil, Count: 1,
		Day: 0, First: first, Resumes: false,
	}

	err = fields.apply(price)
	if err != nil {
		return nil, err
	}

	if input.BillingDay == nil {
		price.FixDay()
	}

	return price, checkPrice(price)
}

// sameSubscription returns one with the same name, account, price and first
// charge date, as left by a call whose answer was lost.
func (current *state) sameSubscription(sub *subscription) *subscription {
	price := sub.Prices[len(sub.Prices)-1]
	name := normalizeName(sub.row.Name)

	for _, there := range current.subs {
		if normalizeName(there.row.Name) == name && there.row.Account == sub.row.Account &&
			slices.ContainsFunc(there.Prices, func(other *rules.Price) bool {
				return other.First == price.First && other.SameTerms(price)
			}) {
			return there
		}
	}

	return nil
}

// UpdateInput is the input of update_subscription.
type UpdateInput struct {
	Details

	ID                   string           `json:"id"`
	Name                 Optional[string] `json:"name,omitzero"`
	AddTags              []string         `json:"add_tags,omitempty"`
	RemoveTags           []string         `json:"remove_tags,omitempty"`
	AddMembers           []string         `json:"add_members,omitempty"`
	RemoveMembers        []string         `json:"remove_members,omitempty"`
	AddStatementNames    []string         `json:"add_statement_names,omitempty"`
	RemoveStatementNames []string         `json:"remove_statement_names,omitempty"`
}

// ChangeOutput is a subscription after a change.
type ChangeOutput struct {
	Changed

	Subscription Subscription `json:"subscription"`
}

// UpdateSubscription changes what was recorded about a subscription.
func (svc *Service) UpdateSubscription(
	ctx context.Context, input *UpdateInput,
) (ChangeOutput, error) {
	return write(ctx, svc, func(ctx context.Context, current *state) (ChangeOutput, error) {
		sub, err := current.find(input.ID)
		if err != nil {
			return ChangeOutput{}, err
		}

		before := sub.row

		if input.Name.Set {
			sub.row.Name, err = cleanName("name", input.Name.Value, maxName)
			if err != nil {
				return ChangeOutput{}, err
			}
		}

		err = input.checkNames()
		if err != nil {
			return ChangeOutput{}, err
		}

		details := input.Details
		details.Tags = edited(details.Tags, before.Tags, input.AddTags, input.RemoveTags)
		details.Members = edited(
			details.Members, before.Members, input.AddMembers, input.RemoveMembers,
		)
		details.StatementNames = edited(
			details.StatementNames, before.StatementNames,
			input.AddStatementNames, input.RemoveStatementNames,
		)

		err = current.applyDetails(sub, &details)
		if err != nil {
			return ChangeOutput{}, err
		}

		sub.Touch()

		result, err := current.commit(
			ctx, OpUpdateSubscription, current.updateText(&before, &sub.row), sub.row.ID,
		)

		return ChangeOutput{Changed: result, Subscription: current.view(sub)}, err
	})
}

func (input *UpdateInput) checkNames() error {
	found := input.wrongNames()
	found.names("add_tags", input.AddTags)
	found.names("add_members", input.AddMembers)
	found.names("add_statement_names", input.AddStatementNames)

	return found.refusal()
}

func (details *Details) wrongNames() problems {
	var found problems

	found.names("tags", details.Tags.Value)
	found.names("members", details.Members.Value)
	found.names("statement_names", details.StatementNames.Value)

	return found
}

// edited returns a list with names added and removed.
func edited(set Optional[[]string], before, add, remove []string) Optional[[]string] {
	if len(add) == 0 && len(remove) == 0 {
		return set
	}

	names := slices.Clone(before)
	if set.Set {
		names = slices.Clone(set.Value)
	}

	names = append(names, add...)

	return some(
		slices.DeleteFunc(names, func(name string) bool { return containsName(remove, name) }),
	)
}

func (current *state) updateText(before, after *store.Subscription) string {
	var parts []string

	if before.Name != after.Name {
		parts = append(parts, "renamed from "+before.Name)
	}

	for _, tag := range after.Tags {
		if !slices.Contains(before.Tags, tag) {
			parts = append(parts, "tag "+tag+" added")
		}
	}

	for _, tag := range before.Tags {
		if !slices.Contains(after.Tags, tag) {
			parts = append(parts, "tag "+tag+" removed")
		}
	}

	if !slices.Equal(before.Members, after.Members) {
		parts = append(parts, "used by "+joined(after.Members))
	}

	if !samePointer(before.Seats, after.Seats) {
		parts = append(parts, seatsText(after.Seats))
	}

	if !samePointer(before.PaidWith, after.PaidWith) {
		if method := current.method(after.PaidWith); method != nil {
			parts = append(parts, "paid with "+methodLabel(method))
		} else {
			parts = append(parts, "no payment method")
		}
	}

	if !samePointer(before.NoticeDays, after.NoticeDays) {
		parts = append(parts, noticeText(after.NoticeDays))
	}

	if before.Account != after.Account {
		parts = append(parts, "account changed")
	}

	if before.Notes != after.Notes {
		parts = append(parts, "notes changed")
	}

	if !slices.Equal(before.StatementNames, after.StatementNames) {
		parts = append(parts, "statement names changed")
	}

	return after.Name + ": " + strings.Join(parts, ", ")
}

func samePointer[T comparable](left, right *T) bool {
	return left == right || left != nil && right != nil && *left == *right
}

func seatsText(seats *int) string {
	if seats == nil {
		return "no seats"
	}

	return counted(*seats, "seat", "seats")
}

func noticeText(days *int) string {
	switch {
	case days == nil:
		return "no notice"
	case *days == 1:
		return "1 day's notice"
	default:
		return fmt.Sprintf("%d days' notice", *days)
	}
}

// IDInput names one record.
type IDInput struct {
	ID string `json:"id"`
}

// RemoveOutput names what was removed.
type RemoveOutput struct {
	Changed

	Removed Named `json:"removed"`
}

// RemoveSubscription deletes a subscription with its prices and charges.
func (svc *Service) RemoveSubscription(ctx context.Context, input *IDInput) (RemoveOutput, error) {
	return write(ctx, svc, func(ctx context.Context, current *state) (RemoveOutput, error) {
		sub, err := current.find(input.ID)
		if err != nil {
			return RemoveOutput{}, err
		}

		current.subs = slices.DeleteFunc(current.subs, func(other *subscription) bool {
			return other == sub
		})

		result, err := current.commit(
			ctx, OpRemoveSubscription, sub.row.Name+": removed", sub.row.ID,
		)

		return RemoveOutput{Changed: result, Removed: sub.named()}, err
	})
}

// EndInput is the input of end_subscription.
type EndInput struct {
	ID     string  `json:"id"`
	EndsOn *string `json:"ends_on,omitempty"`
}

// EndOutput names the end date and every charge that still comes before it.
type EndOutput struct {
	Changed

	// Note says what was recorded before and is no longer so.
	Note         *string      `json:"note"`
	EndsOn       date.Date    `json:"ends_on"`
	StillCharged []Coming     `json:"still_charged"`
	Subscription Subscription `json:"subscription"`
}

// EndSubscription sets the end date.
func (svc *Service) EndSubscription(ctx context.Context, input *EndInput) (EndOutput, error) {
	return write(ctx, svc, func(ctx context.Context, current *state) (EndOutput, error) {
		sub, err := current.find(input.ID)
		if err != nil {
			return EndOutput{}, err
		}

		ends, err := parseOptionalDate("ends_on", input.EndsOn)
		if err != nil {
			return EndOutput{}, err
		}

		if ends != nil {
			err = checkYear("ends_on", *ends, current.today)
			if err != nil {
				return EndOutput{}, err
			}
		}

		output := EndOutput{
			Changed:      noChange(),
			Note:         nil,
			EndsOn:       0,
			StillCharged: []Coming{},
			Subscription: noView(),
		}

		if view := current.view(sub); ends == nil &&
			view.Status == rules.StatusEnded && view.EndsOn != nil {
			output.EndsOn = *view.EndsOn
		} else {
			output.EndsOn, err = sub.End(current.today, ends)
			if err != nil {
				return EndOutput{}, invalid("ends_on", err.Error())
			}
		}

		for _, billing := range sub.Open(current.today) {
			if billing.On < output.EndsOn && !billing.Price.Free() {
				output.StillCharged = append(output.StillCharged,
					sub.coming(billing.On, billing.Price, sub.Expected(billing.Price)))
			}
		}

		text := "ends on "
		if output.EndsOn <= current.today {
			text = "ended on "
		}

		before := current.before

		output.Changed, err = current.commit(ctx, OpEndSubscription,
			sub.row.Name+": "+text+current.dayText(output.EndsOn), sub.row.ID)
		if err != nil {
			return EndOutput{}, err
		}

		output.Subscription = current.view(sub)
		output.Note, err = current.periodNote(ctx, OpEndSubscription, sub, before, output.Changed)

		return output, err
	})
}

// ResumeInput is the input of resume_subscription.
type ResumeInput struct {
	PriceFields

	ID            string  `json:"id"`
	FirstChargeOn *string `json:"first_charge_on,omitempty"`
}

// ResumeOutput is a subscription that goes on.
type ResumeOutput struct {
	Changed

	// Note says what was recorded before and is gone, or applies again.
	Note         *string      `json:"note"`
	Subscription Subscription `json:"subscription"`
}

// ResumeSubscription removes the end date, or starts a new price after a
// pause.
func (svc *Service) ResumeSubscription(
	ctx context.Context, input *ResumeInput,
) (ResumeOutput, error) {
	return write(ctx, svc, func(ctx context.Context, current *state) (ResumeOutput, error) {
		sub, err := current.find(input.ID)
		if err != nil {
			return ResumeOutput{}, err
		}

		on := current.today

		if input.FirstChargeOn != nil {
			on, err = parseDate("first_charge_on", *input.FirstChargeOn)
			if err != nil {
				return ResumeOutput{}, err
			}

			err = checkYear("first_charge_on", on, current.today)
			if err != nil {
				return ResumeOutput{}, err
			}
		}

		again := sub.ResumesOn(on)

		price, err := input.resume(sub, on, current.today, again)
		if err != nil {
			return ResumeOutput{}, err
		}

		text := "resumed"

		switch {
		case price != nil:
			err = checkPrice(price)
			if err != nil {
				return ResumeOutput{}, err
			}

			text = "resumes on "
			if price.First <= current.today {
				text = "resumed on "
			}

			text += current.dayText(price.First) + ", " + priceText(price)
		case !input.empty() && !again:
			return ResumeOutput{}, conflict(
				"the plan goes on without a new price, so use change_price for another one",
			)
		}

		before := current.before

		result, err := current.commit(
			ctx, OpResumeSubscription, sub.row.Name+": "+text, sub.row.ID,
		)
		if err != nil {
			return ResumeOutput{}, err
		}

		note, err := current.periodNote(ctx, OpResumeSubscription, sub, before, result)

		return ResumeOutput{Changed: result, Note: note, Subscription: current.view(sub)}, err
	})
}

func (input *ResumeInput) resume(
	sub *subscription,
	on, today date.Date,
	again bool,
) (*rules.Price, error) {
	// Naming a day on which it already started again is the same request, also
	// after it has ended once more. Without a day it takes that end back.
	if again && input.FirstChargeOn != nil {
		return nil, nil //nolint:nilnil // Nothing changes.
	}

	var fieldErr error

	price, err := sub.Resume(
		on,
		today,
		newID,
		func(price *rules.Price) { fieldErr = input.apply(price) },
	)

	if fieldErr != nil {
		return nil, fieldErr
	}

	return price, refused(err)
}
