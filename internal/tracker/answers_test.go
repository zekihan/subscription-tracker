//nolint:forcetypeassert // A wrong shape fails the test.
package tracker

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/money"
	"github.com/zekihan/subscription-tracker/internal/store"
)

// recordYears records five years of a plan: a receipt and a statement line
// for each charge.
func recordYears(
	fixture *app, name string, first, since date.Date, step func(date.Date, int) date.Date,
) {
	fixture.t.Helper()

	var entries []string

	flush := func() {
		if len(entries) > 0 {
			fixture.must(OpRecordCharges,
				`{"id":"{`+name+`}","charges":[`+strings.Join(entries, ",")+`]}`)
		}

		entries = nil
	}

	for index := 0; ; index++ {
		on := step(first, index)
		if on >= day("2026-12-26") {
			break
		}

		if on < since {
			continue
		}

		entries = append(
			entries,
			`{"date":"`+on.String()+`","amount":"9.99","currency":"USD"}`,
			fmt.Sprintf(`{"source":"statement","date":"%s","amount":"499.50","currency":"TRY",
				"original_amount":"9.99","original_currency":"USD"}`, on+1),
		)

		if len(entries) == maxCharges {
			flush()
		}
	}

	flush()
}

func monthsLater(first date.Date, index int) date.Date {
	month := first.Month()
	for range index {
		month++
	}

	return month.On(first.Day())
}

func weeksLater(first date.Date, index int) date.Date { return first.Add(daysPerWeek * index) }

// TestSizeOfAnswers keeps every answer small enough for an agent. Claude Code
// takes up to 25,000 tokens, and JSON like this has about 3 bytes in each.
func TestSizeOfAnswers(t *testing.T) {
	t.Parallel()

	const (
		plans = 30
		most  = 55_000
	)

	fixture := newApp(t)
	fixture.must(
		OpSavePaymentMethod,
		`{"name":"Main card","last_digits":"1234","expires":"2030-01"}`,
	)

	for index := range plans {
		name := fmt.Sprintf("plan%d", index)
		unit, step := "month", monthsLater

		if index == 0 {
			unit, step = "week", weeksLater
		}

		first := date.Of(2022, 1, 1+index%28)
		since := first

		if index > 1 {
			since = day("2026-08-01") // The older ones are only seen one plan at a time.
		}

		fixture.add(
			name,
			fmt.Sprintf(`{"name":"Example service %d","amount":"9.99","currency":"USD",
			"interval_unit":"%s","first_charge_on":"%s","tags":["family","homelab"],"seats":5,
			"members":["me","Mom","Sister"],"paid_with":"Main card","account":"me@example.com",
			"statement_names":["EXAMPLE SERVICE %d"],"notice_days":7,"allow_similar":true}`,
				index, unit, first, index),
		)
		recordYears(fixture, name, first, since, step)
	}

	for _, test := range [][2]string{
		{"get_overview", `{}`},
		{"list_subscriptions", `{"status":"all"}`},
		{"get_subscription", `{"id":"{plan0}"}`},
		{"get_subscription", `{"id":"{plan0}","charges_from":"2022-01-01"}`},
		{"get_subscription", `{"id":"{plan1}","charges_from":"2022-01-01"}`},
		{"monthly_costs", `{"from":"2026-10","to":"2026-12"}`},
		{"monthly_costs", `{"from":"2022-01","to":"2027-12"}`},
		{"upcoming_charges", `{}`},
		{"upcoming_charges", `{"within_days":730}`},
		{"list_payment_methods", `{}`},
		{"list_history", `{}`},
		{"list_history", `{"limit":100}`},
		{OpUpdateSubscription, `{"id":"{plan1}","notes":"x"}`},
		{OpMoveSubscriptions, `{"from":"Main card","to":"Other card"}`},
	} {
		if test[0] == OpMoveSubscriptions {
			fixture.must(OpSavePaymentMethod, `{"name":"Other card"}`)
		}

		encoded, err := json.Marshal(fixture.must(test[0], test[1]))
		if err != nil {
			t.Fatal(err)
		}

		t.Logf("%s %s: %d bytes", test[0], test[1], len(encoded))

		if len(encoded) > most {
			t.Errorf("%s %s has %d bytes", test[0], test[1], len(encoded))
		}
	}
}

func TestUpcomingWhenAllChargesHaveToStay(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)

	for index := range 5 {
		name := fmt.Sprintf("Plan %d", index)
		fixture.add(name, fmt.Sprintf(`{"name":%q,"amount":"10","interval_unit":"day",
			"interval_count":32,"first_charge_on":"2026-12-28","allow_similar":true}`, name))
	}

	input := `{"within_days":730}`
	fixture.check(fixture.must("upcoming_charges", input),
		map[string]any{"upcoming.len": 110, "later": nil})

	fixture.add("monthly", `{"name":"Monthly","amount":"10","interval_unit":"month",
		"first_charge_on":"2026-12-28"}`)
	fixture.check(fixture.must("upcoming_charges", input), map[string]any{
		"upcoming.len": 110, "later.count": float64(23), "later.from": "2027-01-28",
	})
}

func TestOlderCharges(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("plan", `{"name":"Plan","amount":"10","interval_unit":"month",
		"first_charge_on":"2024-01-05"}`)
	early := fixture.must(OpRecordCharges, `{"id":"{plan}","charges":[
		{"date":"2024-02-05","amount":"10","currency":"TRY"},
		{"date":"2024-02-07","amount":"3","currency":"TRY"},
		{"date":"2024-03-05","amount":"12","currency":"TRY"}]}`)
	fixture.ids["gone"] = at(early, "results.2.charge_ids.0").(string)
	fixture.must(OpRemoveCharges, `{"charge_ids":["{gone}"]}`)

	// 28 November 2025 is 13 months ago.
	fixture.check(fixture.must("get_subscription", `{"id":"{plan}"}`), map[string]any{
		"subscription.charges.len":      14,
		"subscription.charges.12.date":  "2025-12-05",
		"subscription.charges.13.state": "waiting",
		"subscription.charges.13.date":  "2024-02-07",
		"subscription.removed.len":      0,
		"older_charges.count":           float64(23),
		"older_charges.removed":         float64(1),
		"older_charges.from":            "2024-01-05",
		"older_charges.to":              "2025-11-05",
	})
	fixture.check(
		fixture.must("get_subscription", `{"id":"{plan}","charges_from":"2024-01-01"}`),
		map[string]any{
			"subscription.charges.len": 37, "subscription.removed.len": 1, "older_charges": nil,
		},
	)
	fixture.check(fixture.must("get_subscription",
		`{"id":"{plan}","charges_from":"2025-01-01","charges_to":"2025-11-05"}`),
		map[string]any{
			"subscription.charges.len": 12, "subscription.charges.0.date": "2025-11-05",
			"older_charges.count": float64(12), "older_charges.to": "2024-12-05",
		})
	fixture.refuse("get_subscription", `{"id":"{plan}","charges_from":"soon"}`, "charges_from")
	fixture.refuse("get_subscription",
		`{"id":"{plan}","charges_from":"2026-01-02","charges_to":"2026-01-01"}`, "after charges_to")

	snapshot, err := fixture.Snapshot(t.Context())
	if err != nil || len(snapshot.Subscriptions[0].Charges) != 37 {
		t.Errorf("the app gets every charge: %v", err)
	}

	// Going back page by page reaches every charge of a daily plan.
	fixture.add("daily", `{"name":"Daily","amount":"1","interval_unit":"day",
		"first_charge_on":"2026-08-01"}`)

	seen := make(map[string]bool)

	for input := `{"id":"{daily}"}`; input != ""; {
		answer := fixture.must("get_subscription", input)
		for _, charge := range at(answer, "subscription.charges").([]any) {
			seen[charge.(map[string]any)["date"].(string)] = true
		}

		input = ""
		if older, ok := answer["older_charges"].(map[string]any); ok {
			input = fmt.Sprintf(`{"id":"{daily}","charges_to":%q}`, older["to"])
		}
	}

	if want := day("2026-12-28").Sub(day("2026-08-01")) + 1; len(seen) != want {
		t.Errorf("saw %d of %d charges", len(seen), want)
	}
}

func TestWrongEntriesAreNamed(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	fixture.refuse(OpRecordCharges, `{"id":"{aws}","charges":[
		{"amount":"4.70","currency":"USD","date":"2026-12-05"},
		{"amount":"1.299,90","currency":"USD","date":"2026-12-29","note":"x"},
		{"source":"mail","amount":"5","currency":"USD"},
		{"amount":"5","copies":0}]}`,
		"charges[1].date: must not be in the future\n"+
			"charges[1].amount: "+money.ErrAmount.Error()+"\n"+
			"charges[2].source: must be receipt or statement\n"+
			"charges[3].copies: must be between 1 and 20\n"+
			"charges[3].currency: is required")
	fixture.refuse(OpRecordCharges, `{"id":"{aws}","charges":[
		{"amount":"5","currency":"USD","copies":"two"}, 7, {"amount":"5","curency":"USD"}]}`,
		"charges[0].copies: must be a whole number\n"+
			"charges[1]: must be an object\n"+
			"charges[2].curency: is an unknown field")
	fixture.refuse(OpRecordCharges, `{"id":"{aws}","charges":[
		{"curency":"USD","amount":"1,5"}, {"amount":"5","currency":"USD","date":"2026-12-29"}]}`,
		"charges[0].curency: is an unknown field\ncharges[0].currency: is required\n"+
			"charges[1].date: must not be in the future")

	// Nothing of a refused call is recorded.
	fixture.check(fixture.must("get_subscription", `{"id":"{aws}"}`),
		map[string]any{"subscription.charges.len": 3, "subscription.charges.0.repeats.len": 0})

	many := strings.Repeat(`{"amount":"5"},`, 11) + `{"amount":"5"}`
	fixture.refuse(OpRecordCharges, `{"id":"{aws}","charges":[`+many+`]}`,
		"charges[9].currency: is required\nand 2 more")

	fixture.refuse(
		OpRemoveCharges,
		`{"charge_ids":["a","b"]}`,
		"charge_ids[0]: charge not found; it may have been removed\ncharge_ids[1]: charge not found",
	)
	fixture.refuse(OpUpdateSubscription, `{"id":"{aws}","tags":["a",""],"add_members":[" "]}`,
		"tags[1]: must have 1 to 100 characters\nadd_members[0]: must have 1 to 100 characters")
	fixture.refuse(OpAddSubscription, `{"name":"New","amount":"5","interval_unit":"month",
		"first_charge_on":"2026-12-01","statement_names":[""]}`, "statement_names[0]: must have")
	fixture.refuse(OpUpdateCharge, `{"charge_id":"x","amount":true,"keep_price":"yes"}`,
		"keep_price must be true or false")
}

func TestWaitingChargeNamesItself(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	// Neither of the two has a billing date near enough.
	answer := fixture.must(OpRecordCharges, `{"id":"{domain}","charges":[
		{"source":"statement","amount":"522","currency":"TRY","date":"2026-07-01","copies":2}]}`)
	fixture.check(answer, map[string]any{
		"results.0.result": "waiting", "results.0.charge_ids.len": 2, "now_waiting.len": 1,
	})

	one := at(answer, "results.0.waiting.charge_id").(string)
	other := at(answer, "now_waiting.0.waiting.charge_id").(string)

	if one == other {
		t.Fatalf("both copies are %s", one)
	}

	again := fixture.must(OpRecordCharges, `{"id":"{domain}","charges":[
		{"source":"statement","amount":"522","currency":"TRY","date":"2026-07-01","copies":2}]}`)
	fixture.check(again, map[string]any{
		"changed":                         false,
		"results.0.waiting.charge_id":     one,
		"now_waiting.0.waiting.charge_id": other,
	})
	fixture.check(fixture.must("get_overview", `{}`), map[string]any{
		"to_check.0.charge.waiting.charge_id": one, "to_check.1.charge.waiting.charge_id": other,
	})
	fixture.check(fixture.must("get_subscription", `{"id":"{domain}"}`), map[string]any{
		"subscription.charges.1.waiting.charge_id": one,
		"subscription.charges.2.waiting.charge_id": other,
	})

	for _, id := range []string{one, other} {
		fixture.check(fixture.must(OpDecideCharge, `{"charge_id":"`+id+`","answer":"add"}`),
			map[string]any{"changed": true, "charge.state": "counted"})
	}
}

func TestWaitingCopyNamesItself(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	answer := fixture.must(OpRecordCharges, `{"id":"{spotify}","charges":[
		{"source":"statement","amount":"50","currency":"TRY","date":"2026-12-06","copies":2}]}`)

	// The first line counts, so the charge that waits is the second one.
	second := at(answer, "results.0.charge_ids.1").(string)
	fixture.check(answer, map[string]any{
		"results.0.result": "waiting", "results.0.waiting.charge_id": second, "now_waiting.len": 0,
	})
	fixture.check(fixture.must(OpDecideCharge, `{"charge_id":"`+second+`","answer":"dismiss"}`),
		map[string]any{"changed": true})
}

func TestZeroIsNoDifference(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	fixture.must(OpRecordCharges, `{"id":"{spotify}","charges":[
		{"amount":"0","currency":"TRY","date":"2026-12-05"}]}`)
	fixture.check(fixture.must("get_overview", `{}`), map[string]any{"to_check.len": 0})

	// An earlier difference isn't hidden by it.
	fixture.must(OpRecordCharges, `{"id":"{spotify}","charges":[
		{"amount":"109.90","currency":"TRY","date":"2026-11-05"}]}`)
	fixture.check(fixture.must("get_overview", `{}`), map[string]any{
		"to_check.len": 1, "to_check.0.type": "differs", "to_check.0.charge.date": "2026-11-05",
	})
}

func TestRatesForScheduledPrices(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.rates = nil

	err := fixture.store.Write(t.Context(), func(ctx context.Context, tx *store.Tx) error {
		return tx.SaveRates(ctx, []store.Rate{
			{Currency: "USD", Date: day("2026-12-02"), Rate: "7"},
			{Currency: "EUR", Date: day("2026-12-20"), Rate: "8"},
		})
	})
	if err != nil {
		t.Fatal(err)
	}

	fixture.add("plan", `{"name":"Plan","amount":"10","interval_unit":"month",
		"first_charge_on":"2026-10-05"}`)
	fixture.must(OpChangePrice,
		`{"id":"{plan}","from":"2027-01-01","amount":"2","currency":"USD"}`)
	fixture.must(OpChangePrice,
		`{"id":"{plan}","from":"2027-02-01","amount":"3","currency":"EUR"}`)

	fixture.check(fixture.must("get_overview", `{}`), map[string]any{
		"rates_from": "2026-12-02", "upcoming.0.cost.text": "14,00 TRY",
	})
	fixture.check(fixture.must("list_subscriptions", `{}`), map[string]any{
		"rates_from": "2026-12-02", "subscriptions.0.next_charge.cost.text": "14,00 TRY",
	})
	fixture.check(fixture.must("upcoming_charges", `{"within_days":90}`), map[string]any{
		"rates_from": "2026-12-02", "upcoming.1.cost.text": "24,00 TRY",
	})
	fixture.check(fixture.must("monthly_costs", `{}`), map[string]any{"rates_from": nil})
	fixture.check(fixture.must("monthly_costs", `{"from":"2027-01","to":"2027-01"}`),
		map[string]any{"rates_from": "2026-12-02", "scheduled_total.text": "14,00 TRY"})
	fixture.check(fixture.must("monthly_costs", `{"from":"2027-02","to":"2027-02"}`),
		map[string]any{"rates_from": "2026-12-20", "scheduled_total.text": "24,00 TRY"})
	fixture.check(fixture.must("monthly_costs", `{"from":"2026-12","to":"2027-03"}`),
		map[string]any{"rates_from": "2026-12-02", "months.1.charges": nil})

	snapshot, err := fixture.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if snapshot.RatesFrom == nil || *snapshot.RatesFrom != day("2026-12-02") {
		t.Errorf("snapshot rates from %v, want 2026-12-02", snapshot.RatesFrom)
	}
}

func TestAMissingBillAtTheRateOfItsDate(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)

	err := fixture.store.Write(t.Context(), func(ctx context.Context, tx *store.Tx) error {
		var stored []store.Rate

		for on := day("2026-09-01"); on <= day("2026-12-28"); on++ {
			rate := "40"
			if on >= day("2026-12-01") {
				rate = "50"
			}

			stored = append(stored, store.Rate{Currency: "USD", Date: on, Rate: rate})
		}

		return tx.SaveRates(ctx, stored)
	})
	if err != nil {
		t.Fatal(err)
	}

	fixture.add("cloud", `{"name":"Cloud","kind":"variable","currency":"USD",
		"interval_unit":"month","first_charge_on":"2026-10-15"}`)
	fixture.must(OpRecordCharges, `{"id":"{cloud}","charges":[
		{"amount":"10","currency":"USD","date":"2026-10-15"}]}`)
	fixture.check(fixture.must("get_overview", `{}`), map[string]any{
		"to_check.0.missing.0.billing_date": "2026-11-15",
		"to_check.0.missing.0.about.text":   "400,00 TRY",
		"to_check.0.missing.1.about.text":   "500,00 TRY",
	})
}
