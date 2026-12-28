package tracker

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"slices"
	"sort"
	"time"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/money"
	"github.com/zekihan/subscription-tracker/internal/rates"
	"github.com/zekihan/subscription-tracker/internal/rules"
	"github.com/zekihan/subscription-tracker/internal/store"
)

// subscription is a stored subscription with what the rules make of it.
type subscription struct {
	*rules.Subscription

	row store.Subscription
}

// state is everything the owner recorded, as one transaction sees it.
type state struct {
	tx     *store.Tx
	rates  *rateTable
	before rows
	now    time.Time
	subs   []*subscription
	// Methods is ordered by name.
	methods []store.PaymentMethod
	// Stamp is the time of a change in microseconds, later than any before.
	stamp int64
	today date.Date
}

// key names a stored record.
type key struct{ table, id string }

// rows are records by table and ID.
type rows map[key]any

func (svc *Service) load(ctx context.Context, tx *store.Tx) (*state, error) {
	now := svc.clock()

	latest, err := tx.LatestTime(ctx)
	if err != nil {
		return nil, fmt.Errorf("read latest change: %w", err)
	}

	table, err := loadRates(ctx, tx, svc.today())
	if err != nil {
		return nil, err
	}

	current := &state{
		tx: tx, rates: table, before: nil, now: now, subs: nil, methods: nil,
		stamp: max(now.UnixMicro(), latest+1), today: svc.today(),
	}

	stored, err := loadRows(ctx, tx)
	if err != nil {
		return nil, err
	}

	current.build(stored)
	// The same conversion as after a change, so that only changes differ.
	current.before = current.flatten()

	return current, nil
}

func loadRows(ctx context.Context, tx *store.Tx) (rows, error) {
	methods, err := tx.PaymentMethods(ctx)
	if err != nil {
		return nil, fmt.Errorf("read payment methods: %w", err)
	}

	subs, err := tx.Subscriptions(ctx)
	if err != nil {
		return nil, fmt.Errorf("read subscriptions: %w", err)
	}

	prices, err := tx.Prices(ctx)
	if err != nil {
		return nil, fmt.Errorf("read prices: %w", err)
	}

	charges, err := tx.Charges(ctx)
	if err != nil {
		return nil, fmt.Errorf("read charges: %w", err)
	}

	stored := make(rows, len(methods)+len(subs)+len(prices)+len(charges))
	for _, row := range methods {
		stored[key{store.PaymentMethods, row.ID}] = row
	}

	for index := range subs {
		stored[key{store.Subscriptions, subs[index].ID}] = subs[index]
	}

	for _, row := range prices {
		stored[key{store.Prices, row.ID}] = row
	}

	for index := range charges {
		stored[key{store.Charges, charges[index].ID}] = charges[index]
	}

	return stored, nil
}

// build makes the working records from stored rows.
func (current *state) build(stored rows) {
	current.methods, current.subs = nil, nil
	byID := make(map[string]*subscription)

	for _, row := range stored {
		switch row := row.(type) {
		case store.PaymentMethod:
			current.methods = append(current.methods, row)
		case store.Subscription:
			sub := current.newSubscription(&row)
			byID[row.ID] = sub
			current.subs = append(current.subs, sub)
		}
	}

	for _, row := range stored {
		switch row := row.(type) {
		case store.Price:
			if sub := byID[row.SubscriptionID]; sub != nil {
				sub.Prices = append(sub.Prices, priceOf(&row))
			}
		case store.Charge:
			if sub := byID[row.SubscriptionID]; sub != nil {
				sub.Charges = append(sub.Charges, recordOf(&row))
			}
		}
	}

	slices.SortFunc(current.methods, func(left, right store.PaymentMethod) int {
		return compareText(left.Name, right.Name, left.ID, right.ID)
	})
	slices.SortFunc(current.subs, func(left, right *subscription) int {
		if left.row.CreatedAt != right.row.CreatedAt {
			return int(max(-1, min(1, left.row.CreatedAt-right.row.CreatedAt)))
		}

		return compareText(left.row.ID, right.row.ID)
	})

	for _, sub := range current.subs {
		sub.Prices = sub.Ordered()
		slices.SortFunc(sub.Charges, func(left, right *rules.Record) int {
			if left.RecordedAt != right.RecordedAt {
				return int(max(-1, min(1, left.RecordedAt-right.RecordedAt)))
			}

			return compareText(left.ID, right.ID)
		})
	}
}

func compareText(pairs ...string) int {
	for index := 0; index+1 < len(pairs); index += 2 {
		if pairs[index] < pairs[index+1] {
			return -1
		}

		if pairs[index] > pairs[index+1] {
			return 1
		}
	}

	return 0
}

func (current *state) newSubscription(row *store.Subscription) *subscription {
	sub := &subscription{Subscription: new(rules.Subscription), row: *row}
	sub.Rates = current.rates
	sub.EndDates = slices.Sorted(slices.Values(row.EndDates))

	if row.NoticeDays != nil {
		sub.Notice = *row.NoticeDays
	}

	return sub
}

// flatten returns the working records as rows.
func (current *state) flatten() rows {
	stored := make(rows)
	for _, row := range current.methods {
		stored[key{store.PaymentMethods, row.ID}] = row
	}

	for _, sub := range current.subs {
		row := sub.row
		row.EndDates = slices.Clone(sub.EndDates)
		row.StatementNames = notNil(row.StatementNames)
		row.Tags = notNil(row.Tags)
		row.Members = notNil(row.Members)
		row.EndDates = notNil(row.EndDates)
		stored[key{store.Subscriptions, row.ID}] = row

		for _, price := range sub.Prices {
			stored[key{store.Prices, price.ID}] = priceRow(row.ID, price)
		}

		for _, record := range sub.Charges {
			stored[key{store.Charges, record.ID}] = chargeRow(row.ID, record)
		}
	}

	return stored
}

func notNil[T any](list store.List[T]) store.List[T] {
	if list == nil {
		return store.List[T]{}
	}

	return list
}

func priceOf(row *store.Price) *rules.Price {
	price := &rules.Price{
		ID: row.ID, Kind: row.Kind, Currency: row.Currency, Unit: row.IntervalUnit,
		Amount: row.Amount, Count: row.IntervalCount, Day: 0, First: row.FirstChargeOn,
		Resumes: row.StartsPeriod,
	}
	if row.BillingDay != nil {
		price.Day = *row.BillingDay
	}

	return price
}

func priceRow(subscriptionID string, price *rules.Price) store.Price {
	row := store.Price{
		Amount: price.Amount, BillingDay: nil, ID: price.ID, SubscriptionID: subscriptionID,
		Kind: price.Kind, Currency: price.Currency, IntervalUnit: price.Unit,
		IntervalCount: price.Count, FirstChargeOn: price.First, StartsPeriod: price.Resumes,
	}
	if price.Day > 0 {
		row.BillingDay = new(price.Day)
	}

	return row
}

func recordOf(row *store.Charge) *rules.Record {
	record := &rules.Record{
		ID: row.ID, Source: row.Source, Kind: row.Kind, Currency: row.Currency, Note: row.Note,
		Original: nil, BillingDate: row.BillingDate, PairWith: "", ApartFrom: nil, VersionOf: "",
		Amount: row.Amount, RecordedAt: row.RecordedAt, RemovedAt: 0, On: row.Date,
		Accepted: row.Decision != nil, KeepPrice: row.KeepPrice,
	}
	if row.OriginalAmount != nil && row.OriginalCurrency != nil {
		record.Original = &money.Amount{Minor: *row.OriginalAmount, Currency: *row.OriginalCurrency}
	}

	if row.Decision != nil {
		record.PairWith, record.ApartFrom = row.Decision.PairWith, row.Decision.ApartFrom
	}

	if row.RemovedAt != nil {
		record.RemovedAt = *row.RemovedAt
	}

	if row.VersionOf != nil {
		record.VersionOf = *row.VersionOf
	}

	return record
}

func chargeRow(subscriptionID string, record *rules.Record) store.Charge {
	row := store.Charge{
		OriginalAmount: nil, OriginalCurrency: nil, BillingDate: record.BillingDate,
		Decision: nil, RemovedAt: nil, ID: record.ID, SubscriptionID: subscriptionID,
		Source: record.Source, Kind: record.Kind, Currency: record.Currency, Note: record.Note,
		Amount: record.Amount, RecordedAt: record.RecordedAt, Date: record.On,
		KeepPrice: record.KeepPrice, VersionOf: nil,
	}
	if record.VersionOf != "" {
		row.VersionOf = new(record.VersionOf)
	}

	if record.Original != nil {
		row.OriginalAmount = new(record.Original.Minor)
		row.OriginalCurrency = new(record.Original.Currency)
	}

	if record.Accepted {
		row.Decision = &store.Decision{PairWith: record.PairWith, ApartFrom: record.ApartFrom}
	}

	if record.Removed() {
		row.RemovedAt = new(record.RemovedAt)
	}

	return row
}

// needs returns which rates the records need, and from when.
func (current *state) needs() rates.Needs {
	needs := make(rates.Needs)

	for _, sub := range current.subs {
		from := sub.Ordered()[0].First
		for _, record := range sub.Charges {
			from = min(from, record.On)
		}

		from = min(from, current.today)

		for _, price := range sub.Prices {
			needs.Add(price.Currency, from)
		}

		for _, record := range sub.Charges {
			needs.Add(record.Currency, from)
		}
	}

	return needs
}

func (current *state) find(id string) (*subscription, error) {
	for _, sub := range current.subs {
		if sub.row.ID == id {
			return sub, nil
		}
	}

	return nil, notFound("subscription")
}

func (current *state) method(id *string) *store.PaymentMethod {
	if id == nil {
		return nil
	}

	for index := range current.methods {
		if current.methods[index].ID == *id {
			return &current.methods[index]
		}
	}

	return nil
}

func (current *state) findPrice(id string) (*subscription, *rules.Price, error) {
	for _, sub := range current.subs {
		for _, price := range sub.Prices {
			if price.ID == id {
				return sub, price, nil
			}
		}
	}

	return nil, nil, notFound("price")
}

func (current *state) findCharge(id string) (*subscription, *rules.Record, error) {
	for _, sub := range current.subs {
		if record := sub.Find(id); record != nil {
			return sub, record, nil
		}
	}

	return nil, nil, notFound("charge")
}

// rateTable holds the stored rates by currency and date.
type rateTable struct {
	byCurrency map[string][]store.Rate
	today      date.Date
}

func loadRates(ctx context.Context, tx *store.Tx, today date.Date) (*rateTable, error) {
	stored, err := tx.Rates(ctx)
	if err != nil {
		return nil, fmt.Errorf("read rates: %w", err)
	}

	table := &rateTable{byCurrency: make(map[string][]store.Rate), today: today}
	for _, rate := range stored {
		table.byCurrency[rate.Currency] = append(table.byCurrency[rate.Currency], rate)
	}

	return table, nil
}

// On returns the rate of a day, or the last one from the 7 days before it.
func (table *rateTable) On(currency string, on date.Date) *big.Rat {
	const oldest = 7

	rate := table.last(currency, on)
	if rate == nil || on.Sub(rate.Date) > oldest {
		return nil
	}

	return exactRate(rate)
}

// Latest returns the newest rate.
func (table *rateTable) Latest(currency string) *big.Rat {
	return exactRate(table.last(currency, table.today))
}

func (table *rateTable) last(currency string, on date.Date) *store.Rate {
	list := table.byCurrency[currency]

	index := sort.Search(len(list), func(i int) bool { return list[i].Date > on })
	if index == 0 {
		return nil
	}

	return &list[index-1]
}

func exactRate(rate *store.Rate) *big.Rat {
	if rate == nil {
		return nil
	}

	value, ok := new(big.Rat).SetString(rate.Rate)
	if !ok {
		return nil
	}

	return value
}

// decodeRow reads a row of a table from a history entry.
func decodeRow(table string, encoded json.RawMessage) (any, error) {
	switch table {
	case store.PaymentMethods:
		return decode[store.PaymentMethod](encoded)
	case store.Subscriptions:
		return decode[store.Subscription](encoded)
	case store.Prices:
		return decode[store.Price](encoded)
	default:
		return decode[store.Charge](encoded)
	}
}

func decode[T any](encoded json.RawMessage) (any, error) {
	var row T

	err := json.Unmarshal(encoded, &row)
	if err != nil {
		return nil, fmt.Errorf("decode history entry: %w", err)
	}

	return row, nil
}
