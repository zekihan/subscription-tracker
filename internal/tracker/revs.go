package tracker

import "strings"

const (
	revLength = 16

	// The prices of a subscription have a rev together, and so have its charges,
	// under its ID and this. Those also change when one is added.
	pricesOf  = "/prices"
	chargesOf = "/charges"
)

// revs returns a short hash of every stored record by its ID.
func (current *state) revs() (map[string]string, error) {
	revs := make(map[string]string, len(current.before)+2*len(current.subs))

	for name, row := range current.before {
		encoded, err := encodeRow(row)
		if err != nil {
			return nil, err
		}

		revs[name.id] = digest(encoded)[:revLength]
	}

	for _, sub := range current.subs {
		prices := make([]string, 0, len(sub.Prices))
		for _, price := range sub.Ordered() {
			prices = append(prices, revs[price.ID])
		}

		charges := make([]string, 0, len(sub.Charges))
		for _, record := range sub.Charges {
			charges = append(charges, revs[record.ID])
		}

		revs[sub.row.ID+pricesOf] = digest([]byte(strings.Join(prices, " ")))[:revLength]
		revs[sub.row.ID+chargesOf] = digest([]byte(strings.Join(charges, " ")))[:revLength]
	}

	return revs, nil
}

// unchangedSince refuses a change that is based on records that were changed or
// deleted meanwhile.
func (current *state) unchangedSince(seen map[string]string) error {
	if len(seen) == 0 {
		return nil
	}

	revs, err := current.revs()
	if err != nil {
		return err
	}

	for id, rev := range seen {
		if revs[id] != rev || rev == "" {
			return &Error{
				Code: CodeChanged, Message: "this was changed elsewhere meanwhile",
				field: "", rule: "",
			}
		}
	}

	return nil
}
