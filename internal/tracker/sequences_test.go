//nolint:forcetypeassert // A wrong shape fails the test.
package tracker

import (
	"testing"
)

func TestResumingWithAWrongPriceIsRefused(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("plan", `{"name":"Plan","amount":"100","interval_unit":"month",
		"first_charge_on":"2026-01-05","ends_on":"2026-04-05"}`)

	for input, message := range map[string]string{
		`"amount":"125.001"`:           "amount",
		`"currency":"LIRA"`:            "ISO 4217",
		`"interval_count":0`:           "interval_count",
		`"kind":"fixed","amount":null`: "amount is required",
	} {
		fixture.refuse(OpResumeSubscription, `{"id":"{plan}",`+input+`}`, message)
	}

	fixture.check(fixture.must("get_subscription", `{"id":"{plan}"}`),
		map[string]any{"subscription.status": "ended", "subscription.prices.len": 1})
}

func TestCallingOffAResumptionWhateverTheNotice(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("plan", `{"name":"Plan","amount":"100","interval_unit":"month","notice_days":30,
		"first_charge_on":"2026-01-05","ends_on":"2026-10-05"}`)
	fixture.must(OpResumeSubscription, `{"id":"{plan}","first_charge_on":"2027-01-05"}`)
	fixture.check(fixture.must(OpEndSubscription, `{"id":"{plan}"}`), map[string]any{
		"ends_on": "2026-10-05", "still_charged.len": 0, "subscription.status": "ended",
		"subscription.next_charge": nil,
	})
}

func TestEndingATenYearPlan(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("plan", `{"name":"Plan","amount":"1000","interval_unit":"year","interval_count":10,
		"notice_days":30,"first_charge_on":"2017-01-20"}`)
	fixture.check(fixture.must("get_subscription", `{"id":"{plan}"}`), map[string]any{
		"subscription.cancel_by": "2036-12-21", "subscription.cancel_avoids": "2037-01-20",
	})
	fixture.check(fixture.must(OpEndSubscription, `{"id":"{plan}"}`), map[string]any{
		"ends_on": "2037-01-20", "still_charged.len": 1, "still_charged.0.date": "2027-01-20",
	})

	// Paid early, the next charge is more than ten years away.
	fixture.add(
		"early",
		`{"name":"Early","amount":"1000","interval_unit":"year","interval_count":10,
		"first_charge_on":"2017-01-20"}`,
	)
	fixture.must(OpRecordCharges,
		`{"id":"{early}","charges":[{"date":"2026-12-27","amount":"1000","currency":"TRY"}]}`)
	fixture.check(fixture.must("get_subscription", `{"id":"{early}"}`),
		map[string]any{"subscription.next_charge.date": "2037-01-20"})
}

func TestCopiesOfACorrectedCharge(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	refund := func(amount string) string {
		return `{"id":"{aws}","charges":[{"kind":"refund","source":"statement","amount":"` + amount +
			`","currency":"TRY","date":"2026-12-10"`
	}
	fixture.ids["refund"] = at(fixture.must(OpRecordCharges, refund("10")+`}]}`),
		"results.0.charge_ids.0").(string)
	fixture.must(OpUpdateCharge, `{"charge_id":"{refund}","amount":"12"}`)
	fixture.check(fixture.must(OpRecordCharges, refund("10")+`}]}`), map[string]any{
		"changed": false, "results.0.result": "removed before", "results.0.charge_ids.len": 1,
	})
	fixture.must(OpUpdateCharge, `{"charge_id":"{refund}","amount":"10"}`)

	two := fixture.must(OpRecordCharges, refund("10")+`,"copies":2}]}`)
	fixture.check(two, map[string]any{
		"changed":                  true,
		"results.0.charge_ids.len": 2,
		"results.0.charge_ids.0":   fixture.ids["refund"],
	})
	fixture.check(fixture.must(OpRecordCharges, refund("10")+`,"copies":2}]}`),
		map[string]any{"changed": false})
	fixture.check(fixture.must(OpRecordCharges, refund("12")+`}]}`),
		map[string]any{"changed": false, "results.0.result": "removed before"})
}

func TestUndoingAMoveFromARemovedCard(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	fixture.must(OpSavePaymentMethod, `{"name":"New card"}`)
	move := fixture.must(OpMoveSubscriptions, `{"from":"{card}","to":"New card"}`)
	removed := fixture.must(OpRemovePaymentMethod, `{"id":"{card}"}`)
	undoMove := `{"change_id":"` + move["change_id"].(string) + `"}`

	fixture.refuse(opUndo, undoMove, "changed since")
	fixture.check(fixture.must("get_subscription", `{"id":"{spotify}"}`),
		map[string]any{"subscription.paid_with.name": "New card"})

	// With the old card back, the move can be taken back too.
	fixture.must(opUndo, `{"change_id":"`+removed["change_id"].(string)+`"}`)
	fixture.must(opUndo, undoMove)
	fixture.check(fixture.must("get_subscription", `{"id":"{spotify}"}`),
		map[string]any{"subscription.paid_with.name": "Main card"})
}

func TestRepeatingAResumption(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("plan", `{"name":"Plan","amount":"100","interval_unit":"month",
		"first_charge_on":"2026-01-05","ends_on":"2026-04-05"}`)

	resume := `{"id":"{plan}","first_charge_on":"2026-06-05","amount":"120"}`
	fixture.must(OpResumeSubscription, resume)
	fixture.must(OpEndSubscription, `{"id":"{plan}","ends_on":"2026-09-05"}`)
	fixture.check(fixture.must(OpResumeSubscription, resume), map[string]any{
		"changed": false, "subscription.status": "ended", "subscription.ends_on": "2026-09-05",
	})

	// Without a day, an end date ahead is taken back also on the day of a restart.
	fixture.must(OpResumeSubscription, `{"id":"{plan}"}`)
	fixture.must(OpEndSubscription, `{"id":"{plan}","ends_on":"2027-03-28"}`)
	fixture.check(
		fixture.must(OpResumeSubscription, `{"id":"{plan}"}`),
		map[string]any{
			"changed":              true,
			"subscription.status":  "active",
			"subscription.ends_on": nil,
		},
	)
}

func TestUnknownAmountsThatAreDue(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("water", `{"name":"Water","kind":"variable","interval_unit":"month",
		"first_charge_on":"2026-12-30"}`)
	fixture.check(fixture.must("get_overview", `{}`), map[string]any{
		"to_come.minor": float64(0), "to_come_unknown.len": 1, "to_come_unknown.0.name": "Water",
	})
}
