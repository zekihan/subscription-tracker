// Package rates fetches daily exchange rates to TRY from version 2 of the
// Frankfurter API. A request contains only currency codes and dates.
//
//nolint:funcorder // Helpers follow what uses them.
package rates

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/money"
	"github.com/zekihan/subscription-tracker/internal/store"
)

const (
	// DefaultURL is the public API.
	DefaultURL = "https://api.frankfurter.dev/v2"

	requestTimeout = 10 * time.Second
	updateEvery    = 6 * time.Hour
	retryAfter     = 10 * time.Minute
	maxResponse    = 4 << 20
	daysPerRequest = 365
	// A day without a rate uses one from the week before it.
	margin = 7
	// A rate is always there for this currency, so that a dollar price can be
	// converted at once and the age of the rates is known from the start.
	usual = "USD"

	smallest, largest = 1e-9, 1e12
)

var (
	errResponse = errors.New("unexpected answer from the exchange rate service")
	errNoRates  = errors.New("the exchange rate service has no rates")
)

// Needs says from which day on each currency needs rates.
type Needs map[string]date.Date

// Add asks for the rates of a currency from a day on.
func (n Needs) Add(currency string, from date.Date) {
	if currency == money.Home {
		return
	}

	if known, ok := n[currency]; !ok || from < known {
		n[currency] = from
	}
}

// Fetcher keeps the stored rates up to date.
type Fetcher struct {
	store *store.Store
	http  *http.Client
	now   func() time.Time
	zone  *time.Location
	// Failed is when a currency couldn't be fetched.
	failed map[string]time.Time
	wake   chan struct{}
	url    string
	mutex  sync.Mutex
}

// New returns a fetcher for an API address.
func New(st *store.Store, address string, zone *time.Location, now func() time.Time) *Fetcher {
	client := new(http.Client)
	client.Timeout = requestTimeout

	return &Fetcher{
		store: st, http: client, now: now, zone: zone, failed: make(map[string]time.Time),
		wake: make(chan struct{}, 1), url: strings.TrimRight(address, "/"), mutex: sync.Mutex{},
	}
}

// Run fetches at the start, every 6 hours, and when Wake is called.
func (fetcher *Fetcher) Run(ctx context.Context, needs func(context.Context) (Needs, error)) {
	for {
		wait := updateEvery

		wanted, err := needs(ctx)
		if err == nil {
			err = fetcher.Update(ctx, wanted)
		}

		if err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "Exchange rates were not updated", slog.Any("error", err))

			wait = retryAfter
		}

		timer := time.NewTimer(wait)

		select {
		case <-ctx.Done():
			timer.Stop()

			return
		case <-fetcher.wake:
			timer.Stop()
		case <-timer.C:
		}
	}
}

// Wake makes Run look again for rates that are needed.
func (fetcher *Fetcher) Wake() {
	select {
	case fetcher.wake <- struct{}{}:
	default:
	}
}

// Missing returns the needs that no stored range covers, except those that
// failed a moment ago.
func (fetcher *Fetcher) Missing(needs Needs, ranges map[string]store.RateRange) Needs {
	fetcher.mutex.Lock()
	defer fetcher.mutex.Unlock()

	missing := make(Needs)

	for currency, from := range needs {
		known, ok := ranges[currency]
		if (!ok || from-margin < known.First) &&
			fetcher.now().Sub(fetcher.failed[currency]) > retryAfter {
			missing[currency] = from
		}
	}

	return missing
}

// Update fetches the rates that are needed and not stored yet.
func (fetcher *Fetcher) Update(ctx context.Context, needs Needs) error {
	needs = maps.Clone(needs)
	today := date.In(fetcher.now(), fetcher.zone)

	needs.Add(usual, today)

	var (
		ranges map[string]store.RateRange
		failed []error
	)

	err := fetcher.store.Read(ctx, func(ctx context.Context, tx *store.Tx) error {
		var readErr error

		ranges, readErr = tx.RateRanges(ctx)

		return readErr //nolint:wrapcheck // Wrapped below.
	})
	if err != nil {
		return fmt.Errorf("read rate ranges: %w", err)
	}

	for _, currency := range slices.Sorted(maps.Keys(needs)) {
		known, ok := ranges[currency]
		if !ok {
			known = store.RateRange{Currency: currency, First: today + 1, Last: today}
		}

		err = fetcher.extend(ctx, known, needs[currency]-margin, today)

		fetcher.mutex.Lock()

		if err != nil {
			fetcher.failed[currency] = fetcher.now()
			failed = append(failed, fmt.Errorf("%s: %w", currency, err))
		} else {
			delete(fetcher.failed, currency)
		}

		fetcher.mutex.Unlock()
	}

	return errors.Join(failed...)
}

// extend fetches what lies before and after a known range, always next to it
// so that it stays one range.
func (fetcher *Fetcher) extend(
	ctx context.Context,
	known store.RateRange,
	from, today date.Date,
) error {
	for known.Last < today {
		last := min(known.Last+daysPerRequest, today)

		err := fetcher.fetch(ctx, known.Currency, known.Last+1, last)
		if err != nil {
			return err
		}

		known.Last = last
	}

	for from < known.First {
		first := max(known.First-daysPerRequest, from)

		err := fetcher.fetch(ctx, known.Currency, first, known.First-1)
		if err != nil {
			return err
		}

		known.First = first
	}

	return nil
}

type entry struct {
	Date  string      `json:"date"`
	Base  string      `json:"base"`
	Quote string      `json:"quote"`
	Rate  json.Number `json:"rate"`
}

func (fetcher *Fetcher) fetch(ctx context.Context, currency string, first, last date.Date) error {
	rates, err := fetcher.request(ctx, currency, first, last)
	if err != nil {
		return err
	}

	fetched := store.RateRange{Currency: currency, First: first, Last: last}

	// Today's rate can come later in the day.
	if last >= date.In(fetcher.now(), fetcher.zone) {
		if len(rates) == 0 {
			if last-first >= margin {
				return errNoRates
			}

			return nil
		}

		fetched.Last = slices.MaxFunc(rates, func(left, right store.Rate) int {
			return cmp.Compare(left.Date, right.Date)
		}).Date
	}

	err = fetcher.store.Write(ctx, func(ctx context.Context, tx *store.Tx) error {
		return tx.SaveRates(ctx, rates, fetched)
	})
	if err != nil {
		return fmt.Errorf("save rates: %w", err)
	}

	slog.InfoContext(
		ctx, "Exchange rates stored",
		slog.String("currency", currency),
		slog.Int("count", len(rates)),
	)

	return nil
}

func (fetcher *Fetcher) request(
	ctx context.Context, currency string, first, last date.Date,
) ([]store.Rate, error) {
	query := url.Values{
		"base": {currency}, "quotes": {money.Home}, "from": {first.String()}, "to": {last.String()},
	}

	request, err := http.NewRequestWithContext(
		ctx, http.MethodGet, fetcher.url+"/rates?"+query.Encode(), http.NoBody,
	)
	if err != nil {
		return nil, fmt.Errorf("build rate request: %w", err)
	}

	response, err := fetcher.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("request rates: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: status %d", errResponse, response.StatusCode)
	}

	var entries []entry

	err = json.NewDecoder(io.LimitReader(response.Body, maxResponse)).Decode(&entries)
	if err != nil {
		return nil, fmt.Errorf("decode rates: %w", err)
	}

	rates := make([]store.Rate, 0, len(entries))

	for _, item := range entries {
		on, dateErr := date.Parse(item.Date)

		value, rateErr := item.Rate.Float64()
		if dateErr != nil || on < first || on > last ||
			rateErr != nil || value < smallest || value > largest ||
			item.Base != currency || item.Quote != money.Home {
			return nil, fmt.Errorf("%w: a rate that wasn't asked for", errResponse)
		}

		rates = append(rates, store.Rate{Currency: currency, Date: on, Rate: item.Rate.String()})
	}

	return rates, nil
}

// Age returns how old the newest stored rate is, and false without one.
func (fetcher *Fetcher) Age(ctx context.Context) (time.Duration, bool, error) {
	var newest *date.Date

	err := fetcher.store.Read(ctx, func(ctx context.Context, tx *store.Tx) error {
		var readErr error

		newest, readErr = tx.NewestRate(ctx)

		return readErr //nolint:wrapcheck // Wrapped below.
	})
	if err != nil || newest == nil {
		return 0, false, err //nolint:wrapcheck // The store's error says enough.
	}

	year, month, day := newest.Civil()
	since := fetcher.now().Sub(time.Date(year, time.Month(month), day, 0, 0, 0, 0, fetcher.zone))

	return max(since, 0), true, nil
}
