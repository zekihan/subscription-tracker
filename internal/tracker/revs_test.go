//nolint:forcetypeassert // A wrong shape fails the test.
package tracker

import (
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/zekihan/subscription-tracker/internal/rates"
)

// based makes a change as the PWA does, based on what it saw of some records.
func (fixture *app) based(tool, input string, seen map[string]string) error {
	fixture.t.Helper()

	for name, id := range fixture.ids {
		input = strings.ReplaceAll(input, "{"+name+"}", id)
	}

	ctx := WithOp(fixture.t.Context(), ActorPWA, newID(), tool, []byte(input), seen)
	_, err := fixture.Writes()[tool](ctx, json.RawMessage(input))

	return err
}

func (fixture *app) revs() map[string]string {
	fixture.t.Helper()

	snapshot, err := fixture.Snapshot(fixture.t.Context())
	if err != nil {
		fixture.t.Fatal(err)
	}

	return snapshot.Revs
}

func TestChangesBasedOnAnOldRecord(t *testing.T) {
	t.Parallel()

	const refund = `{"id":"{spotify}","charges":[
		{"kind":"refund","amount":"5","currency":"TRY","date":"2026-12-20"}]}`

	for _, test := range []struct {
		name string
		// Elsewhere is what another client did after the form was opened.
		elsewhere, input string
		// Save is what the form then sends, based on what it saw of the
		// subscription or payment method in on.
		save, saved, on string
	}{
		{
			"a corrected interval", OpUpdatePrice,
			`{"price_id":"{price}","interval_unit":"year","interval_count":1}`, OpUpdatePrice,
			`{"price_id":"{price}","amount":"109.90","interval_unit":"month","interval_count":1}`,
			"spotify",
		},
		{
			"a new charge", OpRecordCharges, refund,
			OpUpdatePrice, `{"price_id":"{price}","amount":"109.90"}`, "spotify",
		},
		{
			"a new charge, to a new price", OpRecordCharges, refund,
			OpChangePrice, `{"id":"{spotify}","amount":"109.90"}`, "spotify",
		},
		{
			"a new charge, to the details", OpRecordCharges, refund,
			OpUpdateSubscription, `{"id":"{spotify}","notes":"x"}`, "spotify",
		},
		{
			"another new price", OpChangePrice,
			`{"id":"{spotify}","interval_unit":"year","from":"2027-01-05"}`,
			OpChangePrice, `{"id":"{spotify}","amount":"109.90","interval_unit":"month",
				"interval_count":1,"from":"2027-02-05"}`, "spotify",
		},
		{
			"another name", OpUpdateSubscription, `{"id":"{spotify}","name":"Music"}`,
			OpUpdateSubscription, `{"id":"{spotify}","notes":"x"}`, "spotify",
		},
		{
			"an end date", OpEndSubscription, `{"id":"{spotify}"}`,
			OpEndSubscription, `{"id":"{spotify}","ends_on":"2027-03-05"}`, "spotify",
		},
		{
			"a new expiry date", OpSavePaymentMethod, `{"id":"{card}","expires":"2031-01"}`,
			OpSavePaymentMethod, `{"id":"{card}","name":"Card"}`, "card",
		},
		{
			"a corrected bill", OpUpdateCharge, `{"charge_id":"{bill}","amount":"4.90"}`,
			OpUpdateCharge, `{"charge_id":"{bill}","note":"x"}`, "aws",
		},
		{
			"the bill itself", OpRecordCharges, `{"id":"{aws}","charges":[
				{"amount":"4.20","currency":"USD","date":"2026-12-27"}]}`,
			OpRecordCharges, `{"id":"{aws}","charges":[{"amount":"0","currency":"USD",
				"date":"2026-12-28","billing_date":"2027-01-03"}]}`, "aws",
		},
		{
			"a removed subscription", OpRemoveSubscription, `{"id":"{spotify}"}`,
			OpUpdatePrice, `{"price_id":"{price}","amount":"109.90"}`, "spotify",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fixture := example(t)
			spotify := fixture.must("get_subscription", `{"id":"{spotify}"}`)
			fixture.ids["price"] = at(spotify, "subscription.price.id").(string)
			aws := fixture.must("get_subscription", `{"id":"{aws}"}`)
			fixture.ids["bill"] = at(aws, "subscription.charges.0.receipt.id").(string)

			on := fixture.ids[test.on]
			seen := map[string]string{on: fixture.revs()[on]}

			fixture.must(test.elsewhere, test.input)

			before := fixture.revs()
			err := fixture.based(test.save, test.saved, seen)

			if codeOf(err) != CodeChanged {
				t.Fatalf("answered %v", err)
			}

			if !maps.Equal(before, fixture.revs()) {
				t.Error("a refused change was saved")
			}

			if test.elsewhere == OpRemoveSubscription {
				return
			}

			err = fixture.based(test.save, test.saved, map[string]string{on: before[on]})
			if err != nil {
				t.Errorf("based on the current record: %v", err)
			}
		})
	}
}

func codeOf(err error) string {
	refusal, ok := errors.AsType[*Error](err)
	if !ok {
		return ""
	}

	return refusal.Code
}

func TestDismissingWhatHasBecomeAPair(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("plan", `{"name":"Plan","amount":"100","interval_unit":"week",
		"first_charge_on":"2026-11-02"}`)
	fixture.must(OpRecordCharges, `{"id":"{plan}","charges":[
		{"source":"statement","amount":"60","currency":"TRY","date":"2026-12-08"},
		{"source":"statement","amount":"100","currency":"TRY","date":"2026-12-05"},
		{"amount":"60","currency":"TRY","date":"2026-12-02"}]}`)

	plan := fixture.must("get_subscription", `{"id":"{plan}"}`)
	waiting := fixture.must("get_overview", `{}`)
	fixture.check(waiting, map[string]any{
		"to_check.0.charge.date": "2026-12-02", "to_check.0.charge.statement": nil,
	})
	fixture.ids["price"] = at(plan, "subscription.price.id").(string)
	fixture.ids["receipt"] = at(waiting, "to_check.0.charge.waiting.charge_id").(string)
	id := fixture.ids["plan"]
	seen := map[string]string{id: fixture.revs()[id]}

	fixture.must(OpUpdatePrice, `{"price_id":"{price}","interval_unit":"month"}`)
	fixture.check(fixture.must("get_overview", `{}`), map[string]any{
		"to_check.0.charge.receipt.date":   "2026-12-02",
		"to_check.0.charge.statement.date": "2026-12-08",
	})

	err := fixture.based(OpDecideCharge, `{"charge_id":"{receipt}","answer":"dismiss"}`, seen)
	if codeOf(err) != CodeChanged {
		t.Errorf("answered %v", err)
	}

	fixture.check(fixture.must("get_subscription", `{"id":"{plan}"}`),
		map[string]any{"subscription.removed.len": 0})
}

func TestRatesThatChangeWhatAChargeIs(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("bill", `{"name":"Bill","kind":"variable","currency":"EUR","interval_unit":"month",
		"first_charge_on":"2026-12-03"}`)
	fixture.add("plan", `{"name":"Plan","amount":"10","currency":"EUR","interval_unit":"month",
		"first_charge_on":"2026-12-05"}`)
	fixture.must(OpRecordCharges, `{"id":"{bill}","charges":[
		{"amount":"4.70","currency":"EUR","date":"2026-12-03"},
		{"source":"statement","amount":"272.60","currency":"TRY","date":"2026-12-04"}]}`)
	fixture.check(fixture.must("get_overview", `{}`), map[string]any{"to_check.len": 1})

	before := fixture.revs()
	source := fixture.rates.(*fakeRates)
	source.known["EUR"] = "58"

	err := source.Update(t.Context(), rates.Needs{"EUR": day("2026-12-01")})
	if err != nil {
		t.Fatal(err)
	}

	fixture.check(fixture.must("get_overview", `{}`), map[string]any{"to_check.len": 0})

	after := fixture.revs()
	if before[fixture.ids["bill"]] == after[fixture.ids["bill"]] {
		t.Error("the two records are one charge now, and the rev is the same")
	}

	if before[fixture.ids["plan"]] != after[fixture.ids["plan"]] {
		t.Error("a new estimate changed the rev")
	}
}

func TestChangesThatDoNotSayWhatTheySaw(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	fixture.must(OpRecordCharges, `{"id":"{aws}","charges":[
		{"amount":"9","currency":"USD","date":"2026-12-04","source":"receipt"}]}`)

	spotify := fixture.must("get_subscription", `{"id":"{spotify}"}`)
	fixture.ids["price"] = at(spotify, "subscription.price.id").(string)
	aws := fixture.must("get_subscription", `{"id":"{aws}"}`)
	fixture.ids["bill"] = at(aws, "subscription.charges.0.receipt.id").(string)
	fixture.ids["other"] = at(fixture.must(OpSavePaymentMethod, `{"name":"Other"}`),
		"payment_method.id").(string)

	revs := fixture.revs()
	other := map[string]string{fixture.ids["other"]: revs[fixture.ids["other"]]}

	for tool, input := range map[string]string{
		OpUpdateSubscription: `{"id":"{spotify}","notes":"x"}`,
		OpChangePrice:        `{"id":"{spotify}","amount":"109.90"}`,
		OpUpdatePrice:        `{"price_id":"{price}","amount":"109.90"}`,
		OpEndSubscription:    `{"id":"{spotify}"}`,
		OpResumeSubscription: `{"id":"{ended}"}`,
		OpRemoveSubscription: `{"id":"{spotify}"}`,
		OpRecordCharges: `{"id":"{vpn}","charges":[
			{"amount":"1","currency":"USD","kind":"extra","date":"2026-12-01"}]}`,
		OpDecideCharge:        `{"charge_id":"{bill}","answer":"dismiss"}`,
		OpUpdateCharge:        `{"charge_id":"{bill}","note":"x"}`,
		OpRemoveCharges:       `{"charge_ids":["{bill}"]}`,
		OpSavePaymentMethod:   `{"id":"{card}","name":"Card"}`,
		OpMoveSubscriptions:   `{"from":"{card}","to":"{other}"}`,
		OpRemovePaymentMethod: `{"id":"{card}"}`,
	} {
		if tool == OpResumeSubscription {
			fixture.add("ended", `{"name":"Old","amount":"5","interval_unit":"month",
				"first_charge_on":"2026-02-05","ends_on":"2027-06-05"}`)
		}

		err := fixture.based(tool, input, nil)
		if codeOf(err) != CodeConflict || !strings.Contains(err.Error(), "reload the app") {
			t.Errorf("%s without seen answered %v", tool, err)
		}

		// Another record doesn't stand for it.
		err = fixture.based(tool, input, other)
		if codeOf(err) != CodeChanged {
			t.Errorf("%s based on something else answered %v", tool, err)
		}
	}

	// The version before this one named the price.
	err := fixture.based(OpUpdatePrice, `{"price_id":"{price}","amount":"109.90"}`,
		map[string]string{fixture.ids["price"]: "0123456789abcdef"})
	if codeOf(err) != CodeConflict {
		t.Errorf("an earlier version of the app got %v", err)
	}

	err = fixture.based(OpAddSubscription, `{"name":"New","amount":"5","interval_unit":"month",
		"first_charge_on":"2026-12-05","paid_with":"{card}"}`, nil)
	if err != nil {
		t.Errorf("a new one needs nothing: %v", err)
	}
}

func TestMovingWhatWasSeen(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	fixture.ids["other"] = at(fixture.must(OpSavePaymentMethod, `{"name":"Other"}`),
		"payment_method.id").(string)

	revs, seen := fixture.revs(), make(map[string]string)
	for _, name := range []string{"card", "other", "spotify", "netflix"} {
		seen[fixture.ids[name]] = revs[fixture.ids[name]]
	}

	fixture.must(OpUpdateSubscription, `{"id":"{aws}","paid_with":"{card}"}`)

	move := `{"from":"{card}","to":"{other}"}`

	err := fixture.based(OpMoveSubscriptions, move, seen)
	if codeOf(err) != CodeChanged {
		t.Errorf("a subscription that wasn't shown: %v", err)
	}

	seen[fixture.ids["aws"]] = fixture.revs()[fixture.ids["aws"]]

	err = fixture.based(OpMoveSubscriptions, move, seen)
	if err != nil {
		t.Error(err)
	}
}

func TestARepeatedRequestIsNotOutdated(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	id := fixture.ids["spotify"]
	input := json.RawMessage(`{"id":"` + id + `","notes":"x"}`)
	ctx := WithOp(t.Context(), ActorPWA, newID(), OpUpdateSubscription, input,
		map[string]string{id: fixture.revs()[id]})

	for range 2 { // The first one changes what it is based on.
		_, err := fixture.Writes()[OpUpdateSubscription](ctx, input)
		if err != nil {
			t.Fatal(err)
		}
	}
}
