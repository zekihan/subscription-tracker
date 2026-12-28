package tracker

import (
	"encoding/json"
	"fmt"

	"github.com/zekihan/subscription-tracker/internal/rules"
	"github.com/zekihan/subscription-tracker/internal/store"
)

const revLength = 16

// together names the records of a charge, and why it waits because of which
// others.
type together struct {
	Reason  string     `json:"reason,omitempty"`
	Records []string   `json:"records"`
	Repeats []string   `json:"repeats,omitempty"`
	Hits    [][]string `json:"hits,omitempty"`
}

// revs returns a short hash of every subscription and payment method by its
// ID. That of a subscription covers everything recorded about it, and what the
// rules make of its charge records.
func (current *state) revs() (map[string]string, error) {
	revs := make(map[string]string, len(current.methods)+len(current.subs))

	for index := range current.methods {
		rev, err := revOf(current.methods[index])
		if err != nil {
			return nil, err
		}

		revs[current.methods[index].ID] = rev
	}

	for _, sub := range current.subs {
		rev, err := revOf(current.everything(sub))
		if err != nil {
			return nil, err
		}

		revs[sub.row.ID] = rev
	}

	return revs, nil
}

func (current *state) everything(sub *subscription) []any {
	counted, waiting := sub.Counted(), sub.Waiting()
	all := make([]any, 0, 1+len(sub.Prices)+len(sub.Charges)+len(counted)+len(waiting))
	all = append(all, current.before[key{store.Subscriptions, sub.row.ID}])

	for _, price := range sub.Ordered() {
		all = append(all, priceRow(sub.row.ID, price))
	}

	for _, record := range sub.Charges {
		all = append(all, chargeRow(sub.row.ID, record))
	}

	for _, charge := range counted {
		all = append(all, together{
			Reason: "", Records: idsOf(charge.Records()), Repeats: idsOf(charge.Repeats), Hits: nil,
		})
	}

	for _, charge := range waiting {
		hits := make([][]string, 0, len(charge.Hits))
		for _, hit := range charge.Hits {
			hits = append(hits, idsOf(hit.Records()))
		}

		all = append(all, together{
			Reason: charge.Reason, Records: idsOf(charge.Records()),
			Repeats: idsOf(charge.Repeats), Hits: hits,
		})
	}

	return all
}

func idsOf(records []*rules.Record) []string {
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.ID)
	}

	return ids
}

func revOf(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("encode record: %w", err)
	}

	return digest(encoded)[:revLength], nil
}

func changedElsewhere() *Error {
	return &Error{
		Code: CodeChanged, Message: "this was changed elsewhere meanwhile", field: "", rule: "",
	}
}

func outdatedApp() *Error {
	return conflict("this page is from before an update; reload the app and try again")
}

// unchangedSince refuses a change that is based on a subscription or payment
// method that was changed or removed meanwhile.
func (current *state) unchangedSince(seen map[string]string) error {
	if len(seen) == 0 {
		return nil
	}

	revs, err := current.revs()
	if err != nil {
		return err
	}

	for id := range seen {
		_, price := current.before[key{store.Prices, id}]
		_, charge := current.before[key{store.Charges, id}]

		// An earlier version of the app named these.
		if price || charge || !validID(id) {
			return outdatedApp()
		}
	}

	for id, rev := range seen {
		if revs[id] != rev || rev == "" {
			return changedElsewhere()
		}
	}

	return nil
}

// covered refuses a change by the app to a subscription or payment method that
// it didn't say it had seen. An undo compares the records by itself.
func (current *state) covered(caller Caller, op string, edits []edit) error {
	if caller.OpID == "" || op == opUndo {
		return nil
	}

	for _, one := range edits {
		id := one.ID

		if one.Table != store.PaymentMethods && one.Table != store.Subscriptions {
			row, err := decodeRow(one.Table, firstOf(one.After, one.Before))
			if err != nil {
				return err
			}

			id = subscriptionOf(row)
		}

		_, sub := current.before[key{store.Subscriptions, id}]
		_, method := current.before[key{store.PaymentMethods, id}]

		if _, seen := caller.Seen[id]; seen || !sub && !method {
			continue // A new one can't have been seen.
		}

		if len(caller.Seen) == 0 {
			return outdatedApp()
		}

		return changedElsewhere()
	}

	return nil
}

func firstOf(left, right json.RawMessage) json.RawMessage {
	if left != nil {
		return left
	}

	return right
}
