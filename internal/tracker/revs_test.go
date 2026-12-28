//nolint:forcetypeassert // A wrong shape fails the test.
package tracker

import (
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"testing"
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
		// Save is what the form then sends, based on the record in on.
		save, saved, on string
		refused         bool
	}{
		{
			"a corrected interval", OpUpdatePrice,
			`{"price_id":"{price}","interval_unit":"year","interval_count":1}`, OpUpdatePrice,
			`{"price_id":"{price}","amount":"109.90","interval_unit":"month","interval_count":1}`,
			"{price}", true,
		},
		{
			"a new charge", OpRecordCharges, refund,
			OpUpdatePrice, `{"price_id":"{price}","amount":"109.90"}`, "{price}", false,
		},
		{
			"a new charge, to a new price", OpRecordCharges, refund,
			OpChangePrice, `{"id":"{spotify}","amount":"109.90"}`, "{spotify}/prices", false,
		},
		{
			"a new charge, to the details", OpRecordCharges, refund,
			OpUpdateSubscription, `{"id":"{spotify}","notes":"x"}`, "{spotify}", false,
		},
		{
			"another new price", OpChangePrice,
			`{"id":"{spotify}","interval_unit":"year","from":"2027-01-05"}`,
			OpChangePrice, `{"id":"{spotify}","amount":"109.90","interval_unit":"month",
				"interval_count":1,"from":"2027-02-05"}`, "{spotify}/prices", true,
		},
		{
			"another name", OpUpdateSubscription, `{"id":"{spotify}","name":"Music"}`,
			OpUpdateSubscription, `{"id":"{spotify}","notes":"x"}`, "{spotify}", true,
		},
		{
			"an end date", OpEndSubscription, `{"id":"{spotify}"}`,
			OpEndSubscription, `{"id":"{spotify}","ends_on":"2027-03-05"}`, "{spotify}", true,
		},
		{
			"a new expiry date", OpSavePaymentMethod, `{"id":"{card}","expires":"2031-01"}`,
			OpSavePaymentMethod, `{"id":"{card}","name":"Card"}`, "{card}", true,
		},
		{
			"a corrected bill", OpUpdateCharge, `{"charge_id":"{bill}","amount":"4.90"}`,
			OpUpdateCharge, `{"charge_id":"{bill}","note":"x"}`, "{bill}", true,
		},
		{
			"the bill itself", OpRecordCharges, `{"id":"{aws}","charges":[
				{"amount":"4.20","currency":"USD","date":"2026-12-27"}]}`,
			OpRecordCharges, `{"id":"{aws}","charges":[{"amount":"0","currency":"USD",
				"date":"2026-12-28","billing_date":"2027-01-03"}]}`, "{aws}/charges", true,
		},
		{
			"a removed subscription", OpRemoveSubscription, `{"id":"{spotify}"}`,
			OpUpdatePrice, `{"price_id":"{price}","amount":"109.90"}`, "{price}", true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fixture := example(t)
			spotify := fixture.must("get_subscription", `{"id":"{spotify}"}`)
			fixture.ids["price"] = at(spotify, "subscription.price.id").(string)
			aws := fixture.must("get_subscription", `{"id":"{aws}"}`)
			fixture.ids["bill"] = at(aws, "subscription.charges.0.receipt.id").(string)

			on := test.on
			for name, id := range fixture.ids {
				on = strings.ReplaceAll(on, "{"+name+"}", id)
			}

			seen := map[string]string{on: fixture.revs()[on]}
			if seen[on] == "" {
				t.Fatalf("no rev for %s", test.on)
			}

			fixture.must(test.elsewhere, test.input)

			before := fixture.revs()
			err := fixture.based(test.save, test.saved, seen)

			refusal, refused := errors.AsType[*Error](err)
			if refused != test.refused || refused && refusal.Code != CodeChanged {
				t.Fatalf("answered %v", err)
			}

			if !test.refused {
				return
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
