//nolint:forcetypeassert // A wrong shape fails the test.
package tracker

import (
	"context"
	"testing"

	"github.com/zekihan/subscription-tracker/internal/rates"
	"github.com/zekihan/subscription-tracker/internal/store"
)

func TestResumingAtTheLastPrice(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("plan", `{"name":"Plan","amount":"100","interval_unit":"month",
		"first_charge_on":"2026-01-05"}`)
	fixture.must(OpChangePrice, `{"id":"{plan}","amount":"200","from":"2026-06-05"}`)
	fixture.must(OpEndSubscription, `{"id":"{plan}","ends_on":"2026-04-05"}`)
	fixture.check(
		fixture.must(OpResumeSubscription, `{"id":"{plan}","first_charge_on":"2026-12-20"}`),
		map[string]any{"subscription.price.amount.text": "100,00 TRY"},
	)

	// A trial that ended before it cost anything goes on at the price after it.
	fixture.add("trial", `{"name":"Trial","amount":"50","interval_unit":"month",
		"trial_started_on":"2026-10-01","first_charge_on":"2026-11-01","ends_on":"2026-10-20"}`)
	fixture.check(
		fixture.must(OpResumeSubscription, `{"id":"{trial}","first_charge_on":"2026-10-25"}`),
		map[string]any{"subscription.price.amount.text": "50,00 TRY"},
	)
}

func TestCallingOffAResumption(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("plan", `{"name":"Plan","amount":"100","interval_unit":"month",
		"first_charge_on":"2026-01-05","ends_on":"2027-02-05"}`)
	fixture.must(OpResumeSubscription, `{"id":"{plan}","first_charge_on":"2027-05-05"}`)
	fixture.check(fixture.must(OpEndSubscription, `{"id":"{plan}"}`), map[string]any{
		"ends_on": "2027-02-05", "still_charged.len": 1, "subscription.ends_on": "2027-02-05",
		"subscription.status": "ending", "changed": true,
	})
	fixture.check(fixture.must(OpResumeSubscription, `{"id":"{plan}"}`), map[string]any{
		"subscription.ends_on": nil, "subscription.status": "active",
	})

	fixture.add("paused", `{"name":"Paused","amount":"100","interval_unit":"month",
		"first_charge_on":"2026-01-05","ends_on":"2026-10-05"}`)
	fixture.must(OpResumeSubscription, `{"id":"{paused}","first_charge_on":"2027-03-05"}`)
	fixture.check(fixture.must(OpEndSubscription, `{"id":"{paused}"}`), map[string]any{
		"ends_on": "2026-10-05", "still_charged.len": 0, "subscription.status": "ended",
	})
	fixture.check(fixture.must("list_history", `{"limit":1}`),
		map[string]any{"changes.0.text": "Paused: ended on 5 October"})
}

func TestChangeIDOfARepeatedRequest(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	line := `{"id":"{aws}","charges":[
		{"source":"statement","amount":"242.38","currency":"TRY","date":"2026-12-04"}]}`
	first := fixture.must(OpRecordCharges, line)

	reordered := `{"charges":[
		{"date":"2026-12-04","currency":"TRY","amount":"242.38","source":"statement"}],"id":"{aws}"}`
	fixture.check(fixture.must(OpRecordCharges, reordered),
		map[string]any{"changed": false, "change_id": first["change_id"]})

	// Something else that is there already isn't that change.
	fixture.check(fixture.must(OpRecordCharges, `{"id":"{aws}","charges":[
		{"amount":"4.10","currency":"USD","date":"2026-10-03"}]}`),
		map[string]any{"changed": false, "change_id": nil})
}

func TestRepeatOfAPairedReceipt(t *testing.T) {
	t.Parallel()

	for _, on := range []string{"2026-12-04", "2026-12-07"} {
		t.Run(on, func(t *testing.T) {
			t.Parallel()

			fixture := newApp(t)
			fixture.add("plan", `{"name":"Plan","kind":"variable","interval_unit":"month",
				"first_charge_on":"2026-12-01"}`)

			both := fixture.must(OpRecordCharges, `{"id":"{plan}","charges":[
				{"kind":"extra","date":"2026-12-05","amount":"10","currency":"TRY"},
				{"kind":"extra","date":"2026-12-06","amount":"12","source":"statement"}]}`)
			fixture.ids["receipt"] = at(both, "results.0.charge_ids.0").(string)
			fixture.ids["line"] = at(both, "results.1.charge_ids.0").(string)
			fixture.must(OpDecideCharge,
				`{"charge_id":"{receipt}","other_id":"{line}","answer":"pair"}`)

			mail := `{"id":"{plan}","charges":[
				{"kind":"extra","date":"` + on + `","amount":"10","currency":"TRY"}]}`
			fixture.check(fixture.must(OpRecordCharges, mail),
				map[string]any{"results.0.result": ResultRepeat, "now_waiting.len": 0})
			fixture.check(fixture.must(OpRecordCharges, mail),
				map[string]any{"changed": false, "results.0.result": ResultAlreadyRecorded})
			fixture.check(fixture.must("monthly_costs", `{}`),
				map[string]any{"actual_total.minor": float64(1200), "months.0.charges.len": 1})
			fixture.check(fixture.must("get_subscription", `{"id":"{plan}"}`), map[string]any{
				"subscription.charges.0.receipt.id":     fixture.ids["receipt"],
				"subscription.charges.0.statement.id":   fixture.ids["line"],
				"subscription.charges.0.repeats.0.date": on,
			})
		})
	}
}

func TestCorrectingOneOfAPair(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	line := fixture.must(OpRecordCharges, `{"id":"{aws}","charges":[
		{"source":"statement","amount":"268","currency":"TRY","date":"2026-12-04"}]}`)
	fixture.ids["waits"] = at(line, "now_waiting.0.receipt.id").(string)
	fixture.ids["line"] = at(line, "results.0.charge_ids.0").(string)
	fixture.must(OpDecideCharge, `{"charge_id":"{waits}","answer":"pair","other_id":"{line}"}`)

	// Two receipts can't be one charge, so that answer goes.
	fixture.must(OpUpdateCharge,
		`{"charge_id":"{line}","source":"receipt","amount":"14","currency":"USD"}`)
	aws := fixture.must("get_subscription", `{"id":"{aws}"}`)
	fixture.check(aws, map[string]any{
		"subscription.charges.0.amount.currency": "USD", "subscription.charges.0.statement": nil,
		"subscription.charges.0.cost.text": "700,00 TRY", "subscription.charges.0.state": "waiting",
	})
}

// lateRates never answers in time and looks at what is needed when it is woken.
type lateRates struct {
	needs func() rates.Needs
	woken rates.Needs
}

func (source *lateRates) Missing(
	needs rates.Needs, ranges map[string]store.RateRange,
) rates.Needs {
	return (&fakeRates{store: nil, known: nil, calls: 0}).Missing(needs, ranges)
}

func (source *lateRates) Update(
	context.Context,
	rates.Needs,
) error {
	return context.DeadlineExceeded
}

func (source *lateRates) Wake() { source.woken = source.needs() }

func TestLateRatesAreAskedForAgain(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	source := &lateRates{
		woken: nil,
		needs: func() rates.Needs {
			needs, err := fixture.Needs(t.Context())
			if err != nil {
				t.Error(err)
			}

			return needs
		},
	}
	fixture.rates = source

	fixture.add("app", `{"name":"App","amount":"10","currency":"EUR","interval_unit":"month",
		"first_charge_on":"2026-12-05"}`)

	if _, ok := source.woken["EUR"]; !ok {
		t.Errorf("woken before the change was there to be seen: %v", source.woken)
	}
}

func TestResumingWithANewPriceBeforeTheEnd(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	fixture.must(OpEndSubscription, `{"id":"{spotify}","ends_on":"2027-03-05"}`)
	fixture.check(
		fixture.must(OpChangePrice, `{"id":"{spotify}","amount":"119.90","from":"2027-01-05"}`),
		map[string]any{
			"subscription.status": "ending", "subscription.ends_on": "2027-03-05",
		},
	)
	fixture.check(fixture.must(OpResumeSubscription, `{"id":"{spotify}"}`), map[string]any{
		"subscription.status": "active", "subscription.ends_on": nil, "changed": true,
	})
	fixture.check(fixture.must("get_subscription", `{"id":"{spotify}"}`), map[string]any{
		"subscription.prices.0.amount.text": "119,90 TRY", "subscription.prices.0.applies": true,
	})
}

func TestChangingTheFirstPaymentAfterATrial(t *testing.T) {
	t.Parallel()

	for _, when := range []string{`"first_charge_on":"2027-01-05"`, `"from":"2027-01-01"`} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()

			fixture := newApp(t)
			fixture.add("trial", `{"name":"Trial","amount":"10","interval_unit":"month",
				"trial_started_on":"2026-12-15","first_charge_on":"2027-01-05"}`)

			input := `{"id":"{trial}","amount":"12",` + when + `}`
			first := fixture.must(OpChangePrice, input)
			fixture.check(first, map[string]any{
				"changed": true, "price.first_charge_on": "2027-01-05",
			})
			fixture.check(fixture.must(OpChangePrice, input), map[string]any{
				"changed": false, "change_id": first["change_id"],
			})

			fixture.now = fixture.now.AddDate(0, 1, 4)
			fixture.check(fixture.must("monthly_costs", `{"from":"2027-01","to":"2027-01"}`),
				map[string]any{
					"months.0.charges.len": 1, "months.0.charges.0.date": "2027-01-05",
					"actual_total.minor": float64(1200),
				})
		})
	}
}

func TestCanceledTrialWithoutARate(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("trial", `{"name":"Editor","amount":"20","currency":"EUR","interval_unit":"month",
		"trial_started_on":"2026-12-20","first_charge_on":"2027-01-20"}`)
	fixture.check(fixture.must(OpEndSubscription, `{"id":"{trial}"}`), map[string]any{
		"subscription.estimated_monthly.minor": float64(0), "subscription.unknown": nil,
	})
	fixture.check(fixture.must("get_overview", `{}`), map[string]any{
		"unknown.len": 0, "not_converted.len": 0, "so_far.minor": float64(0),
	})
}

func TestAPauseAddedToThePast(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("plan", `{"name":"Plan","amount":"100","interval_unit":"month",
		"first_charge_on":"2026-01-05"}`)
	fixture.must(OpChangePrice, `{"id":"{plan}","amount":"200","from":"2026-09-05"}`)
	fixture.must(OpChangePrice, `{"id":"{plan}","amount":"300","from":"2027-03-05"}`)
	fixture.check(fixture.must(OpEndSubscription, `{"id":"{plan}","ends_on":"2026-03-05"}`),
		map[string]any{"note": nil})

	resume := `{"id":"{plan}","first_charge_on":"2026-06-05"}`
	note := "The price from 5 September 2026 (₺200,00, monthly) applies again. " +
		"The price from 5 March 2027 (₺300,00, monthly) was removed."
	first := fixture.must(OpResumeSubscription, resume)
	fixture.check(first, map[string]any{"changed": true, "note": note})
	fixture.check(fixture.must(OpResumeSubscription, resume),
		map[string]any{"changed": false, "change_id": first["change_id"], "note": note})
	fixture.check(
		fixture.must("monthly_costs", `{"id":"{plan}","from":"2026-01","to":"2026-12"}`),
		map[string]any{
			"months.1.actual.text": "100,00 TRY", "months.2.actual.text": "0,00 TRY",
			"months.4.actual.text": "0,00 TRY", "months.5.actual.text": "100,00 TRY",
			"months.7.actual.text": "100,00 TRY", "months.8.actual.text": "200,00 TRY",
			"months.11.actual.text": "200,00 TRY",
		},
	)
	undone := fixture.must("undo", `{"change_id":"`+first["change_id"].(string)+`"}`)
	fixture.check(fixture.must("get_subscription", `{"id":"{plan}"}`), map[string]any{
		"subscription.prices.len": 3, "subscription.status": "ended",
	})

	// The restart is why September applies again, not the price that goes.
	fixture.must("undo", `{"change_id":"`+undone["change_id"].(string)+`"}`)
	fixture.check(fixture.must("get_subscription", `{"id":"{plan}"}`), map[string]any{
		"subscription.prices.len": 3, "subscription.status": "active",
		"subscription.price.amount.text": "200,00 TRY",
	})
}

func TestNotesAboutEndDates(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("plan", `{"name":"Plan","amount":"100","interval_unit":"month",
		"first_charge_on":"2026-01-05","ends_on":"2026-11-05"}`)

	end := `{"id":"{plan}","ends_on":"2026-03-05"}`
	for _, changed := range []bool{true, false} {
		fixture.check(fixture.must(OpEndSubscription, end), map[string]any{
			"changed": changed, "note": "Its end date was 5 November 2026.",
		})
	}

	// To take a cancellation back is what was asked for.
	fixture.must(OpEndSubscription, `{"id":"{plan}","ends_on":"2027-03-05"}`)
	fixture.check(fixture.must(OpResumeSubscription, `{"id":"{plan}"}`),
		map[string]any{"changed": true, "note": nil})

	// Calling off a restart takes what was planned after it along.
	fixture.must(OpEndSubscription, `{"id":"{plan}","ends_on":"2026-10-05"}`)
	fixture.must(OpResumeSubscription, `{"id":"{plan}","first_charge_on":"2027-02-05"}`)
	fixture.check(fixture.must(OpEndSubscription, `{"id":"{plan}"}`), map[string]any{
		"ends_on": "2026-10-05",
		"note":    "The price from 5 February 2027 (₺100,00, monthly) was removed.",
	})
}

func TestRemovingTheOnlyPriceThatApplied(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("plan", `{"name":"Plan","amount":"200","interval_unit":"month",
		"first_charge_on":"2026-06-01"}`)
	added := fixture.must(OpChangePrice, `{"id":"{plan}","amount":"100","from":"2026-01-01"}`)
	fixture.ids["january"] = at(added, "price.id").(string)
	fixture.must(OpEndSubscription, `{"id":"{plan}","ends_on":"2026-04-01"}`)

	fixture.refuse(OpRemovePrice, `{"price_id":"{january}"}`, "would start again")
	fixture.refuse("undo", `{"change_id":"`+added["change_id"].(string)+`"}`, "changed since")
	fixture.check(fixture.must("get_subscription", `{"id":"{plan}"}`),
		map[string]any{"subscription.status": "ended"})
}

func TestRemovingThePriceBeforeAPlannedRestart(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("plan", `{"name":"Plan","amount":"100","interval_unit":"month",
		"first_charge_on":"2026-01-05","ends_on":"2026-03-05"}`)
	fixture.must(OpResumeSubscription, `{"id":"{plan}","first_charge_on":"2027-02-05"}`)
	plan := fixture.must("get_subscription", `{"id":"{plan}"}`)
	fixture.ids["january"] = at(plan, "subscription.prices.1.id").(string)
	fixture.check(fixture.must(OpRemovePrice, `{"price_id":"{january}"}`), map[string]any{
		"subscription.status": "active", "subscription.ends_on": nil,
	})
	fixture.check(fixture.must(OpEndSubscription, `{"id":"{plan}"}`), map[string]any{
		"subscription.status": "ended", "subscription.price.first_charge_on": "2027-02-05",
	})
}
