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
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zekihan/subscription-tracker/internal/caught"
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
	daysPerRequest = 3650
	// How long to wait when the service says that it was asked too often: as long
	// as it says, or else a minute.
	usualPause, longestPause = time.Minute, updateEvery
	// A day without a rate uses one from the week before it.
	margin = store.RateAge
	// What the service has no rates for is asked for again after this time.
	gapRetryAfter = 24 * time.Hour
	// A rate is always there for this currency, so that a dollar price can be
	// converted at once and the age of the rates is known from the start.
	usual = "USD"

	smallest, largest = 1e-9, 1e12
)

var (
	errResponse = errors.New("unexpected answer from the exchange rate service")
	errNoRates  = errors.New("the exchange rate service has no rates for some days")
)

// limitedError is an answer that the service was asked too often.
type limitedError struct{ wait time.Duration }

func (err *limitedError) Error() string {
	return "the exchange rate service was asked too often; next request in " + err.wait.String()
}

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

type gap struct {
	at   time.Time
	from date.Date
}

// earliest is where the rates begin. No date before it is accepted.
var earliest = date.Of(date.FirstInput, 1, 1)

// Fetcher keeps the stored rates up to date.
type Fetcher struct {
	store *store.Store
	http  *http.Client
	now   func() time.Time
	zone  *time.Location
	// Failed is when a currency couldn't be fetched.
	failed map[string]time.Time
	// Gaps is when the service had no rates for some days, and from when on they
	// were needed.
	gaps map[string]gap
	// Behind is when the service didn't have the newest days.
	behind map[string]time.Time
	// PausedUntil is when the service can be asked again.
	pausedUntil time.Time
	wake        chan struct{}
	url         string
	mutex       sync.Mutex
}

// New returns a fetcher for an API address.
func New(st *store.Store, address string, zone *time.Location, now func() time.Time) *Fetcher {
	client := new(http.Client)
	client.Timeout = requestTimeout

	return &Fetcher{
		store:  st,
		http:   client,
		now:    now,
		zone:   zone,
		failed: make(map[string]time.Time),
		gaps: make(
			map[string]gap,
		),
		behind:      make(map[string]time.Time),
		pausedUntil: time.Time{},
		wake:        make(chan struct{}, 1),
		url:         strings.TrimRight(address, "/"),
		mutex:       sync.Mutex{},
	}
}

// Run fetches at the start, every 6 hours, and when Wake is called.
func (fetcher *Fetcher) Run(ctx context.Context, needs func(context.Context) (Needs, error)) {
	for {
		wait := updateEvery

		wanted, err := needs(ctx)
		if err == nil {
			err = caught.Do(func() error { return fetcher.Update(ctx, wanted) })
		}

		if err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "Exchange rates were not updated", slog.Any("error", err))

			wait = retryAfter
			if limited, ok := errors.AsType[*limitedError](err); ok {
				wait = limited.wait
			}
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
// failed a moment ago. While the service can't be asked there are none.
func (fetcher *Fetcher) Missing(needs Needs, ranges map[string]store.RateRange) Needs {
	fetcher.mutex.Lock()
	defer fetcher.mutex.Unlock()

	missing := make(Needs)
	if fetcher.now().Before(fetcher.pausedUntil) {
		return missing
	}

	for currency, from := range needs {
		known, ok := ranges[currency]
		from = max(from, earliest)

		if (!ok || from < known.First) && !fetcher.hasGap(currency, from) &&
			fetcher.now().Sub(fetcher.failed[currency]) > retryAfter {
			missing[currency] = from
		}
	}

	return missing
}

// hasGap reports that the service didn't have these days when it was asked in
// the last day. The mutex is held.
func (fetcher *Fetcher) hasGap(currency string, from date.Date) bool {
	known, ok := fetcher.gaps[currency]

	return ok && from >= known.from && fetcher.now().Sub(known.at) < gapRetryAfter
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

		err = fetcher.extend(ctx, known, max(needs[currency], earliest), today)
		if _, limited := errors.AsType[*limitedError](err); limited {
			failed = append(failed, err)

			break // It counts for every currency.
		}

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

// extend fetches what is missing after and before a known range, ten years at a
// time. Days that the service doesn't have don't stand in the way of others.
func (fetcher *Fetcher) extend(
	ctx context.Context,
	known store.RateRange,
	from, today date.Date,
) error {
	fetcher.mutex.Lock()
	behind := fetcher.now().Sub(fetcher.behind[known.Currency]) < gapRetryAfter
	covered := from >= known.First || fetcher.hasGap(known.Currency, from)
	fetcher.mutex.Unlock()

	var missing error

	if !behind {
		complete, err := fetcher.extendForward(ctx, known, today)
		if err != nil {
			return err
		}

		fetcher.mutex.Lock()

		if complete {
			delete(fetcher.behind, known.Currency)
		} else {
			fetcher.behind[known.Currency] = fetcher.now()
			missing = errNoRates
		}

		fetcher.mutex.Unlock()
	}

	if covered {
		return missing
	}

	complete, err := fetcher.extendBack(ctx, known, from)
	if err != nil {
		return err
	}

	fetcher.mutex.Lock()
	defer fetcher.mutex.Unlock()

	if !complete {
		fetcher.gaps[known.Currency] = gap{at: fetcher.now(), from: from}

		return errNoRates
	}

	delete(fetcher.gaps, known.Currency)

	return missing
}

// extendForward reports whether every day up to today has a rate now. Today's
// can come later in the day.
func (fetcher *Fetcher) extendForward(
	ctx context.Context, known store.RateRange, today date.Date,
) (bool, error) {
	complete, newest := true, known.Last

	for last := known.Last; last < today; {
		first := last + 1
		last = min(last+daysPerRequest, today)

		rates, err := fetcher.fetch(ctx, known.Currency, first, last)
		if err != nil {
			return false, err
		}

		for _, rate := range rates {
			complete = complete && rate.Date.Sub(newest) <= margin+1
			newest = rate.Date
		}
	}

	return complete && today.Sub(newest) <= margin, nil
}

// extendBack reports whether every day from a day on has a rate now. What the
// service has is stored in any case.
func (fetcher *Fetcher) extendBack(
	ctx context.Context, known store.RateRange, from date.Date,
) (bool, error) {
	complete, oldest := true, known.First

	for first := known.First; first > from-margin; {
		last := first - 1
		first = max(first-daysPerRequest, from-margin)

		rates, err := fetcher.fetch(ctx, known.Currency, first, last)
		if err != nil {
			return false, err
		}

		if len(rates) == 0 {
			break // There is nothing from before either.
		}

		for _, rate := range slices.Backward(rates) {
			complete = complete && oldest.Sub(rate.Date) <= margin+1
			oldest = rate.Date
		}
	}

	return complete && oldest <= from, nil
}

type entry struct {
	Date  string      `json:"date"`
	Base  string      `json:"base"`
	Quote string      `json:"quote"`
	Rate  json.Number `json:"rate"`
}

// fetch stores the rates that the service has for some days and returns them by
// date.
func (fetcher *Fetcher) fetch(
	ctx context.Context, currency string, first, last date.Date,
) ([]store.Rate, error) {
	if wait := fetcher.pause(); wait > 0 {
		return nil, &limitedError{wait: wait}
	}

	rates, err := fetcher.request(ctx, currency, first, last)
	if err != nil {
		return nil, err
	}

	slices.SortFunc(rates, func(left, right store.Rate) int {
		return cmp.Compare(left.Date, right.Date)
	})

	err = fetcher.store.Write(ctx, func(ctx context.Context, tx *store.Tx) error {
		return tx.SaveRates(ctx, rates)
	})
	if err != nil {
		return nil, fmt.Errorf("save rates: %w", err)
	}

	slog.InfoContext(
		ctx, "Exchange rates stored",
		slog.String("currency", currency),
		slog.Int("count", len(rates)),
	)

	return rates, nil
}

// pause returns how long the service can't be asked yet.
func (fetcher *Fetcher) pause() time.Duration {
	fetcher.mutex.Lock()
	defer fetcher.mutex.Unlock()

	return fetcher.pausedUntil.Sub(fetcher.now())
}

// startPause reads a Retry-After header, in seconds or as a time, and returns
// how long to wait.
func (fetcher *Fetcher) startPause(header string) time.Duration {
	now, wait := fetcher.now(), usualPause
	seconds, noNumber := strconv.Atoi(header)
	at, noTime := http.ParseTime(header)

	switch {
	case noNumber == nil:
		wait = time.Duration(min(seconds, int(longestPause.Seconds()))) * time.Second
	case noTime == nil:
		wait = at.Sub(now)
	}

	wait = min(max(wait, time.Second), longestPause)

	fetcher.mutex.Lock()
	defer fetcher.mutex.Unlock()

	fetcher.pausedUntil = now.Add(wait)

	return wait
}

func (fetcher *Fetcher) refusal(response *http.Response) error {
	switch response.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusTooManyRequests:
		return &limitedError{wait: fetcher.startPause(response.Header.Get("Retry-After"))}
	default:
		return fmt.Errorf("%w: status %d", errResponse, response.StatusCode)
	}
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

	err = fetcher.refusal(response)
	if err != nil {
		return nil, err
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
