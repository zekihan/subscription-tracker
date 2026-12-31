//nolint:tagliatelle,govet // Wire names are snake_case and fields stay in the order of docs/API.md.
package tracker

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/money"
	"github.com/zekihan/subscription-tracker/internal/rules"
	"github.com/zekihan/subscription-tracker/internal/store"
)

const (
	statusCurrent = "current"
	statusAll     = "all"

	maxWithin       = 730
	maxMonthRange   = 240
	listedMonths    = 3
	scheduledMonths = 12
)

// Filter limits an answer to some subscriptions.
type Filter struct {
	Tag      string `json:"tag,omitempty"`
	Member   string `json:"member,omitempty"`
	PaidWith string `json:"paid_with,omitempty"`
}

func (current *state) filtered(filter Filter) ([]*subscription, error) {
	var method *store.PaymentMethod

	if filter.PaidWith != "" {
		found, err := current.findMethod(filter.PaidWith)
		if err != nil {
			return nil, err
		}

		method = found
	}

	return slices.DeleteFunc(slices.Clone(current.subs), func(sub *subscription) bool {
		return filter.Tag != "" && !containsName(sub.row.Tags, filter.Tag) ||
			filter.Member != "" && !containsName(sub.row.Members, filter.Member) ||
			method != nil && (sub.row.PaidWith == nil || *sub.row.PaidWith != method.ID)
	}), nil
}

// OverviewInput is the input of get_overview.
type OverviewInput struct {
	Tag string `json:"tag,omitempty"`
}

// GetOverview returns what Home shows.
func (svc *Service) GetOverview(ctx context.Context, input *OverviewInput) (Overview, error) {
	return read(ctx, svc, func(current *state) (Overview, error) {
		subs, err := current.filtered(Filter{Tag: input.Tag, Member: "", PaidWith: ""})
		if err != nil {
			return Overview{}, err
		}

		upcoming := current.upcoming(subs, rules.UpcomingDays)
		used := upcomingCurrencies(upcoming)
		month := current.month(subs, current.today.Month(), false, used)
		lines, more := mostUrgent(current.toCheck())
		overview := Overview{
			Today:            current.today,
			Month:            month.Month,
			SoFar:            *month.Actual,
			ToCome:           *month.Scheduled,
			EstimatedMonthly: home(0),
			EstimatedYearly:  home(0),
			Unknown:          []UnknownCost{},
			Missing:          month.Missing,
			ToComeUnknown:    month.Unknown,
			NotConverted:     month.NotConverted,
			RatesFrom:        nil,
			ToCheck:          lines,
			ToCheckMore:      more,
			Upcoming:         upcoming,
		}

		var sum int64

		for _, sub := range subs {
			view := current.view(sub)
			used.addEstimate(&view)

			if view.EstimatedMonthly != nil {
				sum += view.EstimatedMonthly.Minor
			} else {
				overview.Unknown = append(
					overview.Unknown, UnknownCost{Named: sub.named(), Reason: *view.Unknown},
				)
			}
		}

		overview.EstimatedMonthly = home(sum)
		overview.EstimatedYearly = home(sum * monthsOfYear)
		overview.RatesFrom = current.ratesFrom(used)

		return overview, nil
	})
}

// A scheduled bill can use a different currency from today's price.
type forecastCurrencies map[string]bool

func (used forecastCurrencies) add(amount *Money) {
	if amount != nil && amount.Minor != 0 && amount.Currency != money.Home {
		used[amount.Currency] = true
	}
}

func (used forecastCurrencies) addEstimate(view *Subscription) {
	if view.Status != rules.StatusEnded && view.Status != rules.StatusPaused {
		used.add(view.Expected)
	}
}

func upcomingCurrencies(lines []Upcoming) forecastCurrencies {
	used := make(forecastCurrencies)
	for _, line := range lines {
		used.add(line.Amount)
	}

	return used
}

// ratesFrom returns the oldest of the latest rates used in this answer.
func (current *state) ratesFrom(used forecastCurrencies) *date.Date {
	var oldest *date.Date

	for currency := range used {
		rate := current.rates.last(currency, current.today)
		if rate != nil && (oldest == nil || rate.Date < *oldest) {
			oldest = &rate.Date
		}
	}

	return oldest
}

// ListInput is the input of list_subscriptions.
type ListInput struct {
	Filter

	Status string `json:"status,omitempty"`
	Query  string `json:"query,omitempty"`
}

// ListOutput lists subscriptions with their total.
type ListOutput struct {
	Subscriptions    []Subscription `json:"subscriptions"`
	EstimatedMonthly Money          `json:"estimated_monthly"`
	Unknown          []UnknownCost  `json:"unknown"`
	RatesFrom        *date.Date     `json:"rates_from"`
}

// ListSubscriptions returns subscriptions by next charge date.
func (svc *Service) ListSubscriptions(ctx context.Context, input *ListInput) (ListOutput, error) {
	switch input.Status {
	case "", statusCurrent, rules.StatusEnded, statusAll:
	default:
		return ListOutput{}, invalid("status", "must be current, ended or all")
	}

	return read(ctx, svc, func(current *state) (ListOutput, error) {
		subs, err := current.filtered(input.Filter)
		if err != nil {
			return ListOutput{}, err
		}

		tokens := strings.Fields(normalizeTitle(input.Query))
		subs = slices.DeleteFunc(subs, func(sub *subscription) bool {
			ended := sub.Ended(current.today)

			return input.Status == rules.StatusEnded && !ended ||
				(input.Status == "" || input.Status == statusCurrent) &&
					ended || !sub.matches(tokens)
		})

		output := ListOutput{
			Subscriptions: make([]Subscription, 0, len(subs)), EstimatedMonthly: home(0),
			Unknown: []UnknownCost{}, RatesFrom: nil,
		}

		var sum int64

		used := make(forecastCurrencies)

		for _, sub := range subs {
			view := current.view(sub)
			output.Subscriptions = append(output.Subscriptions, view)
			used.addEstimate(&view)

			if view.NextCharge != nil {
				used.add(view.NextCharge.Amount)
			}

			if view.EstimatedMonthly != nil {
				sum += view.EstimatedMonthly.Minor
			} else {
				output.Unknown = append(
					output.Unknown, UnknownCost{Named: sub.named(), Reason: *view.Unknown},
				)
			}
		}

		output.EstimatedMonthly = home(sum)
		output.RatesFrom = current.ratesFrom(used)
		slices.SortStableFunc(output.Subscriptions, func(left, right Subscription) int {
			return compareNext(&left, &right)
		})

		return output, nil
	})
}

func compareNext(left, right *Subscription) int {
	one, other := date.Max, date.Max
	if left.NextCharge != nil {
		one = left.NextCharge.Date
	}

	if right.NextCharge != nil {
		other = right.NextCharge.Date
	}

	return cmp.Or(
		cmp.Compare(one, other), cmp.Compare(normalizeName(left.Name), normalizeName(right.Name)),
	)
}

func (sub *subscription) matches(tokens []string) bool {
	return slices.ContainsFunc(
		append([]string{sub.row.Name}, sub.row.StatementNames...),
		func(name string) bool { return matchesQuery(name, tokens) },
	)
}

// GetInput is the input of get_subscription.
type GetInput struct {
	ChargesFrom *string `json:"charges_from,omitempty"`
	ChargesTo   *string `json:"charges_to,omitempty"`
	ID          string  `json:"id,omitempty"`
	Query       string  `json:"query,omitempty"`
}

// GetOutput is one subscription, or those that a query matches.
type GetOutput struct {
	Subscription *SubscriptionDetail `json:"subscription"`
	OlderCharges *OlderCharges       `json:"older_charges"`
	Candidates   []Named             `json:"candidates"`
}

// GetSubscription returns everything about one subscription, but only its
// newest charges.
func (svc *Service) GetSubscription(ctx context.Context, input *GetInput) (GetOutput, error) {
	if (input.ID == "") == (input.Query == "") {
		return GetOutput{}, invalid("id or query", "is needed, and only one of them")
	}

	shown, err := input.period(svc.today())
	if err != nil {
		return GetOutput{}, err
	}

	return read(ctx, svc, func(current *state) (GetOutput, error) {
		output := GetOutput{Subscription: nil, OlderCharges: nil, Candidates: []Named{}}

		var found []*subscription

		if input.ID != "" {
			sub, err := current.find(input.ID)
			if err != nil {
				return output, err
			}

			found = append(found, sub)
		} else {
			tokens := strings.Fields(normalizeTitle(input.Query))
			if len(tokens) == 0 {
				return output, invalid("query", "must contain a word")
			}

			for _, sub := range current.subs {
				if sub.matches(tokens) {
					found = append(found, sub)
				}
			}
		}

		switch len(found) {
		case 0:
			return output, &Error{
				Code:    CodeNotFound,
				Message: "no subscription matches the query",
				field:   "",
				rule:    "",
			}
		case 1:
			detail := current.detail(found[0])
			output.OlderCharges = detail.show(shown)
			output.Subscription = &detail
		default:
			for _, sub := range found {
				output.Candidates = append(output.Candidates, sub.named())
			}
		}

		return output, nil
	})
}

// MonthsInput is the input of monthly_costs.
type MonthsInput struct {
	Filter

	From *string `json:"from,omitempty"`
	To   *string `json:"to,omitempty"`
	ID   string  `json:"id,omitempty"`
}

// MonthsOutput is what months cost, with their totals.
type MonthsOutput struct {
	Months         []Month    `json:"months"`
	ActualTotal    Money      `json:"actual_total"`
	ScheduledTotal Money      `json:"scheduled_total"`
	RatesFrom      *date.Date `json:"rates_from"`
}

// MonthlyCosts returns what past months cost and what is scheduled.
func (svc *Service) MonthlyCosts(ctx context.Context, input *MonthsInput) (MonthsOutput, error) {
	return read(ctx, svc, func(current *state) (MonthsOutput, error) {
		from, to, err := monthRange(input, current.today.Month())
		if err != nil {
			return MonthsOutput{}, err
		}

		subs, err := current.filtered(input.Filter)
		if err != nil {
			return MonthsOutput{}, err
		}

		if input.ID != "" {
			sub, findErr := current.find(input.ID)
			if findErr != nil {
				return MonthsOutput{}, findErr
			}

			subs = slices.DeleteFunc(subs, func(other *subscription) bool { return other != sub })
		}

		output := MonthsOutput{
			Months: []Month{}, ActualTotal: home(0), ScheduledTotal: home(0), RatesFrom: nil,
		}

		var actual, scheduled int64

		used := make(forecastCurrencies)
		for month := from; month <= to; month++ {
			view := current.month(subs, month, int(to-from) < listedMonths, used)
			if view.Actual != nil {
				actual += view.Actual.Minor
			}

			if view.Scheduled != nil {
				scheduled += view.Scheduled.Minor
			}

			output.Months = append(output.Months, view)
		}

		output.ActualTotal, output.ScheduledTotal = home(actual), home(scheduled)
		output.RatesFrom = current.ratesFrom(used)

		return output, nil
	})
}

func monthRange(input *MonthsInput, this date.Month) (date.Month, date.Month, error) {
	from, to := this, this

	for _, field := range []struct {
		text *string
		into *date.Month
		name string
	}{{text: input.From, into: &from, name: "from"}, {text: input.To, into: &to, name: "to"}} {
		if field.text == nil {
			continue
		}

		month, err := date.ParseMonth(*field.text)
		if err != nil {
			return 0, 0, invalid(field.name, err.Error())
		}

		*field.into = month
	}

	if input.From != nil && input.To == nil {
		to = max(from, this)
	}

	if input.To != nil && input.From == nil {
		from = min(to, this)
	}

	switch {
	case from > to:
		return 0, 0, invalid("from", "must not be after to")
	case to-from >= maxMonthRange:
		return 0, 0, invalid("to", "must be within 20 years of from")
	case to >= this+maxMonths:
		return 0, 0, invalid("to", "must be within 10 years")
	default:
		return from, to, nil
	}
}

// month adds up a month: what was charged up to today and what is still
// scheduled in it.
func (current *state) month(
	subs []*subscription, month date.Month, listed bool, used forecastCurrencies,
) Month {
	view := Month{
		Month: month, Actual: nil, Scheduled: nil, Missing: []Missing{},
		NotConverted: []Unconverted{}, Unknown: []Named{}, Charges: nil,
	}

	var actual, scheduled int64

	charges := []MonthCharge{}
	left := make(map[string]*Unconverted)

	for _, sub := range subs {
		if month <= current.today.Month() {
			for _, charge := range current.actual(sub, month, &view) {
				actual += add(&charge, left)
				charges = append(charges, charge)
			}
		}

		if month >= current.today.Month() {
			for _, charge := range current.scheduled(sub, month) {
				scheduled += add(&charge, left)
				charges = append(charges, charge)
				used.add(charge.Amount)

				if charge.Amount == nil && !slices.Contains(view.Unknown, sub.named()) {
					view.Unknown = append(view.Unknown, sub.named())
				}
			}
		}
	}

	if month <= current.today.Month() {
		view.Actual = optionalMoney(&actual, money.Home)
	}

	if month >= current.today.Month() {
		view.Scheduled = optionalMoney(&scheduled, money.Home)
	}

	for _, currency := range slices.Sorted(keysOf(left)) {
		view.NotConverted = append(view.NotConverted, *left[currency])
	}

	if listed {
		slices.SortStableFunc(charges, func(left, right MonthCharge) int {
			return cmp.Or(cmp.Compare(left.Date, right.Date), cmp.Compare(left.Name, right.Name))
		})
		view.Charges = charges
	}

	return view
}

func keysOf[Value any](table map[string]Value) func(func(string) bool) {
	return func(yield func(string) bool) {
		for name := range table {
			if !yield(name) {
				return
			}
		}
	}
}

// add returns what a charge adds to a total, or counts it as not converted.
func add(charge *MonthCharge, left map[string]*Unconverted) int64 {
	if charge.Cost != nil {
		return charge.Cost.Minor
	}

	if charge.Amount == nil {
		return 0
	}

	minor := charge.Amount.Minor
	if charge.Kind == rules.Refund {
		minor = -minor
	}

	currency := charge.Amount.Currency
	if left[currency] == nil {
		left[currency] = &Unconverted{Money: moneyOf(0, currency), Names: nil}
	}

	left[currency].Money = moneyOf(left[currency].Minor+minor, currency)
	if !slices.Contains(left[currency].Names, charge.Name) {
		left[currency].Names = append(left[currency].Names, charge.Name)
	}

	return 0
}

func (current *state) actual(sub *subscription, month date.Month, view *Month) []MonthCharge {
	var charges []MonthCharge

	rows, missing := sub.Timeline(current.today)
	for _, row := range rows {
		if row.On.Month() != month || row.Kind == rules.Assumed && row.Price.Free() {
			continue
		}

		charge := current.rowView(sub, row)
		charges = append(charges, MonthCharge{
			SubscriptionID: sub.row.ID, Name: sub.row.Name, Date: row.On, Kind: row.Kind,
			Amount: &charge.Amount, Cost: charge.Cost, Estimated: false,
		})
	}

	for _, billing := range missing {
		if billing.On.Month() == month {
			view.Missing = append(view.Missing, sub.missingView(billing))
		}
	}

	return charges
}

func (current *state) scheduled(sub *subscription, month date.Month) []MonthCharge {
	var charges []MonthCharge

	for _, row := range sub.Scheduled(current.today, month.Last()) {
		if row.On.Month() != month {
			continue
		}

		line := sub.coming(row.On, row.Price, row.Amount)
		charges = append(charges, MonthCharge{
			SubscriptionID: sub.row.ID, Name: sub.row.Name, Date: row.On, Kind: rules.Regular,
			Amount: line.Amount, Cost: line.Cost, Estimated: line.Estimated,
		})
	}

	return charges
}

// UpcomingInput is the input of upcoming_charges.
type UpcomingInput struct {
	Filter

	WithinDays *int `json:"within_days,omitempty"`
}

// UpcomingOutput lists what is coming up.
type UpcomingOutput struct {
	Today     date.Date     `json:"today"`
	Upcoming  []Upcoming    `json:"upcoming"`
	Later     *LaterCharges `json:"later"`
	RatesFrom *date.Date    `json:"rates_from"`
}

// UpcomingCharges returns what is coming up in date order.
func (svc *Service) UpcomingCharges(
	ctx context.Context, input *UpcomingInput,
) (UpcomingOutput, error) {
	within := rules.UpcomingDays
	if input.WithinDays != nil {
		within = *input.WithinDays
	}

	if within < 0 || within > maxWithin {
		return UpcomingOutput{}, invalid("within_days", "must be between 0 and 730")
	}

	return read(ctx, svc, func(current *state) (UpcomingOutput, error) {
		subs, err := current.filtered(input.Filter)
		if err != nil {
			return UpcomingOutput{}, err
		}

		lines, later := nearest(current.upcoming(subs, within))

		return UpcomingOutput{
			Today: current.today, Upcoming: lines, Later: later,
			RatesFrom: current.ratesFrom(upcomingCurrencies(lines)),
		}, nil
	})
}

// MethodsOutput lists the payment methods.
type MethodsOutput struct {
	PaymentMethods []PaymentMethodUse `json:"payment_methods"`
}

// ListPaymentMethods returns each payment method with what it pays for.
func (svc *Service) ListPaymentMethods(ctx context.Context, _ *struct{}) (MethodsOutput, error) {
	return read(ctx, svc, func(current *state) (MethodsOutput, error) {
		return MethodsOutput{PaymentMethods: current.methodUses()}, nil
	})
}

func (current *state) methodUses() []PaymentMethodUse {
	uses := make([]PaymentMethodUse, 0, len(current.methods))
	for index := range current.methods {
		method := &current.methods[index]
		uses = append(uses, PaymentMethodUse{
			PaymentMethod: *methodView(method), Subscriptions: current.users(method.ID),
		})
	}

	return uses
}

// exactly writes a time so that a later one also sorts after it.
func exactly(at time.Time) string { return at.UTC().Format("2006-01-02T15:04:05.000000Z") }

// Snapshot is everything that the PWA shows.
type Snapshot struct {
	Today          date.Date              `json:"today"`
	TimeZone       string                 `json:"time_zone"`
	GeneratedAt    string                 `json:"generated_at"`
	RatesFrom      *date.Date             `json:"rates_from"`
	Currencies     map[string]int         `json:"currencies"`
	Subscriptions  []SnapshotSubscription `json:"subscriptions"`
	PaymentMethods []PaymentMethodUse     `json:"payment_methods"`
	ToCheck        []ToCheck              `json:"to_check"`
	Upcoming       []Upcoming             `json:"upcoming"`
	History        HistoryOutput          `json:"history"`
	// Revs has a short hash of every subscription and payment method by its ID.
	Revs map[string]string `json:"revs"`
}

// SnapshotSubscription adds the charges that are still to come this month and
// in the next 12.
type SnapshotSubscription struct {
	SubscriptionDetail

	Scheduled []Coming `json:"scheduled"`
}

// Snapshot returns everything that the PWA shows.
func (svc *Service) Snapshot(ctx context.Context) (Snapshot, error) {
	return read(ctx, svc, func(current *state) (Snapshot, error) {
		return current.snapshot(ctx, svc.location.String())
	})
}

func (current *state) snapshot(ctx context.Context, zone string) (Snapshot, error) {
	limit := 50

	history, err := current.history(
		ctx,
		&HistoryInput{SubscriptionID: "", Cursor: "", Limit: &limit},
	)
	if err != nil {
		return Snapshot{}, err
	}

	revs, err := current.revs()
	if err != nil {
		return Snapshot{}, err
	}

	snapshot := Snapshot{
		Today: current.today, TimeZone: zone, GeneratedAt: exactly(current.now),
		RatesFrom: nil, Currencies: money.Currencies(),
		Subscriptions:  make([]SnapshotSubscription, 0, len(current.subs)),
		PaymentMethods: current.methodUses(), ToCheck: current.toCheck(),
		Upcoming: current.upcoming(current.subs, rules.UpcomingDays), History: history,
		Revs: revs,
	}
	until := (current.today.Month() + scheduledMonths).Last()
	used := upcomingCurrencies(snapshot.Upcoming)

	for _, sub := range current.subs {
		view := SnapshotSubscription{
			SubscriptionDetail: current.detail(sub), Scheduled: []Coming{},
		}
		used.addEstimate(&view.Subscription)

		if view.NextCharge != nil {
			used.add(view.NextCharge.Amount)
		}

		for _, row := range sub.Scheduled(current.today, until) {
			line := sub.coming(row.On, row.Price, row.Amount)
			used.add(line.Amount)
			view.Scheduled = append(view.Scheduled, line)
		}

		snapshot.Subscriptions = append(snapshot.Subscriptions, view)
	}

	snapshot.RatesFrom = current.ratesFrom(used)
	slices.SortStableFunc(snapshot.Subscriptions, func(left, right SnapshotSubscription) int {
		return compareNext(&left.Subscription, &right.Subscription)
	})

	return snapshot, nil
}

// Export is the JSON export: the records as they are stored.
type Export struct {
	ExportedAt     string                `json:"exported_at"`
	TimeZone       string                `json:"time_zone"`
	Subscriptions  []ExportSubscription  `json:"subscriptions"`
	PaymentMethods []store.PaymentMethod `json:"payment_methods"`
}

// ExportSubscription is a stored subscription with its prices and charges.
type ExportSubscription struct {
	store.Subscription

	Prices  []store.Price  `json:"prices"`
	Charges []store.Charge `json:"charges"`
}

// Export returns the owner's records and the day it was made.
func (svc *Service) Export(ctx context.Context) (Export, date.Date, error) {
	export, err := read(ctx, svc, func(current *state) (Export, error) {
		export := Export{
			ExportedAt: timestamp(current.now.UnixMicro()), TimeZone: svc.location.String(),
			Subscriptions: []ExportSubscription{}, PaymentMethods: []store.PaymentMethod{},
		}
		export.PaymentMethods = append(export.PaymentMethods, current.methods...)

		for _, sub := range current.subs {
			entry := ExportSubscription{
				Subscription: sub.row, Prices: []store.Price{}, Charges: []store.Charge{},
			}
			for _, price := range sub.Prices {
				entry.Prices = append(entry.Prices, priceRow(sub.row.ID, price))
			}

			for _, record := range sub.Charges {
				entry.Charges = append(entry.Charges, chargeRow(sub.row.ID, record))
			}

			export.Subscriptions = append(export.Subscriptions, entry)
		}

		return export, nil
	})

	return export, svc.today(), err
}

// SimilarInput is the input of the check for similar names.
type SimilarInput struct {
	Name string `json:"name"`
}

// SimilarOutput lists the subscriptions with a similar name.
type SimilarOutput struct {
	Subscriptions []Subscription `json:"subscriptions"`
}

// Similar returns the subscriptions with a similar name, ended ones included.
func (svc *Service) Similar(ctx context.Context, input *SimilarInput) (SimilarOutput, error) {
	return read(ctx, svc, func(current *state) (SimilarOutput, error) {
		return SimilarOutput{Subscriptions: current.similar([]string{input.Name})}, nil
	})
}

func (current *state) similar(names []string) []Subscription {
	found := []Subscription{}

	for _, sub := range current.subs {
		if sub.isSimilar(names) {
			found = append(found, current.view(sub))
		}
	}

	return found
}

func (sub *subscription) isSimilar(names []string) bool {
	mine := append([]string{sub.row.Name}, sub.row.StatementNames...)

	return slices.ContainsFunc(names, func(name string) bool {
		name = normalizeTitle(name)

		return name != "" && slices.ContainsFunc(mine, func(other string) bool {
			return similarTitles(name, normalizeTitle(other))
		})
	})
}
