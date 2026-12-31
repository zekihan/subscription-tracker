package rules

import (
	"errors"
	"fmt"
	"math/big"
	"slices"
	"testing"
	"time"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/money"
)

const (
	spotify = iota
	netflix
	aws
	domain
	vpn
)

// example is section 6 of the design.
func example() []*Subscription {
	bills := variable("2026-10-03", "USD")

	for _, bill := range []*Record{
		receipt("2026-10-03", 410), receipt("2026-11-03", 380), receipt("2026-12-03", 470),
	} {
		bill.ID = newID()
		bills.Charges = append(bills.Charges, bill)
	}

	noticed := withPrices(priced("2025-02-20", Fixed, 9600, "USD", UnitYear, 2))
	noticed.Notice = 7

	return []*Subscription{
		withPrices(monthly("2025-06-05", 9990, "TRY")),
		withPrices(monthly("2026-03-14", 22990, "TRY"), monthly("2026-12-14", 28990, "TRY")),
		bills,
		withPrices(priced("2025-12-10", Fixed, 1044, "USD", UnitYear, 1)),
		noticed,
	}
}

func total(subs []*Subscription, month string) int64 {
	var sum int64
	for _, sub := range subs {
		sum += inMonth(sub, month, today)
	}

	return sum
}

func estimate(subs []*Subscription, on string) int64 {
	var sum int64
	for _, sub := range subs {
		sum += number(sub.MonthlyEstimate(day(on)))
	}

	return sum
}

func TestWorkedExample(t *testing.T) {
	t.Parallel()

	subs := example()
	check(t, time.November.String(), total(subs, "2026-11"), int64(51980))
	check(t, time.December.String(), total(subs, "2026-12"), int64(114680))

	for index, want := range [][3]int64{
		{9990, 9990, 9990}, {22990, 28990, 28990}, {19000, 23500, 21000}, {0, 52200, 4350}, {0, 0, 20000},
	} {
		check(t, fmt.Sprintf("row %d", index), [3]int64{
			inMonth(subs[index], "2026-11", today), inMonth(subs[index], "2026-12", today),
			number(subs[index].MonthlyEstimate(day(today))),
		}, want)
		check(t, "nothing to check", toCheck(subs[index], today), "")
	}

	check(t, "estimate", estimate(subs, today), int64(84330))
	check(t, "homelab", estimate(subs[aws:], today), int64(45350))
	check(t, "family", estimate(subs[:aws], today), int64(38980))

	for index, want := range []string{
		"2027-01-05 charge 9990", "2027-01-14 charge 28990", "2027-01-03 charge 420",
		"2027-12-10 charge 1044", "2027-02-20 charge 9600",
	} {
		rows := subs[index].Upcoming(day(today), UpcomingDays)
		check(t, "upcoming lines", len(rows), 1)
		check(t, "upcoming", upcomingText(rows[0]), want)
	}

	cancel, avoided := subs[vpn].CancelBy(day(today))
	check(t, "VPN: cancel by", orNone(cancel)+" "+orNone(avoided), "2027-02-13 2027-02-20")
}

func TestWorkedExampleChanges(t *testing.T) {
	t.Parallel()

	subs := example()
	check(t, "AWS line", record(subs[aws], line("2026-12-04", 24238)), counted)
	check(t, time.December.String(), total(subs, "2026-12"), int64(115418))
	check(t, "estimate keeps the dollars", estimate(subs, today), int64(84330))
	check(t, "one charge", len(subs[aws].Counted()), 3)
	check(t, "receipt again", record(subs[aws], receipt("2026-12-03", 470)), known)
	check(t, "line again", record(subs[aws], line("2026-12-04", 24238)), known)

	subs = example()
	check(t, "Netflix ends", endOf(t, subs[netflix], today), "2027-01-14")

	for on, want := range map[string]int64{
		today: 84330, "2027-01-13": 84330, "2027-01-14": 55340,
	} {
		check(t, "estimate until it ends, "+on, estimate(subs, on), want)
	}

	subs = example()
	record(subs[domain], receipt("2026-12-18", 522, kind(Refund)))
	record(subs[domain], line("2026-12-21", 26800, kind(Refund)))
	check(t, "December less the refund", total(subs, "2026-12"), int64(87880))
	check(t, "estimate", estimate(subs, today), int64(84330))
}

func TestReceiptsAndStatementsInAnyOrder(t *testing.T) {
	t.Parallel()

	none := func(first string) func() *Subscription {
		return func() *Subscription { return variable(first, "USD") }
	}
	lira := func() *Subscription { return variable("2026-12-03", "TRY") }

	for _, test := range []struct {
		create  func() *Subscription
		label   string
		want    string
		entries []*Record
	}{
		{
			label: "renewal taken four days early", create: usual, want: "2027-01-01 51000 regular / ",
			entries: []*Record{receipt("2026-12-30", 1000), line("2027-01-01", 51000)},
		},
		{
			label: "line 12% off the receipt: the line counts", create: usual,
			want:    "2027-01-02 56000 regular / 2026-12-31 50000 regular",
			entries: []*Record{receipt("2026-12-31", 1000), line("2027-01-02", 56000)},
		},
		{
			label: "two refund receipts, one credit", create: none("2026-01-03"),
			want: "2026-12-28 -50000 refund, 2027-01-02 -52500 refund / ",
			entries: []*Record{
				receipt("2026-12-28", 1000, kind(Refund)), receipt("2027-01-01", 1080, kind(Refund)),
				line("2027-01-02", 52500, kind(Refund)),
			},
		},
		{
			label: "three refunds on the statement", create: none("2026-01-03"),
			want: "2026-12-01 -50000 refund, 2026-12-10 -50000 refund, 2026-12-20 -50000 refund / ",
			entries: []*Record{
				line("2026-12-01", 50000, kind(Refund)), line("2026-12-10", 50000, kind(Refund)),
				line("2026-12-20", 50000, kind(Refund)),
			},
		},
		{
			label: "three mails about one refund", create: none("2026-01-03"),
			want: "2026-12-01 -50000 refund / 2026-12-10 -50000 refund, 2026-12-20 -50000 refund",
			entries: []*Record{
				receiptIn("2026-12-01", 50000, "TRY", kind(Refund)),
				receiptIn("2026-12-10", 50000, "TRY", kind(Refund)),
				receiptIn("2026-12-20", 50000, "TRY", kind(Refund)),
			},
		},
		{
			label: "a chain of mails is one charge", create: none("2026-01-03"),
			want: "2026-12-01 50000 regular / ",
			entries: []*Record{
				receipt("2026-12-01", 1000), receipt("2026-12-06", 1000), receipt("2026-12-12", 1000),
			},
		},
		{
			label: "a chain and its line", create: none("2026-01-01"), want: "2027-01-06 51000 regular / ",
			entries: []*Record{
				receipt("2026-12-25", 1000), receipt("2026-12-31", 1000), receipt("2027-01-06", 1000),
				line("2027-01-06", 51000),
			},
		},
		{
			label: "one receipt read in two ways, and its line", create: usual,
			want: "2027-01-01 51000 regular / 2026-12-31 50000 extra",
			entries: []*Record{
				receipt("2026-12-31", 1000), receipt("2026-12-31", 1000, kind(Extra)),
				line("2027-01-01", 51000),
			},
		},
		{
			label: "two mails, the line and another bill", create: none("2026-12-03"),
			want: "2026-12-04 24238 regular / 2026-12-09 5160 regular",
			entries: []*Record{
				receipt("2026-12-03", 470), receipt("2026-12-04", 470),
				line("2026-12-04", 24238), line("2026-12-09", 5160),
			},
		},
		{
			label: "the second mail is close enough to the line", create: none("2026-01-01"),
			want: "2026-01-05 50000 regular / ",
			entries: []*Record{
				receipt("2025-12-28", 1000), receipt("2026-01-02", 1000), line("2026-01-05", 50000),
			},
		},
		{
			label: "two lines on one day: the lower one counts", create: lira,
			want:    "2026-12-04 10000 regular / 2026-12-04 12000 regular",
			entries: []*Record{line("2026-12-04", 12000), line("2026-12-04", 10000)},
		},
		{
			label:  "a fee of the same amount on the same day waits",
			create: func() *Subscription { return withPrices(monthly("2026-12-01", 10000, "TRY")) },
			want:   "2026-12-01 10000 regular / 2026-12-01 10000 extra",
			entries: []*Record{
				receiptIn("2026-12-01", 10000, "TRY"), receiptIn("2026-12-01", 10000, "TRY", kind(Extra)),
			},
		},
	} {
		inAnyOrder(t, test.label, test.create, test.entries, state, test.want)
	}
}

func TestOneLineReadTwice(t *testing.T) {
	t.Parallel()

	create := func() *Subscription { return variable("2026-12-03", "USD") }
	look := func(sub *Subscription) string {
		return fmt.Sprint(inMonth(sub, "2026-12", today), len(sub.Waiting()), len(sub.Charges))
	}

	for name, want := range map[string]string{Regular: "24238 1 2", Refund: "-24238 1 2"} {
		inAnyOrder(t, "one line read with two printed amounts", create, []*Record{
			line("2026-12-04", 24238, kind(name), printed(470)),
			line("2026-12-04", 24238, kind(name), printed(407)),
			line("2026-12-04", 24238, kind(name)),
		}, look, want)
	}

	inAnyOrder(t, "a refund line read with and without its printed amount", create, []*Record{
		line(
			"2026-12-21",
			26800,
			kind(Refund),
			printed(522),
		),
		line("2026-12-21", 26800, kind(Refund)),
	}, func(sub *Subscription) string {
		return fmt.Sprint(inMonth(sub, "2026-12", today), sub.Counted()[0].Line.Original.Minor)
	}, "-26800 522")
}

func TestReceiptsAndStatements(t *testing.T) {
	t.Parallel()

	sub := usual()
	record(sub, receipt("2026-12-03", 1000))
	record(sub, line("2026-12-04", 50500))
	check(t, "next receipt four days early", record(sub, receipt("2026-12-30", 1000)), counted)
	check(t, "and its line", record(sub, line("2027-01-01", 51000)), counted)
	check(
		t,
		time.January.String(),
		state(sub),
		"2026-12-04 50500 regular, 2027-01-01 51000 regular / ",
	)
	check(t, "charged twice on the card", record(sub, line("2026-12-07", 50500)), waits)
	check(t, "a second mail", record(sub, receipt("2026-12-04", 1000)), repeat)

	sub = variable("2026-12-03", "USD")
	record(sub, receipt("2026-12-03", 400))
	record(sub, line("2026-12-09", 26000, printed(400)))
	check(t, "the statement prints the receipt's amount", len(sub.Counted()), 1)

	sub = variable("2026-12-03", "USD")
	record(sub, receipt("2026-12-03", 400))
	record(sub, line("2026-12-04", 20100, printed(402)))
	check(t, "the statement prints another amount", len(sub.Waiting()), 1)

	sub = variable("2026-01-03", "USD")
	record(sub, receipt("2026-12-05", 900))
	check(t, "a retried payment for another month",
		record(sub, receipt("2027-01-12", 700, billed("2026-11-03"))), counted)
	check(t, "is for that month", orNone(sub.BillingDate(sub.Counted()[1])), "2026-11-03")

	sub = variable("2026-12-03", "TRY")
	record(sub, receiptIn("2026-12-03", 10000, "TRY"))
	record(sub, line("2026-12-04", 10500))
	check(t, "a lira receipt has to agree exactly",
		state(sub), "2026-12-04 10500 regular / 2026-12-03 10000 regular")
	check(t, "and why", sub.Waiting()[0].Reason, AmountsDiffer)

	sub = variable("2026-12-03", "TRY")
	recordCopies(sub, receiptIn("2026-12-09", 5000, "TRY", kind(Refund)), 2)
	check(t, "two equal refunds", state(sub), "2026-12-09 -5000 refund / 2026-12-09 -5000 refund")
	check(t, "and why", sub.Waiting()[0].Reason, SameRefund)

	sub = withPrices(monthly("2026-12-09", 100000, "TRY"))
	record(sub, line("2026-12-09", 101500))
	check(t, "dollar receipt for a lira price", record(sub, receipt("2026-12-09", 2000)), counted)
	check(t, "is one charge", len(sub.Counted()), 1)
	check(t, "and the estimate stays", number(sub.MonthlyEstimate(day(today))), int64(100000))
}

func TestSetupFees(t *testing.T) {
	t.Parallel()

	sub := variable("2026-12-03", "TRY")
	record(sub, receiptIn("2026-12-03", 10000, "TRY"))
	record(sub, receiptIn("2026-12-03", 50000, "TRY", kind(Extra)))
	check(t, "setup fee on a variable plan", number(sub.MonthlyEstimate(day(today))), int64(10000))
	check(t, "in its month", inMonth(sub, "2026-12", today), int64(60000))
	record(sub, line("2026-12-05", 50000))
	record(sub, line("2026-12-05", 10000))
	check(t, "their lines pair", len(sub.Counted())*10+len(sub.Waiting()), 20)
	check(t, "the estimate stays", number(sub.MonthlyEstimate(day(today))), int64(10000))

	sub = withPrices(monthly("2026-12-01", 10000, "TRY"))
	record(sub, receiptIn("2026-12-01", 5000, "TRY", kind(Extra)))
	check(t, "setup fee on a fixed plan", inMonth(sub, "2026-12", today), int64(15000))

	sub = withPrices(monthly("2026-12-01", 10000, "TRY"))
	record(sub, receiptIn("2026-12-01", 10000, "TRY"))
	check(t, "a fee of the same amount on the same day",
		record(sub, receiptIn("2026-12-01", 10000, "TRY", kind(Extra))), waits)
	check(t, "and why", sub.Waiting()[0].Reason, ReadTwice)
	check(t, "doesn't count yet", inMonth(sub, "2026-12", today), int64(10000))
	accept(t, "add", sub.Add(last(sub)))
	check(t, "until it is added", inMonth(sub, "2026-12", today), int64(20000))
}

func TestAnswers(t *testing.T) {
	t.Parallel()

	sub := example()[aws]
	record(sub, line("2026-12-04", 24238))
	check(t, "another bill", record(sub, line("2026-12-09", 5160)), waits)
	check(t, "and why", sub.Waiting()[0].Reason, BillingDateTaken)
	check(t, "to check", toCheck(sub, today), "waits 1")
	check(t, "read again", record(sub, line("2026-12-09", 5160)), known)

	more := last(sub)
	accept(t, "added", sub.Add(more))
	check(t, "and the answer sent twice", errors.Is(sub.Add(more), ErrNotWaiting), true)
	check(t, "both count", len(sub.Counted()), 4)
	check(t, "both in the estimate", number(sub.Expected(sub.Prices[0])),
		money.Round(big.NewRat(1260*50+5160, 150)))

	sub = example()[aws]
	record(sub, line("2026-12-04", 24238))
	record(sub, line("2026-12-09", 5160))
	accept(t, "dismissed", sub.Dismiss(last(sub), tick()))
	check(t, "then read again", record(sub, line("2026-12-09", 5160)), before)
	check(t, "counts nowhere", inMonth(sub, "2026-12", today), int64(24238))

	sub = example()[aws]
	record(sub, receipt("2026-12-12", 520))
	accept(t, "replaced", sub.Replace(last(sub), sub.Charges[2], tick()))
	check(t, time.December.String(), inMonth(sub, "2026-12", today), int64(26000))
	check(t, "then the old receipt again", record(sub, receipt("2026-12-03", 470)), before)
	check(t, time.December.String(), inMonth(sub, "2026-12", today), int64(26000))
	check(t, "and its old line", record(sub, line("2026-12-04", 23600)), waits)

	sub = example()[aws]
	record(sub, line("2026-12-04", 26800))

	far, bill := last(sub), sub.Charges[2]
	check(t, "the line is 14% off: the receipt waits", sub.Waiting()[0].Receipt == bill, true)
	check(t, "and the line counts", inMonth(sub, "2026-12", today), int64(26800))
	accept(t, "the owner says it is the same charge", sub.Pair(bill, far))
	check(t, "one charge", len(sub.Counted())*10+len(sub.Waiting()), 30)
	check(t, time.December.String(), inMonth(sub, "2026-12", today), int64(26800))
	check(t, "expected", number(sub.Expected(sub.Prices[0])), int64(420))

	sub = example()[aws]
	record(sub, line("2026-12-04", 26800))
	accept(t, "another charge", sub.Add(sub.Charges[2]))
	sub.Rates = fixedRates{"USD": big.NewRat(53, 1)}
	sub.Touch()
	check(t, "kept apart when the rate would make them a pair", len(sub.Counted()), 4)

	sub = variable("2026-12-03", "USD")
	record(sub, receipt("2026-12-03", 1000))
	record(sub, line("2026-12-04", 56000))
	record(sub, receipt("2026-12-12", 1200))
	accept(t, "a line has one partner", sub.Pair(sub.Charges[0], sub.Charges[1]))
	check(t, "and no second one",
		errors.Is(sub.Pair(sub.Charges[2], sub.Charges[1]), ErrPaired), true)
	check(
		t,
		time.December.String(),
		state(sub),
		"2026-12-04 56000 regular / 2026-12-12 60000 regular",
	)
}

func TestCopies(t *testing.T) {
	t.Parallel()

	sub := variable("2026-12-03", "TRY")
	check(t, "two equal charges on one day",
		recordCopies(sub, line("2026-12-03", 50000), 2), waits)
	check(t, "one waits", len(sub.Counted())*10+len(sub.Waiting()), 11)
	accept(t, "add", sub.Add(sub.Waiting()[0].Line))
	check(t, "both count", inMonth(sub, "2026-12", today), int64(100000))
	check(t, "read again", recordCopies(sub, line("2026-12-03", 50000), 2), known)
	check(t, "read once", record(sub, line("2026-12-03", 50000)), known)
	check(t, "both still count", inMonth(sub, "2026-12", today), int64(100000))

	sub = variable("2026-12-03", "TRY")
	record(sub, receiptIn("2026-12-03", 500, "TRY"))
	check(t, "a second seat billed three days later",
		record(sub, receiptIn("2026-12-06", 500, "TRY")), repeat)
	accept(t, "add", sub.Add(last(sub)))
	check(t, "both count", inMonth(sub, "2026-12", today), int64(1000))
}

func TestRemovedCharges(t *testing.T) {
	t.Parallel()

	sub := example()[aws]
	removeOne(sub, sub.Charges[2])
	check(t, "undone, then the receipt is read", record(sub, receipt("2026-12-03", 470)), before)
	check(t, "and its line", record(sub, line("2026-12-04", 24238)), waits)
	check(t, "and why", sub.Waiting()[0].Reason, RemovedEarlier)
	check(t, "nothing counts", inMonth(sub, "2026-12", today), int64(0))
	accept(t, "the owner brings it back", sub.Add(sub.Charges[2]))
	check(t, time.December.String(), inMonth(sub, "2026-12", today), int64(24238))
	check(t, "nothing waits", len(sub.Waiting()), 0)

	sub = example()[aws]
	removeOne(sub, sub.Charges[2])
	check(t, "undone, then a second mail", record(sub, receipt("2026-12-04", 470)), waits)

	subs := example()
	record(subs[aws], line("2026-12-04", 24238))
	removeOne(subs[aws], last(subs[aws]))
	check(t, "a statement line is undone: the receipt counts as before",
		[]int64{total(subs, "2026-12"), estimate(subs, today), int64(len(subs[aws].Waiting()))},
		[]int64{114680, 84330, 0})

	sub = variable("2026-12-03", "USD")
	record(sub, line("2026-12-04", 24238))
	record(sub, receipt("2026-12-03", 470))
	removeOne(sub, last(sub))
	check(
		t,
		"a receipt is undone: the line counts as before",
		state(sub),
		"2026-12-04 24238 regular / ",
	)

	sub = variable("2026-12-03", "USD")
	record(sub, receipt("2026-12-03", 470))
	record(sub, receipt("2026-12-04", 470))
	record(sub, line("2026-12-04", 24238))
	sub.RemoveCharges(tick(), sub.Counted()[0].Records()...)
	check(t, "a removed charge takes its repeats along", state(sub), " / ")
}

func TestEarlierRepeatsOfAPairedReceipt(t *testing.T) {
	t.Parallel()

	sub := variable("2026-12-01", "TRY")
	record(sub, receiptIn("2026-12-15", 1000, "TRY", kind(Extra)))
	record(sub, line("2026-12-16", 1200, kind(Extra)))
	bill, entry := sub.Charges[0], sub.Charges[1]
	accept(t, "pair", sub.Pair(bill, entry))
	record(sub, receiptIn("2026-12-09", 1000, "TRY", kind(Extra)))
	record(sub, receiptIn("2026-12-03", 1000, "TRY", kind(Extra)))
	check(t, "one chain", state(sub), "2026-12-16 1200 extra / ")
	check(t, "first mail repeats the paired one", sub.RepeatOf(last(sub)) == bill, true)
	accept(t, "the owner counts the first mail separately", sub.Add(last(sub)))
	check(t, "two charges", state(sub), "2026-12-03 1000 extra, 2026-12-16 1200 extra / ")

	sub = withPrices(monthly("2026-12-01", 0, "TRY"))
	record(sub, receiptIn("2026-12-05", 1000, "TRY"))
	record(sub, line("2026-12-06", 1200))
	accept(t, "pair from the statement", sub.Pair(sub.Charges[1], sub.Charges[0]))
	record(sub, receiptIn("2026-12-04", 1000, "TRY"))
	check(t, "the same receipt stays paired", sub.RepeatOf(last(sub)) == sub.Charges[0], true)
	check(t, "the statement still counts", state(sub), "2026-12-06 1200 regular / ")
}

func TestCorrections(t *testing.T) {
	t.Parallel()

	sub := variable("2026-12-03", "USD")
	record(sub, receipt("2026-12-03", 1000))
	record(sub, line("2026-12-04", 56000))
	accept(t, "pair", sub.Pair(sub.Charges[0], sub.Charges[1]))
	sub.Correct(sub.Charges[1], tick(), newID, func(r *Record) { r.Amount = 57000 })
	check(t, "a corrected line stays paired", state(sub), "2026-12-04 57000 regular / ")

	sub = variable("2026-10-03", "USD")
	record(sub, receipt("2026-12-31", 470))
	corrected := last(sub)
	sub.Correct(corrected, tick(), newID, func(r *Record) { r.On = day("2027-01-01") })
	check(t, "a corrected date still counts", state(sub), "2027-01-01 23500 regular / ")
	check(t, "and the old one is known", record(sub, receipt("2026-12-31", 470)), before)
	sub.Correct(corrected, tick(), newID, func(r *Record) { r.On = day("2027-01-02") })
	check(t, "corrected twice", state(sub), "2027-01-02 23500 regular / ")
	sub.Correct(corrected, tick(), newID, func(r *Record) { r.KeepPrice = true })
	check(t, "a remark leaves no copy", len(sub.Charges), 3)
}

func TestEstimatesInTheCurrencyOfThePrice(t *testing.T) {
	t.Parallel()

	sub := variable("2026-12-03", "USD")
	record(sub, receiptIn("2026-12-03", 1000, "EUR"))
	record(sub, line("2026-12-04", 59000))
	check(t, "euro receipt for a dollar price", number(sub.Expected(sub.Prices[0])), int64(1180))

	sub = variable("2026-12-03", "USD")
	record(sub, line("2026-12-04", 59000, printed(1160)))
	check(t, "the statement prints the price's currency",
		number(sub.Expected(sub.Prices[0])), int64(1160))

	yen := receiptIn(today, 1000, "JPY")
	check(t, "1.000 JPY at 0,25", number(sub.Cost(single(yen))), int64(25000))

	sub = variable("2026-10-01", "TRY")

	sub.Prices = append(sub.Prices, monthly("2027-01-01", 90000, "TRY"))
	for _, bill := range []*Record{
		receiptIn("2026-10-01", 10000, "TRY"), receiptIn("2026-11-01", 10000, "TRY"),
		receiptIn("2026-12-01", 10000, "TRY"), receiptIn("2026-12-28", 90000, "TRY"),
	} {
		record(sub, bill)
	}

	check(
		t,
		"the next price paid early",
		number(sub.MonthlyEstimate(day("2026-12-30"))),
		int64(10000),
	)
}

func TestWeeklyPlans(t *testing.T) {
	t.Parallel()

	weekly := func(first, kind string, amount int64) *Subscription {
		return withPrices(priced(first, kind, amount, "TRY", UnitWeek, 1))
	}
	bill := func(on string) *Record { return receiptIn(on, 1000, "TRY") }

	sub := weekly("2026-12-07", Variable, -1)
	check(t, "two weekly receipts of the same amount", []string{
		record(sub, bill("2026-12-07")), record(sub, bill("2026-12-14")),
		record(sub, line("2026-12-09", 1000)), record(sub, line("2026-12-15", 1000)),
	}, []string{counted, counted, counted, counted})
	check(t, "are two charges", len(sub.Counted()), 2)

	sub = weekly("2026-12-07", Variable, -1)
	for _, on := range []string{"2026-12-07", "2026-12-10", "2026-12-13", "2026-12-14"} {
		record(sub, bill(on))
	}

	check(t, "weekly plans have no repeats", len(sub.Counted())*10+len(sub.Waiting()), 22)

	sub = weekly("2026-12-07", Variable, -1)
	record(sub, bill("2026-12-08"))
	record(sub, bill("2026-12-14"))
	check(t, "two weekly bills", len(sub.Counted()), 2)

	sub = weekly("2026-03-02", Fixed, 10000)
	for _, entry := range []*Record{receiptIn("2026-04-01", 10000, "TRY"), line("2026-04-03", 10000)} {
		record(sub, entry)
		check(
			t,
			"the receipt says which week",
			orNone(sub.BillingDate(sub.Counted()[0])),
			"2026-03-30",
		)
	}
}

func TestChargedAfterTheEnd(t *testing.T) {
	t.Parallel()

	for on, wait := range map[string]int{
		"2026-01-12": 0, // January's payment, a week late.
		"2026-02-03": 1, "2026-02-05": 1, "2026-03-09": 1,
	} {
		sub := withPrices(monthly("2026-01-05", 10000, "TRY"))
		endOf(t, sub, "2026-01-20", "2026-02-05")
		record(sub, line(on, 10000))
		check(t, "ended on 5 February, charged on "+on,
			months(sub, today, "2026-01", "2026-02"), []int64{10000, 0})
		check(t, "waits, "+on, len(sub.Waiting()), wait)
	}

	sub := variable("2026-09-03", "USD")
	record(sub, receipt("2026-09-03", 400))
	record(sub, receipt("2026-10-03", 400))
	endOf(t, sub, "2026-11-20", "2026-12-03")
	check(t, "ended", sub.Ended(day(today)), true)
	check(t, "an ended plan keeps its missing bill", toCheck(sub, today), "missing ['2026-11-03']")
	check(t, "final usage bill after the end", record(sub, receipt("2026-12-03", 120)), counted)
	check(t, "the missing one stays", toCheck(sub, today), "missing ['2026-11-03']")

	sub = withPrices(
		monthly(
			"2026-01-15",
			10000,
			"TRY",
		),
		priced("2026-04-05", Variable, -1, "TRY", UnitMonth, 1),
	)
	sub.EndDates = []date.Date{day("2026-03-15")}
	check(t, "a switch that never happened makes no final bill",
		record(sub, line("2026-04-05", 3000)), waits)
	check(t, "and why", sub.Waiting()[0].Reason, AfterEnd)
}

func TestEnding(t *testing.T) {
	t.Parallel()

	sub := withPrices(monthly("2026-01-05", 1000, "USD"))
	sub.Notice = 30
	cancel, avoided := sub.CancelBy(day(today))
	check(t, "30 days' notice: cancel by", orNone(cancel)+orNone(avoided), "2027-01-062027-02-05")
	check(t, "30 days' notice: ends", endOf(t, sub, today), "2027-02-05")
	check(t, "January is still charged", upcomingDates(sub, today, 30),
		[]string{"2027-01-05", "2027-02-05"})

	sub = withPrices(priced("2025-12-10", Fixed, 1000, "USD", UnitYear, 1))
	sub.Notice = 7
	record(sub, receipt("2026-11-25", 1000))
	cancel, _ = sub.CancelBy(day("2026-11-26"))
	check(t, "already renewed early: cancel by", orNone(cancel), "2027-12-03")
	check(t, "already renewed early: ends", endOf(t, sub, "2026-11-26"), "2027-12-10")

	sub = withPrices(monthly("2027-01-05", 1000, "USD"))
	check(t, "canceled before its only first charge", endOf(t, sub, today), "2027-01-05")
	check(t, "keeps its price", len(sub.Prices), 1)
	check(t, "is never charged", len(sub.BillingDates(day("2028-01-01"))), 0)
	check(t, "costs nothing", number(sub.MonthlyEstimate(day("2027-01-05"))), int64(0))

	sub = withPrices(priced("2026-09-01", Fixed, 1000, "USD", UnitDay, 180))
	sub.EndDates = []date.Date{day("2027-02-28")}
	check(t, "prepaid plan keeps its end", endOf(t, sub, today), "2027-02-28")
	check(t, "and has one", len(sub.EndDates), 1)

	sub = withPrices(monthly("2027-01-05", 1000, "USD"))
	endOf(t, sub, today, "2027-01-05")
	check(t, "ended on the first charge date", len(sub.BillingDates(day("2028-01-01"))), 0)

	sub = withPrices(monthly("2026-10-14", 22990, "TRY"), monthly("2027-06-14", 29990, "TRY"))
	endOf(t, sub, today, "2027-03-14")
	dates := sub.BillingDates(day("2028-01-01"))
	check(t, "canceled before a rise", dates[len(dates)-1].On.String(), "2027-02-14")

	sub = withPrices(monthly("2026-01-03", 0, "TRY"))
	check(t, "a free plan ends today", endOf(t, sub, today), today)
	check(t, "at once", sub.Ended(day(today)), true)

	first := day("2026-12-31")
	_, err := withPrices(monthly("2027-01-05", 1000, "USD")).End(day(today), &first)
	check(t, "an end before the start", errors.Is(err, ErrBeforeStart), true)
}

func TestGaps(t *testing.T) {
	t.Parallel()

	early, late := []int{1, 2, 3}, []int{7, 8, 9, 10, 11, 12}

	sub := withPrices(monthly("2026-01-14", 100, "TRY"), monthly("2027-06-14", 200, "TRY"))
	sub.EndDates = []date.Date{day("2027-09-14")}
	accept(t, "remove", sub.RemovePrice(sub.Prices[1]))
	dates := sub.BillingDates(day("2028-01-01"))
	check(t, "a called-off increase keeps the end", dates[len(dates)-1].On.String(), "2027-08-14")

	sub = gap()
	accept(t, "remove", sub.RemovePrice(sub.Prices[1]))
	check(t, "a resumption that never happened leaves the gap", paidMonths(sub), early)
	check(t, "a price change after the end is refused",
		errors.Is(change(sub, "2027-06-05", false, amountOf(200)), ErrResumeInstead), true)
	check(t, "and changes nothing", paidMonths(sub), early)

	sub = gap()
	accept(t, "change", change(sub, "2027-03-05", false, amountOf(200)))
	check(
		t,
		"a late price change stays before the gap",
		paidMonths(sub),
		slices.Concat(early, late),
	)
	check(t, "its months", months(sub, "2027-08-01", "2027-03", "2027-04", "2027-07"),
		[]int64{200, 0, 100})

	sub = gap()
	check(t, "in the gap", sub.Status(day("2027-06-01")), StatusPaused)
	check(t, "costs nothing", number(sub.MonthlyEstimate(day("2027-06-01"))), int64(0))
	check(t, "resumes", upcomingText(sub.Upcoming(day("2027-06-10"), 30)[0]), "2027-07-05 new 100")
	check(t, "is named so", sub.Upcoming(day("2027-06-10"), 30)[0].Kind, UpcomingResumes)
	endOf(t, sub, "2027-06-01")
	check(t, "the restart is canceled in June", paidMonths(sub), early)
	check(t, "ended", sub.Status(day("2027-06-01")), StatusEnded)

	sub = gap()
	endOf(t, sub, "2027-03-10")
	check(t, "the restart is canceled before the gap", paidMonths(sub), early)
	check(t, "ending", sub.Status(day("2027-03-10")), StatusEnding)

	sub = gap()
	check(
		t,
		"it ended in May, not in April",
		endOf(t, sub, "2027-09-01", "2027-05-05"),
		"2027-05-05",
	)
	check(t, "months", paidMonths(sub), slices.Concat(fromTo(1, 4), late))

	sub = gap()
	endOf(t, sub, "2027-03-10", "2027-05-05")
	check(t, "another end date keeps the planned restart",
		paidMonths(sub), slices.Concat(fromTo(1, 4), late))

	sub = withPrices(monthly("2027-01-05", 10000, "TRY"), monthly("2027-06-05", 12900, "TRY"))
	endOf(t, sub, "2027-12-20", "2027-04-05")
	check(t, "found in December to have ended in April", paidMonths(sub), early)
	check(t, "ended", sub.Status(day("2027-12-20")), StatusEnded)
}

func TestResuming(t *testing.T) {
	t.Parallel()

	late := []int{7, 8, 9, 10, 11, 12}

	sub := gap()
	accept(t, "increase", change(sub, "2027-09-05", false, amountOf(120)))
	accept(t, "older change", change(sub, "2027-02-05", false, amountOf(90)))
	endOf(t, sub, "2027-12-20", "2027-03-05")
	check(
		t,
		"an earlier end leaves the real resumption",
		paidMonths(sub),
		append([]int{1, 2}, late...),
	)

	amounts := make([]int64, 0, len(sub.Prices))
	for _, price := range sub.Ordered() {
		amounts = append(amounts, *price.Amount)
	}

	check(t, "prices", amounts, []int64{100, 90, 100, 120})

	sub = gap()
	accept(t, "increase", change(sub, "2027-09-05", false, amountOf(120)))
	accept(t, "remove", sub.RemovePrice(sub.Ordered()[1]))
	check(t, "it resumed in September, not in July",
		paidMonths(sub), append([]int{1, 2, 3}, fromTo(9, 12)...))

	sub = gap()
	resume(t, sub, "2027-04-05", same)
	check(t, "it never stopped in April", paidMonths(sub), fromTo(1, 12))

	sub = withPrices(monthly("2026-01-05", 10000, "TRY"))
	accept(t, "increase", change(sub, "2026-10-05", false, amountOf(20000)))
	endOf(t, sub, "2026-02-20", "2026-03-05")
	resume(t, sub, "2026-07-05", amountOf(13000))
	check(t, "an increase planned before the end doesn't come back",
		months(sub, today, "2026-02", "2026-03", "2026-06", "2026-07", "2026-10", "2026-12"),
		[]int64{10000, 0, 0, 13000, 13000, 13000})

	sub = gap()
	sub.EndDates = []date.Date{day("2027-05-05")}
	endOf(t, sub, "2027-02-10")
	check(t, "only the restart is canceled", paidMonths(sub), fromTo(1, 4))
	check(t, "ending", sub.Status(day("2027-02-10")), StatusEnding)
	resume(t, sub, "2027-06-01", same)
	check(t, "resumed before the canceled restart",
		paidMonths(sub), append(fromTo(1, 4), fromTo(6, 12)...))

	sub = gap()
	accept(t, "increase", change(sub, "2027-12-05", false, amountOf(300)))
	endOf(t, sub, "2027-08-20", "2027-09-05")
	accept(t, "remove", sub.RemovePrice(sub.Ordered()[1]))
	check(t, "the restart is removed, and its planned increase stays out",
		paidMonths(sub), []int{1, 2, 3})

	sub = example()[netflix]
	endOf(t, sub, today)
	resume(t, sub, today, same)
	resume(t, sub, today, same)
	check(t, "resumed twice", inMonth(sub, "2026-12", today), int64(28990))
	check(t, "as before", len(sub.Prices)*10+len(sub.EndDates), 20)
}

func TestTrials(t *testing.T) {
	t.Parallel()

	sub := trialPlan(today, "2027-01-11")
	check(t, "trial", number(sub.MonthlyEstimate(day(today))), int64(100000))
	check(t, "status", sub.Status(day(today)), StatusTrial)
	check(t, "its end is announced", sub.Upcoming(day(today), 30)[0].Kind, UpcomingTrialEnd)
	endOf(t, sub, today, "2027-01-11")
	check(t, "trial canceled", number(sub.MonthlyEstimate(day(today))), int64(0))
	check(t, "ended", sub.Ended(day("2027-01-11")), true)

	resume(t, sub, "2027-01-02", same)
	check(t, "a canceled trial is resumed", number(sub.MonthlyEstimate(day(today))), int64(100000))
	check(t, time.January.String(), inMonth(sub, "2027-01", "2027-01-20"), int64(100000))
	record(sub, receipt("2027-01-11", 2000))
	check(t, "and charged", state(sub), "2027-01-11 100000 regular / ")

	for _, days := range []int{7, 30, 90} {
		first := "2027-03-13"
		start := day(first).Add(-days).String()

		sub = trialPlan(start, first)
		record(sub, receipt("2027-03-12", 2000))
		check(t, fmt.Sprintf("first payment a day before a %d-day trial ends", days),
			inMonth(sub, "2027-03", "2027-04-01"), int64(100000))

		sub = trialPlan(start, first)
		check(t, "canceled on its first day", endOf(t, sub, start), first)
		check(t, "and charged anyway", record(sub, receipt(first, 2000)), waits)
	}

	for amount, want := range map[int64]string{2000: waits, 0: counted} {
		sub = trialPlan(today, "2027-01-11")
		check(t, fmt.Sprintf("%d charged at the start of a trial", amount),
			record(sub, receipt("2027-01-02", amount)), want)
		check(t, time.January.String(), inMonth(sub, "2027-01", "2027-01-31"), int64(100000))
	}
}

func TestChangingTheNextScheduledPrice(t *testing.T) {
	t.Parallel()

	sub := withPrices(monthly("2026-11-20", 1000, "TRY"), monthly(jan, 1000, "TRY"))
	accept(t, "change", change(sub, "2027-01-01", false, amountOf(1200)))
	check(t, "only the new billing day", upcomingDates(sub, today, 30), []string{jan})
	check(t, "one January charge", inMonth(sub, "2027-01", "2027-02-01"), int64(1200))

	sub = trialPlan("2026-12-15", "2027-02-28")
	sub.Prices[1].Day = 31
	accept(t, "change during a trial", change(sub, "2027-01-01", false, amountOf(1200)))
	check(t, "the paid price keeps its billing day", upcomingDates(sub, today, 100),
		[]string{"2027-02-28", "2027-03-31"})

	sub = withPrices(monthly("2026-11-20", 1000, "TRY"), monthly(jan, 1000, "USD"))
	accept(t, "change only the amount", change(sub, "2027-01-01", false, amountOf(1200)))
	check(t, "the planned currency stays", inMonth(sub, "2027-01", "2027-02-01"), int64(60000))
}

func TestPriceChanges(t *testing.T) {
	t.Parallel()

	sub := withPrices(monthly("2026-01-14", 10000, "TRY"))
	sub.EndDates = []date.Date{day("2026-04-10")}
	check(t, "a change that would start after the end",
		errors.Is(change(sub, "2026-04-01", false, amountOf(15000)), ErrResumeInstead), true)
	check(t, "changes nothing", len(sub.Prices), 1)

	sub = gap()
	check(t, "a restart moved before the end",
		errors.Is(sub.MovePrice(sub.Prices[1], day("2027-03-05")), ErrAcrossEnd), true)
	check(t, "stays", paidMonths(sub), []int{1, 2, 3, 7, 8, 9, 10, 11, 12})

	sub = withPrices(monthly("2026-06-05", 10000, "TRY"))
	accept(t, "older", change(sub, "2026-02-01", false, amountOf(8000)))
	check(t, "an older price is added", sub.Ordered()[0].First.String(), "2026-02-05")
	check(t, "its months", months(sub, today, "2026-02", "2026-06"), []int64{8000, 10000})

	for first, seen := range map[string]string{
		"2026-01-20": "2026-01-20", // 5 January failed and was taken on the 20th.
		"2026-02-01": "2026-01-05",
	} {
		sub = withPrices(monthly("2025-06-05", 9990, "TRY"))
		record(sub, receiptIn(seen, 9990, "TRY"))
		accept(t, "move", change(sub, first, true, same))
		check(t, "the billing day moves to "+first,
			months(sub, "2026-02-28", "2026-01", "2026-02"), []int64{9990, 9990})
	}

	sub = withPrices(monthly("2025-06-05", 9990, "TRY"))
	accept(t, "move", change(sub, "2026-03-20", true, same))
	check(t, "nothing is due on the old day before a planned move",
		upcomingDates(sub, "2026-02-10", 60), []string{"2026-03-20"})

	sub = example()[netflix]
	accept(t, "change", change(sub, "2027-01-01", false, amountOf(30990)))
	check(t, "goes up in January", sub.Ordered()[2].First.String(), "2027-01-14")
	accept(t, "again", change(sub, "2027-01-01", false, amountOf(30990)))
	check(t, "said again", len(sub.Prices), 3)

	sub = withPrices(monthly("2026-06-05", 10000, "TRY"))
	accept(t, "the same price, earlier", change(sub, "2026-02-01", false, amountOf(10000)))
	check(t, "is added", inMonth(sub, "2026-03", today), int64(10000))

	sub = withPrices(monthly("2025-12-05", 10000, "TRY"),
		priced("2026-12-05", Fixed, 100000, "TRY", UnitYear, 1))
	sub.Notice = 7
	record(sub, receiptIn("2026-11-06", 10000, "TRY"))
	cancel, _ := sub.CancelBy(day("2026-11-20"))
	check(t, "monthly to yearly: a day late in November",
		inMonth(sub, "2026-11", "2026-11-20"), int64(10000))
	check(t, "cancel by", orNone(cancel), "2026-11-28")
	check(t, time.December.String(), inMonth(sub, "2026-12", "2026-12-20"), int64(100000))

	sub = gap()
	accept(t, "change", change(sub, "2027-03-05", false, amountOf(120)))
	sub.Ordered()[1].First = day("2027-05-05")
	sub.Touch()
	check(t, "a price moved into the pause", paidMonths(sub), []int{1, 2, 3, 7, 8, 9, 10, 11, 12})

	sub = withPrices(monthly("2026-09-03", 10000, "TRY"))
	record(sub, receiptIn("2026-11-26", 10000, "TRY", billed("2026-11-03")))
	check(t, "paid for 3 November", inMonth(sub, "2026-11", today), int64(10000))
	accept(t, "the billing day is corrected", sub.MovePrice(sub.Prices[0], day("2026-09-05")))
	check(t, "and it is still paid", inMonth(sub, "2026-11", today), int64(10000))
}

func TestToCheck(t *testing.T) {
	t.Parallel()

	sub := example()[spotify]
	record(sub, receiptIn("2026-12-05", 11990, "TRY"))
	check(t, "differs", toCheck(sub, today), "differs 2026-12-05")
	last(sub).KeepPrice = true
	check(t, "price kept", toCheck(sub, today), "")
	last(sub).KeepPrice = false
	accept(t, "change", change(sub, "2026-12-05", false, amountOf(11990)))
	check(t, "price changed", toCheck(sub, today), "")

	sub = example()[domain]
	record(sub, line("2026-12-11", 54200))
	check(t, "card rate is not a difference", toCheck(sub, today), "")

	sub = example()[aws]
	sub.Charges = sub.Charges[:2]
	check(t, "missing after 10 days", toCheck(sub, "2026-12-12"), "")
	check(t, "missing after 10 days", toCheck(sub, "2026-12-13"), "missing ['2026-12-03']")

	sub = withPrices(priced("2025-12-10", Fixed, 1000, "USD", UnitYear, 1))
	accept(t, "change", change(sub, "2026-12-10", false, amountOf(1200)))
	record(sub, receipt("2026-11-25", 1200))
	check(t, "the new price is paid early", toCheck(sub, "2026-11-28"), "")

	january, err := date.ParseMonth("2027-01")
	accept(t, "month", err)
	check(t, "card 60 days before", CardExpires(january, day("2026-12-02")), true)
	check(t, "card 61 days before", CardExpires(january, day("2026-12-01")), false)
}

func TestDates(t *testing.T) {
	t.Parallel()

	leap := priced("2028-02-29", Fixed, 1, "TRY", UnitYear, 1)
	late := monthly("2027-02-28", 1, "TRY")
	late.Day = 31

	for index, want := range []string{
		"2028-02-29", "2029-02-28", "2030-02-28", "2031-02-28", "2032-02-29",
	} {
		check(t, "29 February", leap.At(index).String(), want)
	}

	for index, want := range []string{"2027-02-28", "2027-03-31", "2027-04-30"} {
		check(t, "31st added in February", late.At(index).String(), want)
	}

	sub := withPrices(monthly("2026-06-05", 9990, "TRY"))
	for _, on := range []string{"2026-10-01", "2026-11-01", "2026-12-01"} {
		record(sub, receiptIn(on, 9990, "TRY"))
	}

	check(t, "entered as the 5th, billed on the 1st",
		months(sub, today, "2026-10", "2026-11", "2026-12"), []int64{9990, 9990, 9990})

	quarterly := withPrices(priced("2026-12-01", Fixed, 1000, "USD", UnitMonth, 3))
	check(t, "quarterly is listed", upcomingDates(quarterly, today, 30), []string{"2027-03-01"})
}

func TestEarlyAndLateCharges(t *testing.T) {
	t.Parallel()

	yearly := func() *Subscription {
		return withPrices(priced("2025-12-10", Fixed, 1000, "USD", UnitYear, 1))
	}

	sub := yearly()
	record(sub, receipt("2026-11-25", 1000))
	check(t, "yearly taken early", months(sub, today, "2026-11", "2026-12"), []int64{50000, 0})

	sub = yearly()
	record(sub, receipt("2026-07-01", 500))
	check(t, "a charge in July on a plan that bills in December waits",
		months(sub, today, "2026-07", "2026-12"), []int64{0, 50000})
	check(t, "and why", sub.Waiting()[0].Reason, NoBillingDate)
	accept(t, "add", sub.Add(last(sub)))
	check(t, "and counts once the owner adds it",
		months(sub, today, "2026-07", "2026-12"), []int64{25000, 50000})

	sub = example()[vpn]
	record(sub, receipt("2027-01-11", 9600))
	check(t, "two-yearly plan renewed 40 days early",
		months(sub, "2027-03-01", "2027-01", "2027-02"), []int64{480000, 0})
	check(t, "and next in two years", upcomingDates(sub, "2027-01-12", 30), []string{"2029-02-20"})

	sub = withPrices(priced("2026-09-01", Fixed, 30000, "TRY", UnitMonth, 3))
	record(sub, receiptIn("2026-11-19", 30000, "TRY"))
	check(
		t,
		"quarterly, 12 days early",
		months(sub, today, "2026-11", "2026-12"),
		[]int64{30000, 0},
	)

	sub = yearly()
	record(sub, receipt("2027-01-20", 1000))
	check(t, "yearly paid 41 days late",
		months(sub, "2027-02-01", "2026-12", "2027-01"), []int64{0, 50000})

	sub = withPrices(monthly("2026-11-05", 9990, "TRY"))
	record(sub, receiptIn("2026-12-05", 0, "TRY"))
	check(t, "free month", inMonth(sub, "2026-12", today), int64(0))

	sub = withPrices(priced("2020-01-10", Fixed, 1000, "TRY", UnitYear, 10))
	record(sub, receiptIn("2028-02-10", 1000, "TRY"))
	check(t, "a ten-year plan renewed 700 days early",
		orNone(sub.BillingDate(sub.Counted()[0])), "2030-01-10")
}

func TestUnknownRates(t *testing.T) {
	t.Parallel()

	sub := variable("2026-12-03", "USD")
	sub.Rates = fixedRates{}
	record(sub, line("2026-12-04", 24238))
	check(t, "a receipt near a line waits until the rate is known",
		record(sub, receipt("2026-12-03", 470)), waits)
	check(t, "and why", sub.Waiting()[0].Reason, RateUnknown)
	check(t, "no estimate", sub.MonthlyEstimate(day(today)) == nil, true)
	sub.Rates = usualRates()
	sub.Touch()
	check(t, "then they are one charge", state(sub), "2026-12-04 24238 regular / ")

	sub = withPrices(monthly("2026-12-03", 1000, "USD"))
	sub.Rates = fixedRates{}
	rows, _ := sub.Timeline(day(today))
	check(t, "an assumed charge without a rate", len(rows) == 1 && rows[0].Cost == nil, true)
	record(sub, receiptIn("2026-12-03", 1000, "EUR"))
	check(t, "can't be compared", sub.Differs(day(today)) == nil, true)
	check(t, "has no cost", sub.Cost(sub.Counted()[0]) == nil, true)
}

func TestZeroNeedsNoRate(t *testing.T) {
	t.Parallel()

	sub := withPrices(monthly("2026-12-20", 0, "GBP"), monthly("2027-01-20", 1000, "GBP"))
	check(t, "a trial without a rate", sub.MonthlyEstimate(day(today)) == nil, true)
	endOf(t, sub, today)
	check(t, "costs nothing once it is canceled", *sub.MonthlyEstimate(day(today)), int64(0))
	check(t, "nor does a 0", *sub.AtLatestRate(0, "GBP"), int64(0))
	record(sub, receiptIn("2026-12-20", 0, "GBP"))
	check(t, "or a receipt over 0", *sub.Cost(sub.Counted()[0]), int64(0))
}

func TestZeroOnADateThatMoved(t *testing.T) {
	t.Parallel()

	sub := variable("2026-10-20", "TRY")
	record(sub, receiptIn("2026-11-20", 10000, "TRY"))
	record(sub, receiptIn("2026-12-20", 0, "TRY"))
	accept(t, "move", change(sub, "2027-01-03", true, same))
	check(t, "it is no bill", *sub.MonthlyEstimate(day(today)), int64(10000))
}

func TestNewPriceBeforeTheEnd(t *testing.T) {
	t.Parallel()

	sub := withPrices(monthly("2025-06-05", 9990, "TRY"))
	endOf(t, sub, today, "2027-03-05")
	accept(t, "increase", change(sub, "2027-01-05", false, amountOf(11990)))
	check(t, "it is ending", sub.Status(day(today)), StatusEnding)
	check(t, "on that day", orNone(sub.EndDate(day(today))), "2027-03-05")
	resume(t, sub, "2027-05-05", same)
	check(t, "with a planned restart it isn't", sub.Status(day(today)), StatusActive)
}
