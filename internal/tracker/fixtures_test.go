//nolint:exhaustruct_v5,forcetypeassert,wrapcheck,prealloc // A wrong shape fails the test.
package tracker

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/rates"
	"github.com/zekihan/subscription-tracker/internal/store"
)

// app is the service at 28 December 2026, with 1 USD at 50 TRY on every date.
type app struct {
	*Service

	t     *testing.T
	store *store.Store
	now   time.Time
	ids   map[string]string
}

// fakeRates stores one rate for every day, for the currencies it knows.
type fakeRates struct {
	store *store.Store
	known map[string]string
	calls int
}

func (source *fakeRates) Missing(
	needs rates.Needs, ranges map[string]store.RateRange,
) rates.Needs {
	missing := make(rates.Needs)

	for currency, from := range needs {
		if known, ok := ranges[currency]; !ok || from < known.First {
			missing[currency] = from
		}
	}

	return missing
}

func (source *fakeRates) Update(ctx context.Context, needs rates.Needs) error {
	source.calls++

	// The race detector makes this slower than the service waits for rates.
	ctx = context.WithoutCancel(ctx)

	return source.store.Write(ctx, func(ctx context.Context, tx *store.Tx) error {
		for currency, from := range needs {
			rate, ok := source.known[currency]
			if !ok {
				continue
			}

			var rows []store.Rate

			last := day("2028-12-31")
			for on := from - 7; on <= last; on++ {
				rows = append(rows, store.Rate{Currency: currency, Date: on, Rate: rate})
			}

			err := tx.SaveRates(ctx, rows, store.RateRange{
				Currency: currency, First: from - 7, Last: last,
			})
			if err != nil {
				return err
			}
		}

		return nil
	})
}

func (source *fakeRates) Wake() {}

func day(text string) date.Date {
	parsed, err := date.Parse(text)
	if err != nil {
		panic(text)
	}

	return parsed
}

func newApp(t *testing.T) *app {
	t.Helper()

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "tracker.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = st.Close() })

	zone, err := time.LoadLocation("Europe/Istanbul")
	if err != nil {
		t.Fatal(err)
	}

	fixture := &app{
		t: t, store: st, now: time.Date(2026, time.December, 28, 9, 0, 0, 0, time.UTC),
		ids: make(map[string]string),
	}
	fixture.Service = NewService(st, zone, func() time.Time { return fixture.now }, &fakeRates{
		store: st, known: map[string]string{"USD": "50", "JPY": "0.25"},
	})

	return fixture
}

// do runs a tool with JSON input as an actor and returns its result as JSON
// values. {name} stands for the ID of a subscription or payment method.
func (fixture *app) do(actor, tool, input string) (map[string]any, error) {
	fixture.t.Helper()

	run, ok := fixture.Writes()[tool]
	if !ok {
		run, ok = fixture.Reads()[tool]
	}

	if !ok {
		fixture.t.Fatalf("no tool %s", tool)
	}

	for name, id := range fixture.ids {
		input = strings.ReplaceAll(input, "{"+name+"}", id)
	}

	output, err := run(WithActor(fixture.t.Context(), actor), json.RawMessage(input))
	if err != nil {
		return nil, err
	}

	encoded, err := json.Marshal(output)
	if err != nil {
		fixture.t.Fatal(err)
	}

	var result map[string]any

	err = json.Unmarshal(encoded, &result)
	if err != nil {
		fixture.t.Fatal(err)
	}

	return result, nil
}

func (fixture *app) must(tool, input string) map[string]any {
	fixture.t.Helper()

	result, err := fixture.do(ActorClaude, tool, input)
	if err != nil {
		fixture.t.Fatalf("%s %s: %v", tool, input, err)
	}

	return result
}

func (fixture *app) refuse(tool, input, message string) {
	fixture.t.Helper()

	result, err := fixture.do(ActorClaude, tool, input)
	if err == nil {
		fixture.t.Errorf("%s %s was accepted: %v", tool, input, result)
	} else if !strings.Contains(err.Error(), message) {
		fixture.t.Errorf("%s %s: %q doesn't say %q", tool, input, err, message)
	}
}

func (fixture *app) add(name, input string) {
	fixture.t.Helper()

	result := fixture.must(OpAddSubscription, input)
	if result["result"] != Added {
		fixture.t.Fatalf("%s: %v", name, result)
	}

	fixture.ids[name] = at(result, "subscription.id").(string)
}

// example records section 6 of the design the way the owner says it.
func example(t *testing.T) *app {
	t.Helper()

	fixture := newApp(t)
	card := fixture.must(OpSavePaymentMethod,
		`{"name":"Main card","last_digits":"1234","expires":"2030-01"}`)
	fixture.ids["card"] = at(card, "payment_method.id").(string)

	fixture.add("spotify", `{"name":"Spotify","amount":"99.90","interval_unit":"month",
		"first_charge_on":"2025-06-05","tags":["family"],"members":["me","Mom","Sister"],
		"paid_with":"{card}"}`)
	fixture.add("netflix", `{"name":"Netflix","amount":"229.90","interval_unit":"month",
		"first_charge_on":"2026-03-14","tags":["Family"],"paid_with":"main card"}`)
	fixture.must(OpChangePrice, `{"id":"{netflix}","amount":"289.90","from":"2026-12-14"}`)
	fixture.add("aws", `{"name":"AWS","kind":"variable","currency":"USD","interval_unit":"month",
		"first_charge_on":"2026-10-03","tags":["homelab"],"statement_names":["AWS EMEA"]}`)
	fixture.must(OpRecordCharges, `{"id":"{aws}","charges":[
		{"amount":"4.10","currency":"USD","date":"2026-10-03"},
		{"amount":"3.80","currency":"USD","date":"2026-11-03"},
		{"amount":4.70,"currency":"usd","date":"2026-12-03"}]}`)
	fixture.add("domain", `{"name":"Domain","amount":"10.44","currency":"USD",
		"interval_unit":"year","first_charge_on":"2025-12-10","tags":["homelab"]}`)
	fixture.add("vpn", `{"name":"VPN","amount":"96","currency":"USD","interval_unit":"year",
		"interval_count":2,"first_charge_on":"2025-02-20","tags":["homelab"],"notice_days":7}`)

	return fixture
}

// at reads a path such as "months.0.actual.text".
func at(value any, path string) any {
	for part := range strings.SplitSeq(path, ".") {
		switch node := value.(type) {
		case map[string]any:
			value = node[part]
		case []any:
			if part == "len" {
				return len(node)
			}

			index, err := strconv.Atoi(part)
			if err != nil || index >= len(node) {
				return nil
			}

			value = node[index]
		default:
			return nil
		}
	}

	return value
}

func (fixture *app) check(result, wants map[string]any) {
	fixture.t.Helper()

	for path, want := range wants {
		if got := at(result, path); got != want {
			fixture.t.Errorf("%s = %v, want %v", path, got, want)
		}
	}
}

func names(list any, field string) string {
	texts := []string{}

	for _, item := range list.([]any) {
		text, _ := at(item, field).(string)
		texts = append(texts, text)
	}

	return strings.Join(texts, ", ")
}
