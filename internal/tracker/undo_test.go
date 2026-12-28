//nolint:forcetypeassert // A wrong shape fails the test.
package tracker

import (
	"encoding/json"
	"testing"
)

// seen is everything the app shows, without the history and what was removed.
// The revs also cover what was removed.
func (fixture *app) seen() string {
	fixture.t.Helper()

	snapshot, err := fixture.Snapshot(fixture.t.Context())
	if err != nil {
		fixture.t.Fatal(err)
	}

	snapshot.History = HistoryOutput{NextCursor: nil, Changes: nil}
	snapshot.Revs = nil

	for index := range snapshot.Subscriptions {
		snapshot.Subscriptions[index].Removed = nil
	}

	encoded, err := json.Marshal(snapshot)
	if err != nil {
		fixture.t.Fatal(err)
	}

	return string(encoded)
}

func TestUndoEveryKindOfChange(t *testing.T) {
	t.Parallel()

	const waiting = `{"id":"{aws}","charges":[
		{"source":"statement","amount":"268","currency":"TRY","date":"2026-12-04"},
		{"amount":"9","currency":"USD","date":"2026-12-12"}]}`

	for _, test := range []struct{ name, tool, input, before, beforeInput string }{
		{"add", OpAddSubscription, `{"name":"New","amount":"5","interval_unit":"month",
			"first_charge_on":"2026-12-01","trial_started_on":"2026-11-01","ends_on":"2027-06-01"}`, "", ""},
		{"update", OpUpdateSubscription, `{"id":"{vpn}","notice_days":14,"add_tags":["x"]}`, "", ""},
		{"remove", OpRemoveSubscription, `{"id":"{aws}"}`, "", ""},
		{"change price", OpChangePrice, `{"id":"{spotify}","amount":"119.90"}`, "", ""},
		{"replace price", OpChangePrice, `{"id":"{netflix}","amount":"319.90","from":"2026-12-14"}`, "", ""},
		{"move billing day", OpChangePrice, `{"id":"{spotify}","first_charge_on":"2026-12-20"}`, "", ""},
		{
			"correct price", OpUpdatePrice, `{"price_id":"{price}","amount":"1","first_charge_on":"2026-12-20"}`,
			"", "",
		},
		{"remove price", OpRemovePrice, `{"price_id":"{price}"}`, "", ""},
		{"record", OpRecordCharges, `{"id":"{aws}","charges":[{"source":"statement","amount":"242.38",
			"currency":"TRY","date":"2026-12-04"},{"amount":"1","currency":"USD","kind":"extra"}]}`, "", ""},
		{"end", OpEndSubscription, `{"id":"{netflix}"}`, "", ""},
		{"resume", OpResumeSubscription, `{"id":"{netflix}"}`, OpEndSubscription, `{"id":"{netflix}"}`},
		{
			"resume later", OpResumeSubscription, `{"id":"{netflix}","amount":"300"}`,
			OpEndSubscription, `{"id":"{netflix}","ends_on":"2026-10-14"}`,
		},
		{"card", OpSavePaymentMethod, `{"name":"Other"}`, "", ""},
		{"card change", OpSavePaymentMethod, `{"id":"{card}","expires":"2027-01"}`, "", ""},
		{
			"move", OpMoveSubscriptions, `{"from":"{card}","to":"Other"}`,
			OpSavePaymentMethod, `{"name":"Other"}`,
		},
		{"remove card", OpRemovePaymentMethod, `{"id":"{card}"}`, "", ""},
		{"correct charge", OpUpdateCharge, `{"charge_id":"{charge}","amount":"5","date":"2026-12-04"}`, "", ""},
		{"remove charge", OpRemoveCharges, `{"charge_ids":["{charge}"]}`, "", ""},
		{
			"pair", OpDecideCharge, `{"charge_id":"{charge}","answer":"pair","other_id":"{line}"}`,
			OpRecordCharges, waiting,
		},
		{"answer add", OpDecideCharge, `{"charge_id":"{charge}","answer":"add"}`, OpRecordCharges, waiting},
		{
			"answer replace", OpDecideCharge, `{"charge_id":"{charge}","answer":"replace","other_id":"{line}"}`,
			OpRecordCharges, waiting,
		},
		{"dismiss", OpDecideCharge, `{"charge_id":"{charge}","answer":"dismiss"}`, OpRecordCharges, waiting},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			fixture := example(t)
			netflix := fixture.must("get_subscription", `{"id":"{netflix}"}`)
			fixture.ids["price"] = at(netflix, "subscription.prices.0.id").(string)
			aws := fixture.must("get_subscription", `{"id":"{aws}"}`)
			fixture.ids["charge"] = at(aws, "subscription.charges.0.receipt.id").(string)

			if test.before != "" {
				result := fixture.must(test.before, test.beforeInput)
				if id, ok := at(result, "results.0.charge_ids.0").(string); ok {
					fixture.ids["line"] = id
				}
			}

			start := fixture.seen()
			change := fixture.must(test.tool, test.input)
			after := fixture.seen()

			if change["changed"] != true || after == start {
				t.Fatalf("nothing changed: %v", change)
			}

			want := []string{start, after, start}
			for round, id := 0, change["change_id"].(string); round < len(want); round++ {
				fixture.check(fixture.must("list_history", `{"limit":1}`),
					map[string]any{"changes.0.can_undo": true, "changes.0.id": id})

				undo, err := fixture.do(ActorPWA, "undo", `{"change_id":"`+id+`"}`)
				if err != nil {
					t.Fatalf("undo %d: %v", round, err)
				}

				if got := fixture.seen(); got != want[round] {
					t.Fatalf("undo %d:\n got %s\nwant %s", round, got, want[round])
				}

				id = undo["change_id"].(string)
			}
		})
	}
}

func TestUndoTexts(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	id := fixture.must(OpUpdateSubscription, `{"id":"{vpn}","notice_days":1}`)["change_id"].(string)

	for _, want := range []string{
		"VPN: 1 day's notice", "Undid: VPN: 1 day's notice", "Restored: VPN: 1 day's notice",
		"Undid: VPN: 1 day's notice",
	} {
		fixture.check(
			fixture.must("list_history", `{"limit":1}`),
			map[string]any{"changes.0.text": want},
		)
		id = fixture.must("undo", `{"change_id":"`+id+`"}`)["change_id"].(string)
	}
}

func TestChangedSince(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	change := func(tool, input string) string {
		return fixture.must(tool, input)["change_id"].(string)
	}
	undo := func(id string) error {
		_, err := fixture.do(ActorClaude, "undo", `{"change_id":"`+id+`"}`)

		return err
	}

	fourteen := change(OpUpdateSubscription, `{"id":"{vpn}","notice_days":14}`)
	seven := change(OpUpdateSubscription, `{"id":"{vpn}","notice_days":7}`)

	if undo(fourteen) == nil {
		t.Error("an older change of the same record was undone")
	}

	if undo(seven) != nil || undo(fourteen) != nil {
		t.Error("changes can't be undone one after the other")
	}

	// Charges recorded since don't stand in the way of undoing a price change
	// or a move, only of undoing the adding of the subscription.
	fixture.add(
		"app",
		`{"name":"App","amount":"5","interval_unit":"month","first_charge_on":"2026-10-01"}`,
	)

	added := at(fixture.must("list_history", `{"limit":1}`), "changes.0.id").(string)
	price := change(OpChangePrice, `{"id":"{app}","amount":"6","from":"2026-12-01"}`)
	recorded := change(OpRecordCharges,
		`{"id":"{app}","charges":[{"amount":"6","currency":"TRY","date":"2026-12-01"}]}`)

	if undo(added) == nil {
		t.Error("a subscription with a newer price was taken back")
	}

	err := undo(price)
	if err != nil {
		t.Errorf("a price change before a charge: %v", err)
	}

	if undo(added) == nil {
		t.Error("a subscription with a charge was taken back")
	}

	if undo(recorded) != nil || undo(added) != nil {
		t.Error("a subscription can't be taken back once its charge is")
	}

	// A card that is in use can't be taken back, and a subscription comes back
	// without the card that was removed meanwhile.
	card := fixture.must(OpSavePaymentMethod, `{"name":"Other"}`)
	fixture.ids["other"] = at(card, "payment_method.id").(string)
	fixture.must(OpUpdateSubscription, `{"id":"{vpn}","paid_with":"{other}"}`)

	if undo(card["change_id"].(string)) == nil {
		t.Error("a card in use was taken back")
	}

	removed := change(OpRemoveSubscription, `{"id":"{vpn}"}`)

	fixture.must(OpRemovePaymentMethod, `{"id":"{other}"}`)

	err = undo(removed)
	if err != nil {
		t.Fatal(err)
	}

	fixture.check(fixture.must("get_subscription", `{"id":"{vpn}"}`),
		map[string]any{"subscription.paid_with": nil, "subscription.name": "VPN"})
}

func TestUndoneChargesStayKnown(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	entry := `{"id":"{spotify}","charges":[{"amount":"99.90","currency":"TRY","date":"2026-12-05"}]}`
	recorded := fixture.must(OpRecordCharges, entry)
	fixture.must("undo", `{"change_id":"`+recorded["change_id"].(string)+`"}`)

	fixture.check(fixture.must(OpRecordCharges, entry),
		map[string]any{"results.0.result": "removed before", "changed": false})
	fixture.check(
		fixture.must(OpRecordCharges,
			`{"id":"{spotify}","charges":[{"source":"statement","amount":"99.90","currency":"TRY",
			"date":"2026-12-06"}]}`),
		map[string]any{
			"results.0.result":         "waiting",
			"results.0.waiting.reason": "removed_earlier",
		},
	)
}

func TestUndoKeepsPricesConsistent(t *testing.T) {
	t.Parallel()

	fixture := example(t)
	netflix := fixture.must("get_subscription", `{"id":"{netflix}"}`)
	fixture.ids["old"] = at(netflix, "subscription.prices.1.id").(string)

	increase := at(fixture.must("list_history", `{"subscription_id":"{netflix}"}`), "changes.0.id")
	fixture.must(OpRemovePrice, `{"price_id":"{old}"}`)

	// The increase is the only price left, so it can't be taken back.
	fixture.refuse("undo", `{"change_id":"`+increase.(string)+`"}`, "changed since")
	fixture.check(fixture.must("list_history", `{"subscription_id":"{netflix}"}`),
		map[string]any{"changes.0.can_undo": true, "changes.1.can_undo": false})
}

func TestUndoLeavesNoPairOfTwoReceipts(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("plan", `{"name":"Plan","kind":"variable","currency":"TRY","interval_unit":"month",
		"first_charge_on":"2026-12-01"}`)
	recorded := fixture.must(OpRecordCharges, `{"id":"{plan}","charges":[
		{"amount":"100","currency":"TRY","date":"2026-12-01"},
		{"amount":"120","currency":"TRY","date":"2026-12-02"}]}`)
	fixture.ids["receipt"] = at(recorded, "results.0.charge_ids.0").(string)
	fixture.ids["line"] = at(recorded, "results.1.charge_ids.0").(string)

	corrected := fixture.must(OpUpdateCharge, `{"charge_id":"{line}","source":"statement"}`)
	waiting := at(fixture.must("get_overview", `{}`), "to_check.0.charge.waiting.charge_id")
	other := fixture.ids["receipt"]

	if waiting == other {
		other = fixture.ids["line"]
	}

	fixture.must(OpDecideCharge,
		`{"charge_id":"`+waiting.(string)+`","answer":"pair","other_id":"`+other+`"}`)

	undo := `{"change_id":"` + corrected["change_id"].(string) + `"}`
	fixture.refuse("undo", undo, "changed since")
	fixture.check(fixture.must("list_history", `{}`), map[string]any{
		"changes.0.can_undo": true, "changes.1.can_undo": false,
	})
}

func TestUndoPutsNoPauseBeforeTheStart(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("plan", `{"name":"Plan","amount":"100","interval_unit":"month",
		"first_charge_on":"2027-02-05"}`)
	older := fixture.must(OpChangePrice, `{"id":"{plan}","amount":"90","from":"2026-01-05"}`)
	fixture.must(OpEndSubscription, `{"id":"{plan}","ends_on":"2026-03-05"}`)
	fixture.must(OpResumeSubscription, `{"id":"{plan}","first_charge_on":"2027-02-05"}`)
	fixture.refuse("undo", `{"change_id":"`+older["change_id"].(string)+`"}`, "changed since")
	fixture.check(fixture.must(OpEndSubscription, `{"id":"{plan}"}`),
		map[string]any{"subscription.status": "ended"})
}

func TestDatesBefore2000(t *testing.T) {
	t.Parallel()

	fixture := example(t)

	for _, first := range []string{"1970-01-01", "1999-12-31"} {
		fixture.refuse(OpAddSubscription, `{"name":"Old","amount":"5","currency":"EUR",
			"interval_unit":"month","first_charge_on":"`+first+`"}`,
			"first_charge_on must not be before 2000")
		fixture.refuse(OpRecordCharges, `{"id":"{aws}","charges":[
			{"amount":"5","currency":"USD","date":"`+first+`"}]}`,
			"charges[0].date: must not be before 2000")
	}

	fixture.add("old", `{"name":"Old","amount":"5","interval_unit":"year",
		"first_charge_on":"2000-01-01"}`)
}

func TestAnAnswerAboutWhatIsNoLineAnyMore(t *testing.T) {
	t.Parallel()

	fixture := newApp(t)
	fixture.add("plan", `{"name":"Plan","kind":"variable","currency":"TRY","interval_unit":"month",
		"first_charge_on":"2026-12-01"}`)
	recorded := fixture.must(OpRecordCharges, `{"id":"{plan}","charges":[
		{"amount":"100","currency":"TRY","date":"2026-12-01"},
		{"amount":"120","currency":"TRY","date":"2026-12-03"}]}`)
	fixture.ids["first"] = at(recorded, "results.0.charge_ids.0").(string)
	fixture.ids["second"] = at(recorded, "results.1.charge_ids.0").(string)

	corrected := fixture.must(OpUpdateCharge, `{"charge_id":"{second}","source":"statement"}`)
	fixture.must(OpDecideCharge, `{"charge_id":"{first}","answer":"pair","other_id":"{second}"}`)
	fixture.must(OpRemoveCharges, `{"charge_ids":["{first}"]}`)
	fixture.must("undo", `{"change_id":"`+corrected["change_id"].(string)+`"}`)
	fixture.must(OpDecideCharge, `{"charge_id":"{first}","answer":"add"}`)
	fixture.check(fixture.must("get_overview", `{}`), map[string]any{
		"so_far.text": "220,00 TRY", "to_check.len": 0,
	})
}
