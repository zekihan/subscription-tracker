//nolint:forcetypeassert // A wrong shape fails the test.
package tracker

import (
	"fmt"
	"strings"
	"testing"
)

func TestMovedBillingDayIsNamed(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, before, input, note, november string
	}{
		{
			"near", ``, `"first_charge_on":"2026-11-20"`,
			"5 November is no longer a billing date.", "100,00 TRY",
		},
		{
			"near, paid early", `{"date":"2026-11-09","amount":"100","currency":"TRY"}`,
			`"first_charge_on":"2026-11-20"`, "5 November is no longer a billing date.", "100,00 TRY",
		},
		{
			"far", ``, `"first_charge_on":"2026-11-25"`,
			"5 November still counts as paid. Record 0 for it if it wasn't taken.", "200,00 TRY",
		},
		{
			"far, paid", `{"date":"2026-11-09","amount":"100","currency":"TRY"}`,
			`"first_charge_on":"2026-11-25"`,
			"5 November is paid, and 25 November counts as well. " +
				"Record 0 for 25 November if there was only one charge.", "200,00 TRY",
		},
		{
			"with another amount", ``, `"first_charge_on":"2026-11-10","amount":"120"`,
			"5 November still counts as paid. Record 0 for it if it wasn't taken.", "220,00 TRY",
		},
		{
			"ahead", ``, `"first_charge_on":"2027-01-28"`, "5 January 2027 is still a billing date.",
			"100,00 TRY",
		},
		{"same day", ``, `"amount":"120"`, "", "100,00 TRY"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fixture := newApp(t)
			fixture.add("plan", `{"name":"Plan","amount":"100","interval_unit":"month",
				"first_charge_on":"2026-01-05"}`)

			if test.before != "" {
				fixture.must(OpRecordCharges, `{"id":"{plan}","charges":[`+test.before+`]}`)
			}

			var note any
			if test.note != "" {
				note = test.note
			}

			change := `{"id":"{plan}",` + test.input + `}`
			fixture.check(fixture.must(OpChangePrice, change),
				map[string]any{"changed": true, "note": note})
			fixture.check(fixture.must(OpChangePrice, change),
				map[string]any{"changed": false, "note": note})
			fixture.check(
				fixture.must("monthly_costs", `{"from":"2026-11","to":"2026-11"}`),
				map[string]any{"actual_total.text": test.november},
			)
		})
	}
}

func TestPrintedAmountStaysOut(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	line := `{"id":"{aws}","charges":[{"source":"statement","amount":"242.38","currency":"TRY",
		"date":"2026-12-04","original_amount":"20","original_currency":"USD"}]}`
	fixture.ids["line"] = at(fixture.must(OpRecordCharges, line), "results.0.charge_ids.0").(string)
	fixture.must(OpUpdateCharge,
		`{"charge_id":"{line}","original_amount":null,"original_currency":null}`)

	paired := map[string]any{
		"subscription.charges.0.receipt.amount.text": "4,70 USD",
		"subscription.charges.0.cost.text":           "242,38 TRY",
		"subscription.charges.0.statement.original":  nil,
	}
	fixture.check(fixture.must("get_subscription", `{"id":"{aws}"}`), paired)
	fixture.check(fixture.must(OpRecordCharges, line),
		map[string]any{"changed": false, "results.0.result": "already recorded"})
	fixture.check(fixture.must("get_subscription", `{"id":"{aws}"}`), paired)
}

func TestManyLinesToCheck(t *testing.T) {
	t.Parallel()

	fixture := example(t)

	for _, month := range []string{"07", "05", "03"} { // None has a billing date near enough.
		entries := make([]string, 0, 30)
		for index := range 30 {
			entries = append(entries, fmt.Sprintf(
				`{"source":"statement","date":"2026-%s-%02d","amount":"%d","currency":"TRY"}`,
				month, 1+index%28, 100+index))
		}

		fixture.must(OpRecordCharges,
			`{"id":"{domain}","charges":[`+strings.Join(entries, ",")+`]}`)
	}

	fixture.must(OpRecordCharges, `{"id":"{spotify}","charges":[
		{"amount":"109.90","currency":"TRY","date":"2026-12-05"}]}`)

	overview := fixture.must("get_overview", `{}`)
	fixture.check(overview, map[string]any{
		"to_check.len": 40, "to_check.0.charge.date": "2026-03-01", "to_check.39.type": "differs",
		"to_check_more.len": 1, "to_check_more.0.subscription_id": fixture.ids["domain"],
		"to_check_more.0.count": float64(51),
	})

	waiting := 0

	for _, charge := range at(
		fixture.must("get_subscription", `{"id":"{domain}"}`), "subscription.charges",
	).([]any) {
		if charge.(map[string]any)["waiting"] != nil {
			waiting++
		}
	}

	if waiting != 89 { // One of the 90 is near a billing date.
		t.Errorf("the subscription has %d of 89 waiting charges", waiting)
	}
}

func TestADayIsNeverSplit(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("plan", `{"name":"Plan","amount":"100","interval_unit":"month",
		"first_charge_on":"2026-01-05"}`)

	for part := range 3 {
		entries := make([]string, 0, 25)
		for index := range 25 {
			entries = append(entries, fmt.Sprintf(
				`{"kind":"extra","source":"statement","date":"2026-10-01","amount":"%d","currency":"TRY"}`,
				1+25*part+index,
			))
		}

		fixture.must(OpRecordCharges, `{"id":"{plan}","charges":[`+strings.Join(entries, ",")+`]}`)
	}

	first := fixture.must("get_subscription", `{"id":"{plan}"}`)
	fixture.check(first, map[string]any{
		"subscription.charges.len": 78, "older_charges.to": "2026-09-05",
		"older_charges.count": float64(9),
	})
	fixture.check(fixture.must("get_subscription", `{"id":"{plan}","charges_to":"2026-09-05"}`),
		map[string]any{"subscription.charges.len": 9, "older_charges": nil})
}

func TestEarlyPaymentFollowsTheMovedDay(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("plan", `{"name":"Plan","amount":"100","interval_unit":"month",
		"first_charge_on":"2026-01-05"}`)
	fixture.must(OpRecordCharges,
		`{"id":"{plan}","charges":[{"date":"2026-12-27","amount":"100","currency":"TRY"}]}`)

	for _, first := range []string{"2027-01-20", "2027-02-01"} {
		fixture.must(OpChangePrice, `{"id":"{plan}","first_charge_on":"`+first+`"}`)
		fixture.check(fixture.must("get_subscription", `{"id":"{plan}"}`), map[string]any{
			"subscription.charges.0.date":         "2026-12-27",
			"subscription.charges.0.billing_date": first,
			"subscription.charges.1.date":         "2026-12-05",
		})
		fixture.check(fixture.must("get_overview", `{}`),
			map[string]any{"so_far.text": "200,00 TRY"})
	}

	fixture.check(fixture.must("get_subscription", `{"id":"{plan}"}`),
		map[string]any{"subscription.next_charge.date": "2027-03-01"})
}

func TestZeroOnTheOldDay(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	zero := `"charges":[{"date":"2026-11-05","amount":"0","currency":"TRY"}]}`
	november := `{"from":"2026-11","to":"2026-11","id":`

	// Nothing was taken on the 5th, so there is nothing to say about it.
	fixture.add("far", `{"name":"Far","amount":"100","interval_unit":"month",
		"first_charge_on":"2026-01-05"}`)
	fixture.must(OpRecordCharges, `{"id":"{far}",`+zero)
	fixture.check(fixture.must(OpChangePrice, `{"id":"{far}","first_charge_on":"2026-11-25"}`),
		map[string]any{"changed": true, "note": nil})
	fixture.check(fixture.must("monthly_costs", november+`"{far}"}`),
		map[string]any{"actual_total.text": "100,00 TRY"})

	// It doesn't say that the new date was free.
	fixture.add("near", `{"name":"Near","amount":"100","interval_unit":"month",
		"first_charge_on":"2026-01-05"}`)
	fixture.must(OpRecordCharges, `{"id":"{near}",`+zero)
	fixture.must(OpChangePrice, `{"id":"{near}","first_charge_on":"2026-11-18"}`)
	fixture.check(fixture.must("monthly_costs", november+`"{near}"}`),
		map[string]any{"actual_total.text": "100,00 TRY"})
}

func TestNoteBeforeTheNextPrice(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("plan", `{"name":"Plan","amount":"100","interval_unit":"month",
		"first_charge_on":"2026-01-05"}`)
	fixture.check(
		fixture.must(
			OpChangePrice,
			`{"id":"{plan}","first_charge_on":"2026-11-15","amount":"120"}`,
		),
		map[string]any{
			"note": "5 November still counts as paid. Record 0 for it if it wasn't taken.",
		},
	)

	plan := fixture.must("get_subscription", `{"id":"{plan}"}`)
	fixture.ids["next"] = at(plan, "subscription.prices.0.id").(string)
	fixture.ids["first"] = at(plan, "subscription.prices.1.id").(string)

	// With the same amount on both sides, only the billing day moved.
	correct := `{"price_id":"{first}","amount":"120"}`
	fixture.check(fixture.must(OpUpdatePrice, correct),
		map[string]any{"note": "5 November is no longer a billing date."})
	// What was said before isn't repeated.
	fixture.check(
		fixture.must(OpUpdatePrice, `{"price_id":"{first}","currency":"TRY","amount":"120.00"}`),
		map[string]any{"changed": false, "note": nil},
	)
	fixture.check(
		fixture.must(OpUpdatePrice, `{"price_id":"{next}","amount":"130"}`),
		map[string]any{
			"note": "5 November still counts as paid. Record 0 for it if it wasn't taken.",
		},
	)
	fixture.check(fixture.must(OpRemovePrice, `{"price_id":"{next}"}`), map[string]any{"note": nil})
}

func TestNoteOfARepeatedCorrection(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("plan", `{"name":"Plan","amount":"100","interval_unit":"month",
		"first_charge_on":"2026-01-05"}`)
	fixture.must(
		OpChangePrice, `{"id":"{plan}","first_charge_on":"2026-11-15","amount":"120"}`,
	)

	plan := fixture.must("get_subscription", `{"id":"{plan}"}`)
	fixture.ids["first"] = at(plan, "subscription.prices.1.id").(string)

	for _, test := range []struct{ input, note string }{
		{`{"price_id":"{first}","amount":"120"}`, "5 November is no longer a billing date."},
		{
			`{"price_id":"{first}","amount":"110"}`,
			"5 November still counts as paid. Record 0 for it if it wasn't taken.",
		},
	} {
		first := fixture.must(OpUpdatePrice, test.input)
		fixture.check(first, map[string]any{"changed": true, "note": test.note})

		for range 2 {
			fixture.check(fixture.must(OpUpdatePrice, test.input), map[string]any{
				"changed": false, "change_id": first["change_id"], "note": test.note,
			})
		}
	}
}

func TestADateThatIsABillingDateAgain(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("plan", `{"name":"Plan","amount":"100","interval_unit":"month",
		"first_charge_on":"2026-01-25"}`)

	moved := fixture.must(OpChangePrice, `{"id":"{plan}","first_charge_on":"2027-01-03"}`)
	fixture.check(moved, map[string]any{"note": "25 December is no longer a billing date."})
	fixture.ids["price"] = at(moved, "price.id").(string)
	fixture.check(fixture.must(OpRemovePrice, `{"price_id":"{price}"}`),
		map[string]any{"changed": true, "note": "25 December is a billing date again."})

	// A correction can bring it back as well.
	moved = fixture.must(OpChangePrice, `{"id":"{plan}","first_charge_on":"2027-01-03"}`)
	fixture.ids["price"] = at(moved, "price.id").(string)
	correct := `{"price_id":"{price}","first_charge_on":"2027-01-25"}`

	for range 2 {
		fixture.check(fixture.must(OpUpdatePrice, correct),
			map[string]any{"note": "25 December is a billing date again."})
	}
}

func TestPagesRepeatNothing(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("plan", `{"name":"Plan","amount":"100","interval_unit":"week",
		"first_charge_on":"2024-06-03"}`)

	for part := range 2 { // Many removed records, all of them newer than most charges.
		entries, ids := make([]string, 0, 45), make([]string, 0, 45)
		for index := range 45 {
			entries = append(entries, fmt.Sprintf(
				`{"kind":"extra","source":"statement","date":"2026-%02d-%02d","amount":"%d","currency":"TRY"}`,
				11+part,
				1+index%25,
				1+index,
			))
		}

		recorded := fixture.must(OpRecordCharges,
			`{"id":"{plan}","charges":[`+strings.Join(entries, ",")+`]}`)
		for _, result := range at(recorded, "results").([]any) {
			ids = append(ids, `"`+at(result, "charge_ids.0").(string)+`"`)
		}

		fixture.must(OpRemoveCharges, `{"charge_ids":[`+strings.Join(ids, ",")+`]}`)
	}

	charges, removed := map[string]int{}, map[string]int{}

	for input := `{"id":"{plan}"}`; input != ""; {
		answer := fixture.must("get_subscription", input)
		for _, charge := range at(answer, "subscription.charges").([]any) {
			charges[at(charge, "date").(string)]++
		}

		for _, record := range at(answer, "subscription.removed").([]any) {
			removed[at(record, "id").(string)]++
		}

		input = ""
		if older, ok := answer["older_charges"].(map[string]any); ok {
			input = fmt.Sprintf(`{"id":"{plan}","charges_to":%q}`, older["to"])
		}
	}

	if want := day("2026-12-28").Sub(day("2024-06-03"))/daysPerWeek + 1; len(charges) != want ||
		len(removed) != 90 {
		t.Errorf("saw %d of %d charges and %d of 90 removed", len(charges), want, len(removed))
	}

	for on, times := range charges {
		if times != 1 {
			t.Errorf("the charge of %s was on %d pages", on, times)
		}
	}
}
