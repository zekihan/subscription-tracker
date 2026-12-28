//nolint:forcetypeassert,lll // A wrong shape fails the test.
package tracker

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWorkedExample(t *testing.T) {
	t.Parallel()

	fixture := example(t)

	overview := fixture.must("get_overview", `{}`)
	fixture.check(overview, map[string]any{
		"today": "2026-12-28", "month": "2026-12", "so_far.text": "1.146,80 TRY",
		"to_come.text": "0,00 TRY", "estimated_monthly.text": "843,30 TRY",
		"estimated_yearly.text": "10.119,60 TRY", "to_check.len": 0, "missing.len": 0,
		"unknown.len": 0, "not_converted.len": 0, "rates_from": "2026-12-28",
	})

	if got := names(overview["upcoming"], "name"); got != "AWS, Spotify, Netflix, VPN, Domain" {
		t.Errorf("upcoming = %s", got)
	}

	fixture.check(overview, map[string]any{
		"upcoming.0.date": "2027-01-03", "upcoming.0.amount.text": "4,20 USD",
		"upcoming.0.cost.text": "210,00 TRY", "upcoming.0.estimated": true,
		"upcoming.1.cost.text": "99,90 TRY", "upcoming.1.estimated": false,
		"upcoming.3.date": "2027-02-20", "upcoming.3.every": "every 2 years",
		"upcoming.3.cancel_by": "2027-02-13", "upcoming.3.cost.text": "4.800,00 TRY",
		"upcoming.4.date": "2027-12-10", "upcoming.4.amount.text": "10,44 USD",
	})

	fixture.check(fixture.must("get_overview", `{"tag":"Homelab"}`), map[string]any{
		"estimated_monthly.text": "453,50 TRY", "upcoming.len": 3,
	})

	months := fixture.must("monthly_costs", `{"from":"2026-11","to":"2026-12"}`)
	fixture.check(months, map[string]any{
		"months.0.actual.text": "519,80 TRY", "months.0.scheduled": nil,
		"months.1.actual.text": "1.146,80 TRY", "months.1.charges.len": 4,
		"actual_total.text": "1.666,60 TRY",
	})

	aws := fixture.must("monthly_costs", `{"from":"2026-01","to":"2026-12","id":"{aws}"}`)
	fixture.check(aws, map[string]any{"actual_total.text": "630,00 TRY", "months.0.charges": nil})

	coming := fixture.must("monthly_costs", `{"from":"2027-02","to":"2027-02"}`)
	fixture.check(coming, map[string]any{
		"months.0.actual": nil, "months.0.scheduled.text": "5.399,80 TRY",
	})
}

// step is a tool call and what its result has to contain.
type step struct {
	wants map[string]any
	tool  string
	input string
}

func say(tool, input string, wants map[string]any) step {
	return step{tool: tool, input: input, wants: wants}
}

func TestWhatTheOwnerSays(t *testing.T) {
	t.Parallel()

	fixture := example(t)

	for _, step := range []step{
		say("list_subscriptions", `{}`, map[string]any{
			"estimated_monthly.text": "843,30 TRY", "subscriptions.0.name": "AWS",
			"subscriptions.0.statement_names.0": "AWS EMEA", "subscriptions.len": 5,
			"subscriptions.1.members.1": "Mom", "subscriptions.2.tags.0": "family",
			"subscriptions.2.paid_with.label": "Main card 1234",
		}),
		say("list_subscriptions", `{"member":"mom"}`, map[string]any{"subscriptions.len": 1}),
		say("list_subscriptions", `{"paid_with":"{card}"}`, map[string]any{"subscriptions.len": 2}),
		say("list_subscriptions", `{"query":"emea"}`, map[string]any{"subscriptions.0.name": "AWS"}),
		say("list_subscriptions", `{"status":"ended"}`, map[string]any{"subscriptions.len": 0}),
		say("get_subscription", `{"query":"netfl"}`, map[string]any{
			"subscription.prices.0.amount.text": "289,90 TRY", "subscription.prices.len": 2,
			"subscription.charges.0.state": "assumed", "subscription.charges.len": 10,
			"subscription.next_charge.date": "2027-01-14",
		}),
		say("get_subscription", `{"query":"n"}`, map[string]any{"candidates.len": 0, "subscription.name": "Netflix"}),
		say("list_payment_methods", ``, map[string]any{
			"payment_methods.0.subscriptions.0.name": "Netflix",
			"payment_methods.0.expires":              "2030-01",
		}),
		say("upcoming_charges", `{"within_days":0,"tag":"homelab"}`, map[string]any{"upcoming.len": 2}),
		// AWS took 242,38 lira from my card on 4 December.
		say(OpRecordCharges, `{"id":"{aws}","charges":[
			{"source":"statement","amount":"242.38","currency":"TRY","date":"2026-12-04"}]}`, map[string]any{
			"results.0.result": "counted", "results.0.billing_date": "2026-12-03",
			"subscription.estimated_monthly.text": "210,00 TRY", "now_waiting.len": 0,
		}),
		say("get_overview", `{}`, map[string]any{"so_far.text": "1.154,18 TRY"}),
		// The Netflix price of 229,90 actually started on 20 March.
		say("get_subscription", `{"id":"{netflix}"}`, map[string]any{
			"subscription.prices.1.first_charge_on": "2026-03-14",
		}),
		// I canceled Netflix.
		say(OpEndSubscription, `{"id":"{netflix}"}`, map[string]any{
			"ends_on": "2027-01-14", "still_charged.len": 0, "subscription.status": "ending",
		}),
	} {
		fixture.check(fixture.must(step.tool, step.input), step.wants)
	}
}

func TestCorrectedPriceAndUndo(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	netflix := fixture.must("get_subscription", `{"id":"{netflix}"}`)
	fixture.ids["old"] = at(netflix, "subscription.prices.1.id").(string)

	fixture.check(
		fixture.must(OpUpdatePrice, `{"price_id":"{old}","first_charge_on":"2026-03-20"}`),
		map[string]any{"price.first_charge_on": "2026-03-20", "price.billing_day": float64(20)},
	)
	fixture.check(fixture.must("get_subscription", `{"id":"{netflix}"}`), map[string]any{
		"subscription.prices.0.first_charge_on": "2026-12-14",
		"subscription.prices.1.until":           "2026-12-14",
	})

	ended := fixture.must(OpEndSubscription, `{"id":"{netflix}"}`)
	fixture.ids["change"] = ended["change_id"].(string)
	undone := fixture.must("undo", `{"change_id":"{change}"}`)
	fixture.check(
		undone,
		map[string]any{"undone": "Netflix: ends on 14 January 2027", "changed": true},
	)
	fixture.check(fixture.must("get_subscription", `{"id":"{netflix}"}`), map[string]any{
		"subscription.status": "active", "subscription.ends_on": nil,
	})

	again := fixture.must("undo", `{"change_id":"{change}"}`)
	fixture.check(again, map[string]any{"changed": false, "change_id": undone["change_id"]})
}

func TestNewCard(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	fixture.must(OpEndSubscription, `{"id":"{spotify}","ends_on":"2026-12-05"}`)

	card := fixture.must(OpSavePaymentMethod, `{"name":"New card","last_digits":"5678"}`)
	fixture.ids["new"] = at(card, "payment_method.id").(string)

	fixture.check(fixture.must(OpSavePaymentMethod, `{"name":"new card","last_digits":"5678"}`),
		map[string]any{"changed": false, "payment_method.id": fixture.ids["new"]})
	fixture.refuse(OpSavePaymentMethod, `{"name":"New card","last_digits":"9999"}`, "pass its id")

	moved := fixture.must(OpMoveSubscriptions, `{"from":"{card}","to":"{new}"}`)
	fixture.check(moved, map[string]any{"moved.len": 1, "moved.0.name": "Netflix"})
	fixture.check(fixture.must(OpMoveSubscriptions, `{"from":"{card}","to":"{new}"}`),
		map[string]any{"changed": false, "moved.len": 0, "change_id": moved["change_id"]})
	fixture.check(fixture.must("get_subscription", `{"id":"{spotify}"}`),
		map[string]any{"subscription.paid_with.label": "Main card 1234"})

	fixture.must(OpSavePaymentMethod, `{"id":"{new}","expires":"2027-01"}`)
	fixture.check(fixture.must("get_overview", `{"tag":"homelab"}`), map[string]any{
		"to_check.0.type": "card_expires",
		"to_check.0.text": "New card 5678 expires in January; it pays for Netflix",
	})

	removed := fixture.must(OpRemovePaymentMethod, `{"id":"{new}"}`)
	fixture.check(removed, map[string]any{"subscriptions.0.name": "Netflix"})
	fixture.check(fixture.must("get_subscription", `{"id":"{netflix}"}`),
		map[string]any{"subscription.paid_with": nil})
	fixture.refuse(OpRemovePaymentMethod, `{"id":"{new}"}`, "may have been removed")
}

func TestSimilarAndRepeatedAdditions(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	youtube := `{"name":"YouTube","amount":"79.99","interval_unit":"month","first_charge_on":"2026-01-10"}`
	fixture.add("youtube", youtube)

	premium := `{"name":"YouTube Premium","amount":"129.99","interval_unit":"month",
		"first_charge_on":"2026-05-10"`
	fixture.check(fixture.must(OpAddSubscription, premium+`}`), map[string]any{
		"result": "similar", "similar.0.name": "YouTube", "subscription": nil, "change_id": nil,
	})
	fixture.check(fixture.must(OpAddSubscription, premium+`,"allow_similar":true}`),
		map[string]any{"result": "added"})

	// A retry never adds it twice, whatever it allows.
	fixture.check(
		fixture.must(OpAddSubscription, strings.Replace(youtube, "}", `,"allow_similar":true}`, 1)),
		map[string]any{"result": "already_there", "subscription.id": fixture.ids["youtube"]},
	)
	fixture.must(OpEndSubscription, `{"id":"{youtube}","ends_on":"2026-03-10"}`)
	fixture.check(fixture.must("list_subscriptions", `{"status":"all"}`),
		map[string]any{"subscriptions.len": 2})

	similar, err := fixture.Similar(t.Context(), &SimilarInput{Name: "youtube"})
	if err != nil || len(similar.Subscriptions) != 2 {
		t.Errorf("ended ones are similar too: %+v, %v", similar, err)
	}
}

func TestTrialAndPrepaid(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("trial", `{"name":"Editor","amount":"20","currency":"USD","interval_unit":"month",
		"trial_started_on":"2026-12-28","first_charge_on":"2027-01-11"}`)
	fixture.check(fixture.must("get_subscription", `{"id":"{trial}"}`), map[string]any{
		"subscription.status":                 "trial",
		"subscription.estimated_monthly.text": "1.000,00 TRY",
		"subscription.next_charge.date":       "2027-01-11",
		"subscription.prices.1.amount.minor":  float64(0),
	})
	fixture.check(fixture.must("get_overview", `{}`), map[string]any{
		"so_far.minor": float64(0), "upcoming.0.kind": "trial_ends",
	})
	fixture.check(fixture.must(OpEndSubscription, `{"id":"{trial}"}`),
		map[string]any{"ends_on": "2027-01-11", "subscription.estimated_monthly.minor": float64(0)})

	fixture.add("prepaid", `{"name":"SIM","amount":"900","interval_unit":"day","interval_count":180,
		"first_charge_on":"2026-09-01","ends_on":"2027-02-28"}`)
	fixture.check(fixture.must(OpEndSubscription, `{"id":"{prepaid}"}`),
		map[string]any{"ends_on": "2027-02-28", "changed": false})

	fixture.add("late", `{"name":"Box","amount":"5","interval_unit":"month",
		"first_charge_on":"2027-02-28","billing_day":31}`)
	fixture.check(fixture.must("get_subscription", `{"id":"{late}"}`),
		map[string]any{"subscription.price.billing_day": float64(31)})

	fixture.add("ended", `{"name":"Old","amount":"5","interval_unit":"month",
		"first_charge_on":"2024-02-05","ends_on":"2024-06-05"}`)
	fixture.check(fixture.must("monthly_costs", `{"from":"2024-01","to":"2024-12","id":"{ended}"}`),
		map[string]any{"actual_total.text": "20,00 TRY"})
	fixture.check(fixture.must(OpEndSubscription, `{"id":"{ended}"}`),
		map[string]any{"changed": false, "ends_on": "2024-06-05"})
	fixture.check(fixture.must(OpResumeSubscription, `{"id":"{ended}","amount":"7"}`),
		map[string]any{"changed": true, "subscription.price.amount.text": "7,00 TRY"})
	fixture.check(fixture.must(OpResumeSubscription, `{"id":"{ended}","amount":"7"}`),
		map[string]any{"changed": false})
}

func TestInputChecks(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	base := `{"name":"New","interval_unit":"month","first_charge_on":"2026-12-01"`

	for input, message := range map[string]string{
		base + `}`:                                                                               "amount is required",
		base + `,"amount":"1.299"}`:                                                              "plain number",
		base + `,"amount":"1.299,90"}`:                                                           "plain number",
		base + `,"amount":1e3}`:                                                                  "plain number",
		base + `,"amount":"-5"}`:                                                                 "plain number",
		base + `,"amount":"5","currency":"LIRA"}`:                                                "ISO 4217",
		base + `,"amount":"5","kind":"free"}`:                                                    "fixed or variable",
		base + `,"amount":"5","interval_count":0}`:                                               "at least 1",
		base + `,"amount":"5","interval_count":121}`:                                             "10 years",
		base + `,"amount":"5","billing_day":5}`:                                                  "billing_day",
		base + `,"amount":"5","seats":0}`:                                                        "seats",
		base + `,"amount":"5","notice_days":366}`:                                                "notice_days",
		base + `,"amount":"5","paid_with":"Nope"}`:                                               "payment method not found",
		base + `,"amount":"5","ends_on":"2026-11-30"}`:                                           "before the first charge date",
		base + `,"amount":"5","trial_started_on":"2026-12-01"}`:                                  "trial_started_on",
		base + `,"amount":"5","color":"red"}`:                                                    "unknown field",
		`{"name":" ","amount":"5","interval_unit":"month"}`:                                      "name must have",
		`{"name":"New","amount":"5","interval_unit":"month"}`:                                    "first_charge_on",
		`{"name":"New","amount":"5","first_charge_on":"2026-1-1"}`:                               "YYYY-MM-DD",
		`{"name":"New","amount":"5","first_charge_on":"2026-12-01","interval_unit":"fortnight"}`: "interval_unit",
	} {
		fixture.refuse(OpAddSubscription, input, message)
	}

	for _, test := range [][3]string{
		{OpChangePrice, `{"id":"{netflix}"}`, "is needed"},
		{OpChangePrice, `{"id":"{netflix}","currency":"USD"}`, "amount is required"},
		{OpChangePrice, `{"id":"{netflix}","amount":"5","billing_day":20}`, "first_charge_on"},
		{OpChangePrice, `{"id":"{netflix}","from":"2026-12-01","first_charge_on":"2026-12-01"}`, "combined"},
		{OpChangePrice, `{"id":"nope","amount":"5"}`, "not found"},
		{OpRecordCharges, `{"id":"{aws}","charges":[]}`, "1 to 60"},
		{OpRecordCharges, `{"id":"{aws}","charges":[{"amount":"5"}]}`, "charges[0].currency: is required"},
		{OpRecordCharges, `{"id":"{aws}","charges":[{"currency":"USD"}]}`, "charges[0].amount: is required"},
		{OpRecordCharges, `{"id":"{aws}","charges":[
			{"source":"statement","amount":"5","currency":"TRY"}]}`, "charges[0].date: is required"},
		{OpRecordCharges, `{"id":"{aws}","charges":[
			{"source":"statement","amount":"5","currency":"USD","date":"2026-12-04"}]}`, "must be TRY"},
		{OpRecordCharges, `{"id":"{aws}","charges":[
			{"amount":"5","currency":"USD","date":"2026-12-29"}]}`, "future"},
		{OpRecordCharges, `{"id":"{aws}","charges":[{"source":"statement","amount":"5",
			"currency":"TRY","date":"2026-12-04","original_amount":"1"}]}`, "needs original_currency"},
		{OpRecordCharges, `{"id":"{aws}","charges":[{"amount":"5","currency":"USD",
			"original_amount":"1","original_currency":"USD"}]}`, "only for a statement line"},
		{OpRecordCharges, `{"id":"{aws}","charges":[{"kind":"refund","amount":"5",
			"currency":"USD","billing_date":"2026-12-03"}]}`, "regular charge"},
		{OpDecideCharge, `{"charge_id":"x","answer":"add"}`, "not found"},
		{OpSavePaymentMethod, `{"name":"4111 1111 1111 1111"}`, "card number"},
		{OpSavePaymentMethod, `{"name":"Card","last_digits":"12345"}`, "last four"},
		{OpSavePaymentMethod, `{"name":"Card","expires":"01/2027"}`, "YYYY-MM"},
		{OpMoveSubscriptions, `{"from":"{card}","to":"{card}"}`, "another"},
		{"monthly_costs", `{"from":"2026-12","to":"2026-11"}`, "after"},
		{"monthly_costs", `{"from":"1990-01","to":"2026-11"}`, "20 years"},
		{"upcoming_charges", `{"within_days":731}`, "730"},
		{"list_subscriptions", `{"status":"gone"}`, "status"},
		{"get_subscription", `{}`, "is needed"},
		{"get_subscription", `{"query":"zzz"}`, "matches"},
		{"list_history", `{"limit":101}`, "100"},
		{"undo", `{"change_id":"x"}`, "not found"},
	} {
		fixture.refuse(test[0], test[1], test[2])
	}
}

func TestRecordingDates(t *testing.T) {
	t.Parallel()

	fixture := example(t)

	// "AWS was 4,80 this month", said on 28 December, is for 3 December.
	fixture.check(fixture.must(OpRecordCharges,
		`{"id":"{aws}","charges":[{"amount":"4.80","currency":"USD"}]}`), map[string]any{
		"results.0.date": "2026-12-03", "results.0.result": "waiting",
		"results.0.waiting.reason": "billing_date_taken", "results.0.waiting.answers.len": 3,
	})
	fixture.check(fixture.must(OpRecordCharges,
		`{"id":"{aws}","charges":[{"amount":"1","currency":"USD","kind":"refund"}]}`),
		map[string]any{"results.0.date": "2026-12-28", "results.0.billing_date": nil})

	fixture.add("later", `{"name":"Later","kind":"variable","interval_unit":"month",
		"first_charge_on":"2027-03-01"}`)
	fixture.refuse(
		OpRecordCharges,
		`{"id":"{later}","charges":[{"amount":"5","currency":"TRY"}]}`,
		"charges[0].date: is required",
	)
	fixture.check(fixture.must("get_overview", `{}`),
		map[string]any{"unknown.0.name": "Later", "unknown.0.reason": "no_amount"})
}

func TestReadingTheSameMailAgain(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	both := `{"id":"{aws}","charges":[
		{"amount":"4.70","currency":"USD","date":"2026-12-03"},
		{"source":"statement","amount":"242.38","currency":"TRY","date":"2026-12-04"},
		{"amount":"4.70","currency":"USD","date":"2026-12-05"}]}`

	fixture.check(fixture.must(OpRecordCharges, both), map[string]any{
		"results.0.result": "already recorded", "results.1.result": "counted",
		"results.2.result": "repeat", "changed": true,
	})
	fixture.check(fixture.must(OpRecordCharges, both), map[string]any{
		"results.0.result": "already recorded", "results.1.result": "already recorded",
		"results.2.result": "already recorded", "changed": false,
	})

	// The printed amount is filled in once, and can be undone.
	printed := `{"id":"{aws}","charges":[{"source":"statement","amount":"242.38","currency":"TRY",
		"date":"2026-12-04","original_amount":"4.70","original_currency":"USD"}]}`
	filled := fixture.must(OpRecordCharges, printed)
	fixture.check(filled, map[string]any{"results.0.result": "already recorded", "changed": true})
	fixture.check(fixture.must(OpRecordCharges, printed), map[string]any{"changed": false})

	aws := fixture.must("get_subscription", `{"id":"{aws}"}`)
	fixture.check(aws, map[string]any{
		"subscription.charges.len": 3, "subscription.charges.0.statement.original.text": "4,70 USD",
		"subscription.charges.0.repeats.len": 1, "subscription.charges.0.cost.text": "242,38 TRY",
	})

	fixture.ids["receipt"] = at(aws, "subscription.charges.0.receipt.id").(string)
	fixture.ids["line"] = at(aws, "subscription.charges.0.statement.id").(string)
	fixture.check(fixture.must(OpRemoveCharges, `{"charge_ids":["{receipt}","{line}"]}`),
		map[string]any{"removed_ids.len": 3})
	fixture.check(fixture.must(OpRemoveCharges, `{"charge_ids":["{receipt}","{line}"]}`),
		map[string]any{"changed": false, "removed_ids.len": 0})
	fixture.check(fixture.must(OpRecordCharges, both), map[string]any{
		"results.0.result": "removed before",
		"results.1.result": "removed before",
		"changed":          false,
	})
}

func TestAnswering(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	record := func(entry string) map[string]any {
		return fixture.must(OpRecordCharges, `{"id":"{aws}","charges":[`+entry+`]}`)
	}

	// The line is 14% off, so it takes the place of the receipt, which waits.
	line := record(`{"source":"statement","amount":"268","currency":"TRY","date":"2026-12-04"}`)
	fixture.check(line, map[string]any{
		"results.0.result": "counted", "now_waiting.len": 1,
		"now_waiting.0.waiting.reason": "amounts_differ", "now_waiting.0.waiting.answers.0": "pair",
	})
	fixture.ids["waits"] = at(line, "now_waiting.0.receipt.id").(string)
	fixture.ids["line"] = at(line, "now_waiting.0.waiting.others.0.id").(string)

	overview := fixture.must("get_overview", `{}`)
	fixture.check(overview, map[string]any{
		"to_check.0.type": "waiting",
		"to_check.0.text": "AWS: $4,70 on 3 December waits. " +
			"Close to ₺268,00 on 4 December, but the amounts don't agree.",
	})

	fixture.refuse(OpDecideCharge, `{"charge_id":"{waits}","answer":"pair"}`, "other_id")
	fixture.refuse(OpDecideCharge, `{"charge_id":"{waits}","answer":"maybe"}`, "answer")
	fixture.refuse(OpDecideCharge, `{"charge_id":"{line}","answer":"add"}`, "doesn't wait")

	pair := `{"charge_id":"{waits}","answer":"pair","other_id":"{line}"}`
	first := fixture.must(OpDecideCharge, pair)
	fixture.check(first, map[string]any{
		"changed": true, "charge.state": "counted", "charge.cost.text": "268,00 TRY",
		"charge.receipt.decision": "pair",
	})
	fixture.check(fixture.must(OpDecideCharge, pair),
		map[string]any{"changed": false, "change_id": first["change_id"]})

	another := record(
		`{"source":"statement","amount":"51.60","currency":"TRY","date":"2026-12-09"}`,
	)
	fixture.ids["more"] = at(another, "results.0.charge_ids.0").(string)

	add := `{"charge_id":"{more}","answer":"add"}`
	fixture.check(fixture.must(OpDecideCharge, add), map[string]any{"charge.state": "counted"})
	fixture.check(fixture.must(OpDecideCharge, add), map[string]any{"changed": false})
	fixture.refuse(OpDecideCharge, `{"charge_id":"{more}","answer":"dismiss"}`, "doesn't wait")

	third := record(`{"amount":"9","currency":"USD","date":"2026-12-12"}`)
	fixture.ids["third"] = at(third, "results.0.charge_ids.0").(string)
	replace := `{"charge_id":"{third}","answer":"replace","other_id":"{more}"}`
	fixture.check(fixture.must(OpDecideCharge, replace), map[string]any{"changed": true})
	fixture.check(fixture.must(OpDecideCharge, replace), map[string]any{"changed": false})

	fourth := record(`{"amount":"8","currency":"USD","date":"2026-12-14"}`)
	fixture.ids["fourth"] = at(fourth, "results.0.charge_ids.0").(string)
	dismiss := `{"charge_id":"{fourth}","answer":"dismiss"}`
	fixture.check(
		fixture.must(OpDecideCharge, dismiss),
		map[string]any{"charge": nil, "changed": true},
	)
	fixture.check(fixture.must(OpDecideCharge, dismiss), map[string]any{"changed": false})
}

func TestCorrectingCharges(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	paid := fixture.must(OpRecordCharges,
		`{"id":"{spotify}","charges":[{"amount":"119.90","currency":"TRY","date":"2026-12-05"}]}`)
	fixture.ids["paid"] = at(paid, "results.0.charge_ids.0").(string)

	fixture.check(fixture.must("get_overview", `{}`), map[string]any{
		"to_check.0.type":               "differs",
		"to_check.0.text":               "Spotify: ₺119,90 on 5 December differs from the price of ₺99,90",
		"to_check.0.charge.state":       "counted",
		"to_check.0.price.amount.minor": float64(9990),
	})
	fixture.must(OpUpdateCharge, `{"charge_id":"{paid}","keep_price":true,"note":"one time"}`)
	fixture.check(fixture.must("get_overview", `{}`), map[string]any{"to_check.len": 0})
	fixture.check(fixture.must("get_subscription", `{"id":"{spotify}"}`),
		map[string]any{"subscription.removed.len": 0})

	fixture.check(fixture.must(OpUpdateCharge, `{"charge_id":"{paid}","amount":"109.90"}`),
		map[string]any{"charge.receipt.id": fixture.ids["paid"], "charge.receipt.note": "one time"})
	fixture.check(fixture.must("get_subscription", `{"id":"{spotify}"}`),
		map[string]any{"subscription.removed.len": 1})
	fixture.check(fixture.must(OpRecordCharges,
		`{"id":"{spotify}","charges":[{"amount":"119.90","currency":"TRY","date":"2026-12-05"}]}`),
		map[string]any{"results.0.result": "removed before"})

	fixture.refuse(OpUpdateCharge, `{"charge_id":"{paid}","currency":"USD"}`, "amount is needed")
	fixture.refuse(OpUpdateCharge, `{"charge_id":"{paid}","date":"2027-01-01"}`, "future")
	fixture.must(OpRemoveCharges, `{"charge_ids":["{paid}"]}`)
	fixture.refuse(OpUpdateCharge, `{"charge_id":"{paid}","amount":"1"}`, "was removed")
}

func TestUpdatingFields(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	fixture.check(fixture.must(OpUpdateSubscription, `{"id":"{vpn}","notice_days":14,"seats":5,
		"add_tags":["HOMELAB","work"],"add_members":["ME","mom"],"add_statement_names":["VPN AG"],
		"account":"me@example.com","notes":"two-year plan"}`), map[string]any{
		"subscription.tags.0":    "homelab",
		"subscription.tags.1":    "work",
		"subscription.tags.len":  2,
		"subscription.members.0": "me",
		"subscription.members.1": "Mom",
		"subscription.seats":     float64(5),
		"subscription.cancel_by": "2027-02-06",
	})
	fixture.check(fixture.must("list_history", `{"limit":1}`), map[string]any{
		"changes.0.by": "Claude",
		"changes.0.text": "VPN: tag work added, used by me and Mom, 5 seats, 14 days' notice, " +
			"account changed, notes changed, statement names changed",
	})
	fixture.check(
		fixture.must(OpUpdateSubscription, `{"id":"{vpn}","name":"Tunnel","notice_days":null,
		"seats":null,"remove_tags":["Work"],"remove_members":["MOM","me"],"paid_with":"{card}"}`),
		map[string]any{
			"subscription.name":           "Tunnel",
			"subscription.tags.len":       1,
			"subscription.members.len":    0,
			"subscription.seats":          nil,
			"subscription.cancel_by":      nil,
			"subscription.paid_with.name": "Main card",
		},
	)
	fixture.check(fixture.must(OpUpdateSubscription, `{"id":"{vpn}","tags":[],"paid_with":null}`),
		map[string]any{"subscription.tags.len": 0, "subscription.paid_with": nil})
	fixture.check(fixture.must(OpUpdateSubscription, `{"id":"{vpn}","tags":[]}`),
		map[string]any{"changed": false})
	fixture.refuse(OpUpdateSubscription,
		`{"id":"{vpn}","tags":["1","2","3","4","5","6","7","8","9","10","11"]}`, "at most 10")
	fixture.refuse(OpUpdateSubscription, `{"id":"{vpn}","end_dates":[]}`, "unknown field")
}

func TestUnknownRates(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("app", `{"name":"App","amount":"10","currency":"EUR","interval_unit":"month",
		"first_charge_on":"2026-12-05"}`)
	fixture.check(fixture.must("get_overview", `{}`), map[string]any{
		"so_far.minor": float64(0), "not_converted.0.text": "10,00 EUR",
		"not_converted.0.names.0": "App", "unknown.0.reason": "no_rate",
	})

	source, ok := fixture.rates.(*fakeRates)
	if !ok {
		t.Fatal("not the fake rates")
	}

	source.known["EUR"] = "58"

	// The next change asks for the rate that is still missing.
	fixture.must(OpUpdateSubscription, `{"id":"{app}","notes":"x"}`)
	fixture.check(fixture.must("get_overview", `{}`), map[string]any{
		"so_far.text": "580,00 TRY", "not_converted.len": 0, "estimated_monthly.text": "580,00 TRY",
	})

	fixture.add("yen", `{"name":"Yen","amount":"1000","currency":"JPY","interval_unit":"month",
		"first_charge_on":"2026-12-06"}`)
	fixture.check(fixture.must("monthly_costs", `{"id":"{yen}"}`), map[string]any{
		"actual_total.text": "250,00 TRY", "months.0.charges.0.amount.text": "1.000 JPY",
	})
}

func TestTodayFollowsTheTimeZone(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.now = time.Date(2026, time.December, 31, 21, 30, 0, 0, time.UTC)
	fixture.add("app", `{"name":"App","amount":"10","interval_unit":"month",
		"first_charge_on":"2027-01-01"}`)
	fixture.check(fixture.must("get_overview", `{}`), map[string]any{
		"today": "2027-01-01", "month": "2027-01", "so_far.text": "10,00 TRY",
	})
}

func TestSnapshotAndExport(t *testing.T) {
	t.Parallel()

	fixture := example(t)

	snapshot, err := fixture.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	order := make([]string, 0, len(snapshot.Subscriptions))
	for _, sub := range snapshot.Subscriptions {
		order = append(order, sub.Name)
	}

	if strings.Join(order, " ") != "AWS Spotify Netflix VPN Domain" {
		t.Errorf("sorted by next charge: %v", order)
	}

	if last := snapshot.Subscriptions[1].Scheduled; len(last) != 12 ||
		last[11].Date.String() != "2027-12-05" {
		t.Errorf("scheduled = %+v", last)
	}

	encoded, err := json.Marshal(snapshot)
	if err != nil || strings.Contains(string(encoded), ":null,\"charges\"") {
		t.Errorf("snapshot: %v", err)
	}

	export, on, err := fixture.Export(t.Context())
	if err != nil || on.String() != "2026-12-28" || len(export.Subscriptions) != 5 ||
		len(export.Subscriptions[2].Charges) != 3 || len(export.PaymentMethods) != 1 {
		t.Errorf("export of %s: %+v, %v", on, export, err)
	}
}

func TestRepeatedRequests(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	input := json.RawMessage(`{"name":"App","amount":"10","interval_unit":"month",
		"first_charge_on":"2026-12-05"}`)
	ctx := WithOp(
		t.Context(),
		ActorPWA,
		"01ARZ3NDEKTSV4RRFFQ69G5FAV",
		OpAddSubscription,
		input,
		nil,
	)

	for range 2 {
		output, err := fixture.Writes()[OpAddSubscription](ctx, input)
		if err != nil {
			t.Fatal(err)
		}

		if added, ok := output.(AddOutput); !ok || added.Result != Added {
			t.Errorf("a repeated request returns its first result: %+v", output)
		}
	}

	other := WithOp(
		t.Context(),
		ActorPWA,
		"01ARZ3NDEKTSV4RRFFQ69G5FAV",
		OpAddSubscription,
		[]byte(`{}`),
		nil,
	)

	_, err := fixture.Writes()[OpAddSubscription](other, input)

	refusal, ok := errors.AsType[*Error](err)
	if !ok || refusal.Code != CodeConflict {
		t.Errorf("an op ID for another change: %v", err)
	}

	bad := WithOp(t.Context(), ActorPWA, "x", OpAddSubscription, input, nil)

	_, err = fixture.Writes()[OpAddSubscription](bad, input)
	if err == nil {
		t.Error("a malformed op ID was accepted")
	}

	history := fixture.must("list_history", `{}`)
	fixture.check(history, map[string]any{"changes.len": 1, "changes.0.by": "PWA"})
}

func TestHistoryPages(t *testing.T) {
	t.Parallel()

	fixture := example(t)

	var texts []string

	cursor := ""

	for {
		page := fixture.must("list_history", `{"limit":3,"cursor":"`+cursor+`"}`)
		for _, change := range page["changes"].([]any) {
			texts = append(texts, at(change, "text").(string))
		}

		next, ok := page["next_cursor"].(string)
		if !ok {
			break
		}

		cursor = next
	}

	want := []string{
		"VPN: added", "Domain: added", "AWS: 3 charges, 3 October to 3 December", "AWS: added",
		"Netflix: ₺289,90, monthly from 14 December", "Netflix: added", "Spotify: added",
		"Main card 1234: added",
	}
	if !slices.Equal(texts, want) {
		t.Errorf("history = %q", texts)
	}

	fixture.check(fixture.must("list_history", `{"subscription_id":"{netflix}"}`),
		map[string]any{"changes.len": 2})
	fixture.refuse("list_history", `{"cursor":"x"}`, "unknown")

	// Entries are kept for a year.
	fixture.now = fixture.now.AddDate(1, 0, 2)

	err := fixture.Prune(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	fixture.check(fixture.must("list_history", `{}`), map[string]any{"changes.len": 0})
}
