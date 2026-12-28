//nolint:exhaustruct_v5 // Omitted fields are absent values.
package store

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/zekihan/subscription-tracker/internal/caught"
	"github.com/zekihan/subscription-tracker/internal/date"
)

func open(t *testing.T) *Store {
	t.Helper()

	st, err := Open(t.Context(), filepath.Join(t.TempDir(), "tracker #1.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = st.Close() })

	return st
}

func write(t *testing.T, st *Store, run func(context.Context, *Tx) error) {
	t.Helper()

	err := st.Write(t.Context(), run)
	if err != nil {
		t.Fatal(err)
	}
}

func day(t *testing.T, text string) date.Date {
	t.Helper()

	parsed, err := date.Parse(text)
	if err != nil {
		t.Fatal(err)
	}

	return parsed
}

func TestRecordsSurvive(t *testing.T) {
	t.Parallel()

	st := open(t)
	seats, notice, paidWith, amount := 4, 7, "m", int64(9990)
	removed, billingDay, currency, digits := int64(5), 31, "USD", "1234"
	billing := day(t, "2026-12-03")
	expires := billing.Month()

	method := PaymentMethod{ID: "m", Name: "Main card", LastDigits: &digits, Expires: &expires}
	sub := Subscription{
		ID: "s", Name: "Spotify", StatementNames: List[string]{"Spotify AB"},
		Tags: List[string]{"family"}, Members: List[string]{}, Seats: &seats, PaidWith: &paidWith,
		EndDates: List[date.Date]{billing}, NoticeDays: &notice, CreatedAt: 1,
	}
	price := Price{
		ID: "p", SubscriptionID: "s", FirstChargeOn: billing, Kind: "fixed", Amount: &amount,
		Currency: "TRY", IntervalUnit: "month", IntervalCount: 1, BillingDay: &billingDay,
	}
	charge := Charge{
		ID: "c", SubscriptionID: "s", Source: "statement", Kind: "regular", Date: billing,
		Amount: 1, Currency: "TRY", OriginalAmount: &amount, OriginalCurrency: &currency,
		BillingDate: &billing, Decision: &Decision{PairWith: "d", ApartFrom: []string{"e"}},
		RecordedAt: 2, RemovedAt: &removed, Note: "n",
	}

	write(t, st, func(ctx context.Context, tx *Tx) error {
		// The order doesn't matter within a transaction.
		for _, row := range []struct {
			row   any
			table string
		}{{charge, Charges}, {price, Prices}, {sub, Subscriptions}, {method, PaymentMethods}} {
			for range 2 {
				err := tx.Save(ctx, row.table, row.row)
				if err != nil {
					return err
				}
			}
		}

		return nil
	})

	err := st.Read(t.Context(), func(ctx context.Context, tx *Tx) error {
		subs, err := tx.Subscriptions(ctx)
		if err != nil || !reflect.DeepEqual(subs, []Subscription{sub}) {
			t.Errorf("subscriptions = %+v, %v", subs, err)
		}

		prices, err := tx.Prices(ctx)
		if err != nil || !reflect.DeepEqual(prices, []Price{price}) {
			t.Errorf("prices = %+v, %v", prices, err)
		}

		charges, err := tx.Charges(ctx)
		if err != nil || !reflect.DeepEqual(charges, []Charge{charge}) {
			t.Errorf("charges = %+v, %v", charges, err)
		}

		methods, err := tx.PaymentMethods(ctx)
		if err != nil || !reflect.DeepEqual(methods, []PaymentMethod{method}) {
			t.Errorf("methods = %+v, %v", methods, err)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	err = st.Write(t.Context(), func(ctx context.Context, tx *Tx) error {
		return tx.Delete(ctx, Subscriptions, "s")
	})
	if err == nil {
		t.Error("a subscription with prices was deleted")
	}
}

func TestRates(t *testing.T) {
	t.Parallel()

	st := open(t)
	first, last := day(t, "2026-12-01"), day(t, "2026-12-02")

	write(t, st, func(ctx context.Context, tx *Tx) error {
		newest, err := tx.NewestRate(ctx)
		if err != nil || newest != nil {
			t.Errorf("newest = %v, %v", newest, err)
		}

		err = tx.SaveRates(ctx, []Rate{{"USD", "50", last}})
		if err != nil {
			return err
		}

		return tx.SaveRates(ctx,
			[]Rate{{"USD", "49.5", first}, {"USD", "99", last}})
	})

	err := st.Read(t.Context(), func(ctx context.Context, tx *Tx) error {
		rates, err := tx.Rates(ctx)
		if err != nil ||
			!reflect.DeepEqual(rates, []Rate{{"USD", "49.5", first}, {"USD", "50", last}}) {
			t.Errorf("a stored rate never changes: %+v, %v", rates, err)
		}

		ranges, err := tx.RateRanges(ctx)
		if err != nil || ranges["USD"] != (RateRange{"USD", first, last}) {
			t.Errorf("ranges = %+v, %v", ranges, err)
		}

		newest, err := tx.NewestRate(ctx)
		if err != nil || *newest != last {
			t.Errorf("newest = %v, %v", newest, err)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

//nolint:gocognit,gocyclo // One fixture for all queries.
func TestHistory(t *testing.T) {
	t.Parallel()

	st := open(t)
	now := time.Date(2026, time.December, 28, 9, 0, 0, 0, time.UTC)
	undone := "b"

	write(t, st, func(ctx context.Context, tx *Tx) error {
		for _, change := range []Change{
			{ID: "a", Actor: "pwa", CreatedAt: now.Add(-Retention - time.Hour).UnixMicro()},
			{ID: "b", Actor: "pwa", SubscriptionIDs: List[string]{"s", "t"}, CreatedAt: now.UnixMicro()},
			{ID: "c", Actor: "claude", Undoes: &undone, CreatedAt: now.UnixMicro() + 1},
		} {
			err := tx.AddChange(ctx, &change)
			if err != nil {
				return err
			}
		}

		for id, created := range map[string]time.Time{
			"old": now.Add(-OpRetention - time.Hour), "new": now,
		} {
			err := tx.SaveAppliedOp(ctx, id, AppliedOp{Request: "r", Result: "{}"}, created)
			if err != nil {
				return err
			}
		}

		return tx.Prune(ctx, now)
	})

	err := st.Read(t.Context(), func(ctx context.Context, tx *Tx) error {
		all, err := tx.Changes(ctx, "", 1<<62, 10)
		if err != nil || len(all) != 2 || all[0].ID != "c" || all[1].ID != "b" {
			t.Errorf("changes = %+v, %v", all, err)
		}

		one, err := tx.Changes(ctx, "t", 1<<62, 10)
		if err != nil || len(one) != 1 || one[0].ID != "b" {
			t.Errorf("changes of one subscription = %+v, %v", one, err)
		}

		undo, err := tx.LatestUndo(ctx, "b")
		if err != nil || undo == nil || undo.ID != "c" {
			t.Errorf("undo = %+v, %v", undo, err)
		}

		latest, err := tx.LatestChange(ctx, "pwa")
		if err != nil || latest == nil || latest.ID != "b" {
			t.Errorf("latest = %+v, %v", latest, err)
		}

		micros, err := tx.LatestTime(ctx)
		if err != nil || micros != now.UnixMicro()+1 {
			t.Errorf("latest time = %d, %v", micros, err)
		}

		old, err := tx.AppliedOp(ctx, "old")
		if err != nil || old != nil {
			t.Errorf("old op = %+v, %v", old, err)
		}

		recent, err := tx.AppliedOp(ctx, "new")
		if err != nil || recent == nil || recent.Request != "r" {
			t.Errorf("new op = %+v, %v", recent, err)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAPanicRollsBack(t *testing.T) {
	t.Parallel()

	st := open(t)

	err := st.Write(t.Context(), func(ctx context.Context, tx *Tx) error {
		saveErr := tx.SaveRates(ctx, []Rate{{"USD", "50", day(t, "2026-12-01")}})
		if saveErr != nil {
			return saveErr
		}

		panic("private")
	})
	if !errors.Is(err, caught.Err) || strings.Contains(err.Error(), "private") {
		t.Errorf("answered %v", err)
	}

	write(t, st, func(ctx context.Context, tx *Tx) error {
		newest, readErr := tx.NewestRate(ctx)
		if newest != nil {
			t.Errorf("a rate of %s is there", newest)
		}

		return readErr
	})
}
