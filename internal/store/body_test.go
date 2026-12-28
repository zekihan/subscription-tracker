package store

import (
	"strings"
	"testing"
)

func TestBodyIsStoredSmaller(t *testing.T) {
	t.Parallel()

	text := `[{"table":"charges","id":"01MAYDD8SEBKZK9XJ2M0B4T5QW","after":{"original_amount":null,` +
		`"original_currency":null,"billing_date":null,"decision":null,"removed_at":null,` +
		`"id":"01MAYDD8SEBKZK9XJ2M0B4T5QW","subscription_id":"01MAYDD8S7M3V1QJ0F2H6N8RTA",` +
		`"source":"receipt","kind":"regular","currency":"USD","note":"","amount":999,` +
		`"recorded_at":1798448400000000,"date":"2026-12-05","keep_price":false}}]`

	stored, err := Body(text).Value()
	if err != nil {
		t.Fatal(err)
	}

	packed, ok := stored.([]byte)
	if !ok || len(packed) > len(text)/3 {
		t.Errorf("%d bytes of %d", len(packed), len(text))
	}

	var body Body

	for _, value := range []any{packed, text} {
		err = body.Scan(value)
		if err != nil || string(body) != text {
			t.Errorf("read %q: %v", body, err)
		}
	}

	err = body.Scan([]byte(strings.Repeat("x", 9)))
	if err == nil {
		t.Error("broken data was read")
	}
}
