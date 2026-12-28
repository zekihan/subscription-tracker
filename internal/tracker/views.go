package tracker

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/money"
	"github.com/zekihan/subscription-tracker/internal/rules"
	"github.com/zekihan/subscription-tracker/internal/store"
)

// noView is filled in once the change is saved.
func noView() Subscription {
	return Subscription{} //nolint:exhaustruct_v5 // Nothing yet.
}

func home(minor int64) Money { return moneyOf(minor, money.Home) }

func methodView(method *store.PaymentMethod) *PaymentMethod {
	if method == nil {
		return nil
	}

	return &PaymentMethod{
		ID: method.ID, Name: method.Name, LastDigits: method.LastDigits, Expires: method.Expires,
		Label: methodLabel(method),
	}
}

func (sub *subscription) named() Named { return Named{ID: sub.row.ID, Name: sub.row.Name} }

func (sub *subscription) priceView(price *rules.Price) Price {
	until, _ := sub.Stop(price)
	view := Price{
		ID: price.ID, FirstChargeOn: price.First, Until: until, Kind: price.Kind,
		Amount: optionalMoney(price.Amount, price.Currency), Currency: price.Currency,
		IntervalUnit: price.Unit, IntervalCount: price.Count, Every: every(price), BillingDay: nil,
		StartsPeriod: price.Resumes || price == sub.Ordered()[0], Applies: sub.Applies(price),
	}

	if price.Day > 0 {
		view.BillingDay = &price.Day
	}

	return view
}

func (current *state) view(sub *subscription) Subscription {
	price := sub.CurrentPrice(current.today)
	view := Subscription{
		ID: sub.row.ID, Name: sub.row.Name, Status: sub.Status(current.today),
		Price: sub.priceView(price), Expected: optionalMoney(sub.Expected(price), price.Currency),
		EstimatedMonthly: nil, Unknown: nil, NextCharge: nil,
		EndsOn: sub.EndDate(current.today), CancelBy: nil, CancelAvoids: nil,
		StatementNames: notNil(sub.row.StatementNames), Tags: notNil(sub.row.Tags),
		Members: notNil(sub.row.Members), Seats: sub.row.Seats,
		PaidWith: methodView(current.method(sub.row.PaidWith)), Account: sub.row.Account,
		NoticeDays: sub.row.NoticeDays,
	}
	view.CancelBy, view.CancelAvoids = sub.CancelBy(current.today)

	estimate := sub.MonthlyEstimate(current.today)
	view.EstimatedMonthly = optionalMoney(estimate, money.Home)

	if estimate == nil {
		reason := UnknownRate
		if view.Expected == nil {
			reason = UnknownAmount
		}

		view.Unknown = &reason
	}

	if view.EndsOn == nil && view.Status == rules.StatusEnded {
		for _, end := range sub.EndDates {
			if end <= current.today {
				view.EndsOn = &end
			}
		}
	}

	for _, billing := range sub.Open(current.today) {
		if billing.Price.Free() {
			continue
		}

		next := sub.coming(billing.On, billing.Price, sub.Expected(billing.Price))
		view.NextCharge = &next

		break
	}

	return view
}

func (sub *subscription) coming(on date.Date, price *rules.Price, amount *int64) Coming {
	line := Coming{
		Date: on, Amount: optionalMoney(amount, price.Currency), Cost: nil,
		Estimated: price.Kind == rules.Variable,
	}
	if amount != nil {
		line.Cost = optionalMoney(sub.AtLatestRate(*amount, price.Currency), money.Home)
	}

	return line
}

func (current *state) detail(sub *subscription) SubscriptionDetail {
	detail := SubscriptionDetail{
		Subscription: current.view(sub), Notes: sub.row.Notes,
		EndDates: slices.Clone(sub.EndDates), Prices: []Price{}, Charges: []Charge{},
		Missing: []Missing{}, Removed: []Record{},
	}
	if detail.EndDates == nil {
		detail.EndDates = []date.Date{}
	}

	for _, price := range slices.Backward(sub.Ordered()) {
		detail.Prices = append(detail.Prices, sub.priceView(price))
	}

	rows, missing := sub.Timeline(current.today)
	for _, row := range rows {
		detail.Charges = append(detail.Charges, current.rowView(sub, row))
	}

	for _, waiting := range sub.Waiting() {
		detail.Charges = append(detail.Charges, current.waitingView(sub, waiting))
	}

	slices.SortStableFunc(detail.Charges, func(left, right Charge) int {
		return cmp.Compare(right.Date, left.Date)
	})

	for _, billing := range missing {
		detail.Missing = append(detail.Missing, sub.missingView(billing))
	}

	for _, record := range slices.Backward(sub.Charges) {
		if record.Removed() {
			detail.Removed = append(detail.Removed, recordView(record))
		}
	}

	return detail
}

func recordView(record *rules.Record) Record {
	view := Record{
		ID: record.ID, Source: record.Source, Kind: record.Kind, Date: record.On,
		Amount: moneyOf(record.Amount, record.Currency), Original: nil,
		BillingDate: record.BillingDate, Decision: nil, KeepPrice: record.KeepPrice,
		RecordedAt: timestamp(record.RecordedAt), RemovedAt: nil, Note: record.Note,
	}
	if record.Original != nil {
		view.Original = optionalMoney(&record.Original.Minor, record.Original.Currency)
	}

	if record.Accepted {
		answer := rules.AnswerAdd
		if record.PairWith != "" {
			answer = rules.AnswerPair
		}

		view.Decision = &answer
	}

	if record.Removed() {
		removed := timestamp(record.RemovedAt)
		view.RemovedAt = &removed
	}

	return view
}

func (current *state) rowView(sub *subscription, row rules.Row) Charge {
	if row.Charge != nil {
		return current.chargeView(sub, row.Charge)
	}

	return Charge{
		State: StateAssumed, Kind: rules.Regular, Date: row.On, BillingDate: &row.On,
		Amount:  moneyOf(*row.Price.Amount, row.Price.Currency),
		Cost:    optionalMoney(row.Cost, money.Home),
		Repeats: []Record{}, Receipt: nil, Statement: nil, Waiting: nil,
	}
}

func (current *state) chargeView(sub *subscription, charge *rules.Charge) Charge {
	amount := charge.AmountOf()
	view := Charge{
		State: StateCounted, Kind: charge.Kind(), Date: charge.On(),
		BillingDate: sub.BillingDate(charge), Amount: moneyOf(amount.Minor, amount.Currency),
		Cost: optionalMoney(sub.Cost(charge), money.Home), Receipt: nil, Statement: nil,
		Repeats: []Record{}, Waiting: nil,
	}

	if charge.Receipt != nil {
		record := recordView(charge.Receipt)
		view.Receipt = &record
	}

	if charge.Line != nil {
		record := recordView(charge.Line)
		view.Statement = &record
	}

	for _, repeat := range charge.Repeats {
		view.Repeats = append(view.Repeats, recordView(repeat))
	}

	return view
}

func (current *state) waitingView(sub *subscription, waiting *rules.Waiting) Charge {
	view := current.chargeView(sub, waiting.Charge)
	view.State = StateWaiting
	view.Waiting = current.waitingFor(waiting)

	return view
}

func (current *state) waitingFor(waiting *rules.Waiting) *Waiting {
	mine := waiting.Records()
	view := &Waiting{
		ChargeID: mine[0].ID, Reason: waiting.Reason, Text: "", Others: []Other{},
		Answers: []string{},
	}
	texts := make([]string, 0, len(waiting.Hits))

	for _, hit := range waiting.Hits {
		other := Other{ID: hit.Records()[0].ID, Text: current.chargeText(hit), CanPair: false}

		for _, record := range hit.Records() {
			if len(mine) == 1 && record.Source != mine[0].Source && !hit.Decided() {
				other.ID, other.CanPair = record.ID, true
			}
		}

		view.Others = append(view.Others, other)
		texts = append(texts, other.Text)
	}

	if slices.ContainsFunc(view.Others, func(other Other) bool { return other.CanPair }) {
		view.Answers = append(view.Answers, rules.AnswerPair)
	}

	view.Answers = append(view.Answers, rules.AnswerAdd)
	if len(view.Others) > 0 {
		view.Answers = append(view.Answers, rules.AnswerReplace)
	}

	view.Answers = append(view.Answers, rules.AnswerDismiss)
	view.Text = reasonText(waiting.Reason, joined(texts))

	return view
}

func reasonText(reason, others string) string {
	return map[string]string{
		rules.NoBillingDate:    "No billing date is near enough.",
		rules.FreePeriod:       "Something was charged although this period is free.",
		rules.AfterEnd:         "The plan had ended.",
		rules.BillingDateTaken: "Its billing date already has " + others + ".",
		rules.AmountsDiffer:    "Close to " + others + ", but the amounts don't agree.",
		rules.RateUnknown:      "Close to " + others + ", but the exchange rate isn't known yet.",
		rules.SameRefund:       "There is " + others + " already.",
		rules.RemovedEarlier:   "The same charge was removed before.",
		rules.ReadTwice:        "It could be the same item as " + others + ", read in two ways.",
	}[reason]
}

func (sub *subscription) missingView(billing rules.Billing) Missing {
	view := Missing{
		SubscriptionID: sub.row.ID, Name: sub.row.Name, BillingDate: billing.On, About: nil,
	}
	if amount := sub.Expected(billing.Price); amount != nil {
		view.About = optionalMoney(
			sub.AtRateOf(billing.On, *amount, billing.Price.Currency),
			money.Home,
		)
	}

	return view
}

func (current *state) upcoming(subs []*subscription, within int) []Upcoming {
	lines := []Upcoming{}

	for _, sub := range subs {
		cancelBy, avoids := sub.CancelBy(current.today)

		for _, row := range sub.Upcoming(current.today, within) {
			line := Upcoming{
				Date: row.On, Amount: nil, Cost: nil, Estimated: false,
				SubscriptionID: sub.row.ID, Name: sub.row.Name, Kind: row.Kind, Every: "",
				LessOften: false, CancelBy: nil, CancelAvoids: nil,
			}

			if row.Price != nil {
				line.Coming = sub.coming(row.On, row.Price, row.Amount)
				line.Every = every(row.Price)
				line.LessOften = row.Price.LessOftenThanMonthly()
				// The notice is told once, on the next charge.
				line.CancelBy, line.CancelAvoids = cancelBy, avoids
				cancelBy, avoids = nil, nil
			}

			lines = append(lines, line)
		}
	}

	slices.SortStableFunc(lines, func(left, right Upcoming) int {
		return cmp.Or(cmp.Compare(left.Date, right.Date), cmp.Compare(left.Name, right.Name))
	})

	return lines
}

func (current *state) toCheck() []ToCheck {
	lines := []ToCheck{}

	for _, sub := range current.subs {
		for _, waiting := range sub.Waiting() {
			line := sub.checkLine(CheckWaiting)
			charge := current.waitingView(sub, waiting)
			line.Charge = &charge
			line.Text = fmt.Sprintf("%s: %s waits. %s",
				sub.row.Name, current.chargeText(waiting.Charge), charge.Waiting.Text)
			lines = append(lines, line)
		}

		if missing := sub.MissingBills(current.today); len(missing) > 0 {
			line := sub.checkLine(CheckMissing)
			dates := make([]string, 0, len(missing))

			for _, billing := range missing {
				line.Missing = append(line.Missing, sub.missingView(billing))
				dates = append(dates, current.dayText(billing.On))
			}

			line.Text = fmt.Sprintf("%s: no amount recorded for %s", sub.row.Name, joined(dates))
			lines = append(lines, line)
		}

		if differs := sub.Differs(current.today); differs != nil {
			line := sub.checkLine(CheckDiffers)
			charge := current.chargeView(sub, differs.Charge)
			price := sub.priceView(differs.Price)
			line.Charge, line.Price = &charge, &price
			line.Text = fmt.Sprintf(
				"%s: %s differs from the price of %s",
				sub.row.Name,
				current.chargeText(
					differs.Charge,
				),
				short(*differs.Price.Amount, differs.Price.Currency),
			)
			lines = append(lines, line)
		}
	}

	return append(lines, current.expiring()...)
}

func (sub *subscription) checkLine(kind string) ToCheck {
	return ToCheck{
		Type: kind, Text: "", SubscriptionID: &sub.row.ID, Name: sub.row.Name, Charge: nil,
		Missing: []Missing{}, Price: nil, PaymentMethod: nil, Subscriptions: []Named{},
	}
}

func (current *state) expiring() []ToCheck {
	var lines []ToCheck

	for index := range current.methods {
		method := &current.methods[index]
		if method.Expires == nil || !rules.CardExpires(*method.Expires, current.today) {
			continue
		}

		users := current.users(method.ID)
		if len(users) == 0 {
			continue
		}

		names := make([]string, 0, len(users))
		for _, user := range users {
			names = append(names, user.Name)
		}

		_, month, _ := method.Expires.First().Civil()

		verb := "expires"
		if method.Expires.Last() < current.today {
			verb = "expired"
		}

		text := fmt.Sprintf("%s %s in %s; it pays for %s",
			methodLabel(method), verb, monthNames[month-1], joined(names))

		lines = append(lines, ToCheck{
			Type: CheckExpires, Text: text, SubscriptionID: nil, Name: methodLabel(method),
			Charge: nil, Missing: []Missing{}, Price: nil, PaymentMethod: methodView(method),
			Subscriptions: users,
		})
	}

	return lines
}

// users returns the current subscriptions that a payment method pays for.
func (current *state) users(methodID string) []Named {
	users := []Named{}

	for _, sub := range current.subs {
		if sub.row.PaidWith != nil && *sub.row.PaidWith == methodID && !sub.Ended(current.today) {
			users = append(users, sub.named())
		}
	}

	slices.SortFunc(users, func(left, right Named) int {
		return strings.Compare(normalizeName(left.Name), normalizeName(right.Name))
	})

	return users
}
