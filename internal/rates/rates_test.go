package rates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/store"
)

// service answers like the Frankfurter API, up to a last day.
type service struct {
	// Without holds days that the service has no rate for.
	without func(on date.Date) bool
	// RetryAfter is sent with a status.
	retryAfter string
	requests   []url.Values
	status     int
	last       date.Date
	empty      bool
}

func (api *service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	api.requests = append(api.requests, query)

	if api.status != 0 {
		if api.retryAfter != "" {
			w.Header().Set("Retry-After", api.retryAfter)
		}

		http.Error(w, `{"status":422}`, api.status)

		return
	}

	from, _ := date.Parse(query.Get("from"))
	to, _ := date.Parse(query.Get("to"))
	rows := []string{}

	for on := from; on <= min(to, api.last) && !api.empty; on++ {
		if api.without != nil && api.without(on) {
			continue
		}

		rows = append(rows, fmt.Sprintf(
			`{"date":%q,"base":%q,"quote":"TRY","rate":%d.%02d}`,
			on,
			query.Get("base"),
			40,
			on.Day(),
		))
	}

	fmt.Fprintf(w, "[%s]", strings.Join(rows, ",")) //nolint:gosec // Only a test sees it.
}

func setup(t *testing.T, answers *service, now *time.Time) (*Fetcher, *store.Store) {
	t.Helper()

	server := httptest.NewServer(answers)
	t.Cleanup(server.Close)

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "tracker.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = st.Close() })

	return New(st, server.URL, time.UTC, func() time.Time { return *now }), st
}

func ranges(t *testing.T, st *store.Store) map[string]store.RateRange {
	t.Helper()

	var found map[string]store.RateRange

	err := st.Read(t.Context(), func(ctx context.Context, tx *store.Tx) error {
		var err error

		found, err = tx.RateRanges(ctx)

		return err //nolint:wrapcheck // The test prints it.
	})
	if err != nil {
		t.Fatal(err)
	}

	return found
}

func day(text string) date.Date {
	parsed, err := date.Parse(text)
	if err != nil {
		panic(text)
	}

	return parsed
}

func TestUpdateFetchesOnlyWhatIsMissing(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.December, 28, 9, 0, 0, 0, time.UTC)
	answers := &service{
		last:     day("2026-12-27"),
		requests: nil,
		status:   0, retryAfter: "",
		empty:   false,
		without: nil,
	}
	fetcher, st := setup(t, answers, &now)

	needs := Needs{}
	needs.Add("TRY", day("2020-01-01"))
	needs.Add("EUR", day("2010-10-01"))
	needs.Add("EUR", day("2025-11-01"))

	err := fetcher.Update(t.Context(), needs)
	if err != nil {
		t.Fatal(err)
	}

	// Two requests for the euro, ten years at a time, and one for the dollar.
	if len(answers.requests) != 3 {
		t.Fatalf("requests: %v", answers.requests)
	}

	for _, request := range answers.requests {
		names := make([]string, 0, len(request))
		for name := range request {
			names = append(names, name)
		}

		slices.Sort(names)

		if !slices.Equal(names, []string{"base", "from", "quotes", "to"}) {
			t.Errorf("a request contains more than currencies and dates: %v", request)
		}
	}

	// Today's rate isn't there yet, so today is asked for again.
	want := store.RateRange{Currency: "EUR", First: day("2010-09-24"), Last: day("2026-12-27")}
	if got := ranges(t, st)["EUR"]; got != want {
		t.Errorf("range = %+v, want %+v", got, want)
	}

	answers.requests, answers.last = nil, day("2026-12-28")

	for range 2 {
		err = fetcher.Update(t.Context(), needs)
		if err != nil {
			t.Fatal(err)
		}
	}

	if len(answers.requests) != 2 || answers.requests[0].Get("from") != "2026-12-28" {
		t.Errorf("later requests: %v", answers.requests)
	}

	age, known, err := fetcher.Age(t.Context())
	if err != nil || !known || age != 9*time.Hour {
		t.Errorf("age = %s, %v, %v", age, known, err)
	}
}

func TestUpdateReportsFailures(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.December, 28, 9, 0, 0, 0, time.UTC)
	answers := &service{
		last: day(
			"2026-12-28",
		),
		requests: nil,
		status:   http.StatusUnprocessableEntity,

		retryAfter: "",
		empty:      false,
		without:    nil,
	}
	fetcher, st := setup(t, answers, &now)
	needs := Needs{"EUR": day("2026-12-01")}

	if missing := fetcher.Missing(needs, ranges(t, st)); len(missing) != 1 {
		t.Errorf("missing = %v", missing)
	}

	if fetcher.Update(t.Context(), needs) == nil {
		t.Error("a refused request is no failure")
	}

	if missing := fetcher.Missing(needs, ranges(t, st)); len(missing) != 0 {
		t.Errorf("a currency that failed a moment ago is asked for again: %v", missing)
	}

	now = now.Add(retryAfter + time.Second)

	if missing := fetcher.Missing(needs, ranges(t, st)); len(missing) != 1 {
		t.Errorf("it is never tried again: %v", missing)
	}

	answers.status, answers.empty = 0, true

	if fetcher.Update(t.Context(), needs) == nil {
		t.Error("no rates at all are no failure")
	}

	_, known, err := fetcher.Age(t.Context())
	if known || err != nil {
		t.Errorf("age without rates: %v, %v", known, err)
	}
}

func TestRejectsOtherAnswers(t *testing.T) {
	t.Parallel()

	for _, body := range []string{
		`{}`, `[{"date":"2026-11-01","base":"USD","quote":"TRY","rate":50}]`,
		`[{"date":"2026-12-28","base":"EUR","quote":"TRY","rate":50}]`,
		`[{"date":"2026-12-28","base":"USD","quote":"TRY","rate":0}]`,
		`[{"date":"2026-12-28","base":"USD","quote":"TRY","rate":1e999999999}]`,
		`[{"date":"soon","base":"USD","quote":"TRY","rate":50}]`,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(body))
		}))
		fetcher := New(nil, server.URL, time.UTC, time.Now)

		_, err := fetcher.request(t.Context(), "USD", day("2026-12-20"), day("2026-12-28"))
		if err == nil {
			t.Errorf("accepted %s", body)
		}

		server.Close()
	}

	var small entry

	err := json.Unmarshal([]byte(`{"rate":5.0e-05}`), &small)
	if err != nil || small.Rate.String() != "5.0e-05" {
		t.Errorf("small rates come with an exponent: %v, %v", small.Rate, err)
	}
}

func TestRunWakes(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.December, 28, 9, 0, 0, 0, time.UTC)
	answers := &service{
		last:     day("2026-12-28"),
		requests: nil,
		status:   0, retryAfter: "",
		empty:   false,
		without: nil,
	}
	fetcher, _ := setup(t, answers, &now)
	asked := make(chan struct{})

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	go fetcher.Run(ctx, func(context.Context) (Needs, error) {
		asked <- struct{}{}

		return Needs{}, nil
	})

	<-asked
	fetcher.Wake()

	select {
	case <-asked:
	case <-time.After(5 * time.Second):
		t.Fatal("Wake did nothing")
	}
}

func TestAPastRangeWithoutRatesIsNotCovered(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.December, 28, 9, 0, 0, 0, time.UTC)
	today := day("2026-12-28")
	answers := &service{
		last:       today,
		requests:   nil,
		status:     0,
		retryAfter: "",
		empty:      false,
		without:    nil,
	}
	fetcher, st := setup(t, answers, &now)

	err := fetcher.Update(t.Context(), Needs{"EUR": day("2026-12-01")})
	if err != nil {
		t.Fatal(err)
	}

	needs := Needs{"EUR": day("2026-03-01")}
	answers.empty = true

	if fetcher.Update(t.Context(), needs) == nil {
		t.Error("an empty answer is no failure")
	}

	if got := ranges(t, st)["EUR"]; got.First != day("2026-11-24") || got.Last != today {
		t.Errorf("the rates that were there are %+v", got)
	}

	// The next run and the next changes leave it alone, but not for good.
	answers.requests, now = nil, now.Add(time.Hour)

	err = fetcher.Update(t.Context(), needs)
	if err != nil || len(answers.requests) != 0 {
		t.Errorf("asked again after an hour: %v, %v", answers.requests, err)
	}

	if missing := fetcher.Missing(needs, ranges(t, st)); len(missing) != 0 {
		t.Errorf("a change asks again after an hour: %v", missing)
	}

	if missing := fetcher.Missing(
		Needs{"EUR": day("2026-02-01")}, ranges(t, st),
	); len(missing) != 1 {
		t.Error("an earlier date isn't asked for")
	}

	answers.empty, now = false, now.Add(23*time.Hour)

	if missing := fetcher.Missing(needs, ranges(t, st)); len(missing) != 1 {
		t.Error("it is never asked for again")
	}

	err = fetcher.Update(t.Context(), needs)
	if err != nil {
		t.Fatal(err)
	}

	if got := ranges(t, st)["EUR"]; got.First != day("2026-02-22") {
		t.Errorf("then it is there: %+v", got)
	}
}

func TestIncompleteAnswers(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, from  string
		first, last string // The days without a rate.
		complete    bool
	}{
		{"a week without rates", "2024-06-01", "2026-05-03", "2026-05-09", true},
		{"eight days", "2024-06-01", "2026-05-03", "2026-05-10", false},
		{"across two requests", "2010-01-01", "2016-12-20", "2017-01-05", false},
		{"no rates in the beginning", "2024-06-01", "2020-01-01", "2024-12-31", false},
		{"only before they are needed", "2024-06-01", "2020-01-01", "2024-05-31", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			now := time.Date(2026, time.December, 28, 9, 0, 0, 0, time.UTC)
			answers := &service{
				last: day("2026-12-28"), requests: nil, status: 0, retryAfter: "", empty: false,
				without: func(on date.Date) bool {
					return on >= day(test.first) && on <= day(test.last)
				},
			}
			fetcher, st := setup(t, answers, &now)
			needs := Needs{"EUR": day(test.from)}

			err := fetcher.Update(t.Context(), needs)
			if (err == nil) != test.complete {
				t.Errorf("answered %v", err)
			}

			covered := ranges(t, st)["EUR"].First <= needs["EUR"]
			if covered != test.complete {
				t.Errorf("covered = %v", covered)
			}
		})
	}
}

func TestADateFromAProgramWithoutOne(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.December, 28, 9, 0, 0, 0, time.UTC)
	answers := &service{
		last: day(
			"2026-12-28",
		),
		requests:   nil,
		status:     0,
		retryAfter: "",
		empty:      false,
		without:    nil,
	}
	fetcher, st := setup(t, answers, &now)

	err := fetcher.Update(t.Context(), Needs{"EUR": day("1970-01-01")})
	if err != nil {
		t.Fatal(err)
	}

	if got := ranges(t, st)["EUR"]; got.First != day("1999-12-25") {
		t.Errorf("rates from %s on", got.First)
	}

	if missing := fetcher.Missing(
		Needs{"EUR": day("1970-01-01")},
		ranges(t, st),
	); len(
		missing,
	) != 0 {
		t.Errorf("missing = %v", missing)
	}
}

func TestHowLongToWait(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.December, 28, 9, 0, 0, 0, time.UTC)

	for header, want := range map[string]time.Duration{
		"15": 15 * time.Second, "": time.Minute, "soon": time.Minute, "0": time.Second,
		"-5": time.Second, "7200": 2 * time.Hour, "86400": 6 * time.Hour,
		now.Add(90 * time.Second).Format(http.TimeFormat): 90 * time.Second,
	} {
		fetcher := New(nil, "", time.UTC, func() time.Time { return now })
		if got := fetcher.startPause(header); got != want || fetcher.pause() != want {
			t.Errorf("Retry-After: %q: %s, want %s", header, got, want)
		}
	}
}

func TestAskedTooOften(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.December, 28, 9, 0, 0, 0, time.UTC)
	answers := &service{
		last: day("2026-12-28"), requests: nil, status: http.StatusTooManyRequests,
		retryAfter: "15", empty: false, without: nil,
	}
	fetcher, st := setup(t, answers, &now)
	needs := Needs{"EUR": day("2016-01-01"), "JPY": day("2016-01-01")}

	// The second time nothing is asked at all.
	for range 2 {
		limited, ok := errors.AsType[*limitedError](fetcher.Update(t.Context(), needs))
		if !ok || limited.wait != 15*time.Second || len(answers.requests) != 1 {
			t.Fatalf("answered %v after %d requests", limited, len(answers.requests))
		}
	}

	// A change that needs these rates is saved without waiting for them.
	now = now.Add(14 * time.Second)

	missing := fetcher.Missing(needs, ranges(t, st))
	if len(missing) != 0 {
		t.Errorf("asks for %v too early", missing)
	}

	now, answers.status = now.Add(time.Second), 0

	missing = fetcher.Missing(needs, ranges(t, st))
	if len(missing) != 2 {
		t.Errorf("then only %v is missing", missing)
	}

	err := fetcher.Update(t.Context(), needs)
	if err != nil {
		t.Fatal(err)
	}

	missing = fetcher.Missing(needs, ranges(t, st))
	if len(missing) != 0 {
		t.Errorf("still missing: %v", missing)
	}
}

func TestRunTriesAgainWhenItMay(t *testing.T) {
	t.Parallel()

	asked := make(chan struct{}, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "1")
		http.Error(w, "{}", http.StatusTooManyRequests)

		select {
		case asked <- struct{}{}:
		default:
		}
	}))
	t.Cleanup(server.Close)

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "tracker.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = st.Close() })

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	go New(st, server.URL, time.UTC, time.Now).Run(ctx, func(context.Context) (Needs, error) {
		return Needs{}, nil
	})

	for range 2 {
		select {
		case <-asked:
		case <-time.After(10 * time.Second):
			t.Fatal("it isn't tried again")
		}
	}
}

func TestOlderRatesWhileTheNewestAreMissing(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.December, 1, 9, 0, 0, 0, time.UTC)
	answers := &service{
		last: day("2026-12-01"), requests: nil, status: 0, retryAfter: "", empty: false,
		without: nil,
	}
	fetcher, st := setup(t, answers, &now)

	err := fetcher.Update(t.Context(), Needs{"USD": day("2026-11-01")})
	if err != nil {
		t.Fatal(err)
	}

	now, answers.requests = now.Add(27*24*time.Hour), nil
	needs := Needs{"USD": day("2024-03-01")}

	if fetcher.Update(t.Context(), needs) == nil {
		t.Error("four weeks without rates are no failure")
	}

	if got := ranges(t, st)["USD"]; got.First != day("2024-02-23") ||
		got.Last != day("2026-12-01") || len(answers.requests) != 2 {
		t.Errorf("%+v after %d requests", got, len(answers.requests))
	}

	// The newest days are asked for again a day later.
	for _, step := range []struct {
		after    time.Duration
		requests int
	}{{time.Hour, 0}, {23 * time.Hour, 1}} {
		now, answers.requests = now.Add(step.after), nil

		err = fetcher.Update(t.Context(), needs)
		if (err != nil) != (step.requests > 0) || len(answers.requests) != step.requests {
			t.Errorf("%s later: %v after %d requests", step.after, err, len(answers.requests))
		}
	}

	now, answers.last = now.Add(24*time.Hour), day("2026-12-30")

	err = fetcher.Update(t.Context(), needs)
	if got := ranges(t, st)["USD"]; err != nil || got.Last != day("2026-12-30") {
		t.Errorf("then they are there: %+v, %v", got, err)
	}
}
