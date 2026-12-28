//nolint:exhaustruct_v5,tagliatelle,musttag // The fields follow docs/rules/compare.py.
package rules

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/money"
)

type tracePrice struct {
	Amount   *int64    `json:"amount"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	Currency string    `json:"currency"`
	Unit     string    `json:"unit"`
	Count    int       `json:"count"`
	Day      int       `json:"day"`
	First    date.Date `json:"first"`
	Resumes  bool      `json:"resumes"`
}

type traceEntry struct {
	Original    *money.Amount `json:"original"`
	BillingDate *date.Date    `json:"billing_date"`
	Source      string        `json:"source"`
	Currency    string        `json:"currency"`
	Kind        string        `json:"kind"`
	Amount      int64         `json:"amount"`
	On          date.Date     `json:"on"`
}

type traceSeen struct {
	End      *string      `json:"end"`
	Expected *int64       `json:"expected"`
	Estimate *int64       `json:"estimate"`
	CancelBy *string      `json:"cancel_by"`
	Status   string       `json:"status"`
	Current  string       `json:"current"`
	Prices   []tracePrice `json:"prices"`
	Ends     []string     `json:"ends"`
	Counted  []string     `json:"counted"`
	Waiting  []string     `json:"waiting"`
	Repeats  []string     `json:"repeats"`
	Rows     []string     `json:"rows"`
	Missing  []string     `json:"missing"`
	Upcoming []string     `json:"upcoming"`
	Check    []string     `json:"check"`
}

type traceStep struct {
	Result *string    `json:"result"`
	Start  *date.Date `json:"start"`
	Do     string     `json:"do"`
	Name   string     `json:"name"`
	Other  string     `json:"other"`
	Answer string     `json:"answer"`
	Source string     `json:"source"`
	Kind   string     `json:"kind"`
	Seen   traceSeen  `json:"seen"`
	New    struct {
		Amount *int64 `json:"amount"`
		Unit   string `json:"unit"`
		Count  int    `json:"count"`
	} `json:"new"`
	Names  []string   `json:"names"`
	Entry  traceEntry `json:"entry"`
	Amount int64      `json:"amount"`
	At     int64      `json:"at"`
	Copies int        `json:"copies"`
	Today  date.Date  `json:"today"`
	On     date.Date  `json:"on"`
	Move   bool       `json:"move"`
}

type trace struct {
	Prices []tracePrice `json:"prices"`
	Steps  []traceStep  `json:"steps"`
	ID     int          `json:"id"`
	Notice int          `json:"notice"`
}

// traceRates are those of compare.py.
type traceRates struct{}

func (traceRates) Latest(currency string) *big.Rat {
	switch currency {
	case "USD":
		return big.NewRat(50, 1)
	case "EUR":
		return big.NewRat(58, 1)
	case "JPY":
		return big.NewRat(1, 4)
	default:
		return nil
	}
}

func (rates traceRates) On(currency string, on date.Date) *big.Rat {
	const ordinalOfEpoch = 719163

	rate := rates.Latest(currency)

	return rate.Mul(rate, big.NewRat(int64(100+(int(on)+ordinalOfEpoch)*7%13), 100))
}

// TestAgreesWithPython replays random histories from docs/rules/compare.py.
// COMPARE_SEED and COMPARE_RUNS choose others than the usual ones.
func TestAgreesWithPython(t *testing.T) {
	t.Parallel()

	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed")
	}

	const parts = 10

	seed, runs := setting("COMPARE_SEED", 11), setting("COMPARE_RUNS", 200)

	for part := range parts {
		t.Run(strconv.Itoa(part), func(t *testing.T) {
			t.Parallel()

			//nolint:gosec // The arguments are numbers.
			output, runErr := exec.CommandContext(
				t.Context(),
				python,
				"../../docs/rules/compare.py",
				strconv.Itoa(seed+part),
				strconv.Itoa(runs/parts),
			).Output()
			if runErr != nil {
				t.Fatal(runErr)
			}

			scanner := bufio.NewScanner(bytes.NewReader(output))
			scanner.Buffer(nil, len(output)+1)

			steps := 0

			for scanner.Scan() {
				var history trace

				decodeErr := json.Unmarshal(scanner.Bytes(), &history)
				if decodeErr != nil {
					t.Fatal(decodeErr)
				}

				replay(t, &history)

				steps += len(history.Steps)
			}

			if steps < runs/parts {
				t.Fatalf("only %d steps were compared", steps)
			}
		})
	}
}

func setting(name string, usual int) int {
	value, err := strconv.Atoi(os.Getenv(name))
	if err != nil {
		return usual
	}

	return value
}

func replay(t *testing.T, history *trace) {
	t.Helper()

	sub := &Subscription{Rates: traceRates{}, Notice: history.Notice}
	for _, price := range history.Prices {
		sub.Prices = append(sub.Prices, &Price{
			ID: price.Name, First: price.First, Kind: price.Kind, Amount: price.Amount,
			Currency: price.Currency, Unit: price.Unit, Count: price.Count, Day: price.Day,
		})
	}

	for index := range history.Steps {
		step := &history.Steps[index]

		apply(t, sub, step)

		got, want := look(sub, step.Today), step.Seen
		for _, pair := range [][2]any{
			{got.Prices, want.Prices},
			{got.Ends, want.Ends},
			{got.Counted, want.Counted},
			{got.Waiting, want.Waiting},
			{got.Repeats, want.Repeats},
			{got.Rows, want.Rows},
			{got.Missing, want.Missing},
			{got, want},
		} {
			left, right := encode(t, pair[0]), encode(t, pair[1])
			if left != right {
				t.Fatalf("history %d, step %d, %s on %s:\n got %s\nwant %s\nstep %s",
					history.ID, index, step.Do, step.Today, left, right, encode(t, step))
			}
		}
	}
}

func encode(t *testing.T, value any) string {
	t.Helper()

	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}

	return string(encoded)
}

func apply(t *testing.T, sub *Subscription, step *traceStep) {
	t.Helper()

	names := func() string {
		name := step.Names[0]
		step.Names = step.Names[1:]

		return name
	}

	switch step.Do {
	case "record":
		entry := step.Entry
		sub.Record(&Record{
			Source: entry.Source, On: entry.On, Amount: entry.Amount, Currency: entry.Currency,
			Original: entry.Original, Kind: entry.Kind, BillingDate: entry.BillingDate,
			RecordedAt: step.At,
		}, step.Copies, names)
	case "decide":
		applyAnswer(t, sub, step)
	case "correct":
		sub.Correct(sub.Find(step.Name), step.At, names, func(record *Record) {
			record.On, record.Amount, record.Kind = step.On, step.Amount, step.Kind
			if step.Source != record.Source {
				record.Source, record.Currency, record.Original = step.Source, money.Home, nil
			}
		})
	case "remove":
		sub.RemoveCharges(step.At, sub.Find(step.Name))
	case "wait":
	default:
		applyPrice(t, sub, step)
	}
}

func applyAnswer(t *testing.T, sub *Subscription, step *traceStep) {
	t.Helper()

	record, other := sub.Find(step.Name), sub.Find(step.Other)

	var err error

	switch step.Answer {
	case AnswerAdd:
		err = sub.Add(record)
	case AnswerPair:
		err = sub.Pair(record, other)
	case AnswerReplace:
		err = sub.Replace(record, other, step.At)
	case AnswerDismiss:
		err = sub.Dismiss(record, step.At)
	}

	if (err != nil) != (*step.Result == "refused") {
		t.Fatalf("%s: %v, want %s", step.Answer, err, *step.Result)
	}
}

//nolint:gocyclo // One case for each step.
func applyPrice(t *testing.T, sub *Subscription, step *traceStep) {
	t.Helper()

	var (
		err   error
		ended date.Date
	)

	name := func() string { return "p?" }

	switch step.Do {
	case "change_price":
		_, _, err = sub.ChangePrice(*step.Start, step.Move, name, func(price *Price) {
			if step.New.Amount != nil {
				price.Amount = step.New.Amount
			}

			if step.New.Unit != "" {
				price.Unit, price.Count = step.New.Unit, step.New.Count
			}
		})
	case "move_price":
		price := priceNamed(sub, step.Name)

		err = sub.MovePrice(price, *step.Start)
		if err == nil && price.Day > 0 {
			price.Day = price.First.Day()

			sub.Touch()
		} else if price.Day > 0 {
			price.Day = price.First.Day() // compare.py resets it either way.

			sub.Touch()
		}
	case "end":
		ended, err = sub.End(step.Today, step.Start)
		if err == nil && ended.String() != *step.Result {
			t.Fatalf("ended on %s, want %s", ended, *step.Result)
		}
	case "resume":
		if !sub.ResumesOn(*step.Start) {
			_, err = sub.Resume(*step.Start, step.Today, name, func(*Price) {})
		}
	case "remove_price":
		err = sub.RemovePrice(priceNamed(sub, step.Name))
		if (err != nil) != (*step.Result == "refused") {
			t.Fatalf("remove_price: %v, want %s", err, *step.Result)
		}

		err = nil
	default:
		t.Fatalf("unknown step %s", step.Do)
	}

	refused := step.Result != nil && *step.Result == "resume instead"
	if refused != (errors.Is(err, ErrResumeInstead) || errors.Is(err, ErrAcrossEnd)) ||
		!refused && err != nil {
		t.Fatalf("%s: %v", step.Do, err)
	}

	// Prices keep the names that compare.py gave them.
	for index, price := range sub.Ordered() {
		if index < len(step.Seen.Prices) {
			price.ID = step.Seen.Prices[index].Name
		}
	}
}

func priceNamed(sub *Subscription, name string) *Price {
	return sub.Prices[slices.IndexFunc(sub.Prices, func(p *Price) bool { return p.ID == name })]
}

func look(sub *Subscription, today date.Date) traceSeen {
	seen := traceSeen{
		End: textOf(sub.EndDate(today)), Status: sub.Status(today),
		Current:  sub.CurrentPrice(today).ID,
		Expected: sub.Expected(sub.CurrentPrice(today)), Estimate: sub.MonthlyEstimate(today),
		Prices: []tracePrice{}, Ends: []string{}, Counted: []string{}, Waiting: []string{},
		Repeats: []string{}, Rows: []string{}, Missing: []string{}, Upcoming: []string{},
		Check: []string{},
	}
	last, _ := sub.CancelBy(today)
	seen.CancelBy = textOf(last)

	for _, price := range sub.Ordered() {
		seen.Prices = append(seen.Prices, tracePrice{
			Name: price.ID, First: price.First, Kind: price.Kind, Amount: price.Amount,
			Currency: price.Currency, Unit: price.Unit, Count: price.Count, Day: price.Day,
			Resumes: price.Resumes,
		})
	}

	for _, end := range sub.EndDates {
		seen.Ends = append(seen.Ends, end.String())
	}

	for _, charge := range sub.Counted() {
		on := "None"
		if billing := sub.BillingDate(charge); billing != nil {
			on = billing.String()
		}

		seen.Counted = append(seen.Counted,
			fmt.Sprintf("%s %s %d %s", namesOf(charge), on, *sub.Cost(charge), charge.Kind()))
	}

	for _, waiting := range sub.Waiting() {
		hits := make([]string, 0, len(waiting.Hits))
		for _, hit := range waiting.Hits {
			hits = append(hits, namesOf(hit))
		}

		slices.Sort(hits)
		seen.Waiting = append(seen.Waiting, namesOf(waiting.Charge)+" < "+strings.Join(hits, " "))
	}

	for _, record := range sub.Charges {
		if sub.RepeatOf(record) != nil {
			seen.Repeats = append(seen.Repeats, record.ID)
		}
	}

	rows, missing := sub.Timeline(today)
	for _, row := range rows {
		seen.Rows = append(seen.Rows, fmt.Sprintf("%s %d %s", row.On, *row.Cost, row.Kind))
	}

	for _, billing := range missing {
		seen.Missing = append(seen.Missing, billing.On.String())
	}

	for _, line := range sub.Upcoming(today, UpcomingDays) {
		seen.Upcoming = append(seen.Upcoming, upcomingText(line))
	}

	seen.Check = checks(sub, today)

	for _, list := range [][]string{
		seen.Counted, seen.Waiting, seen.Repeats, seen.Rows, seen.Upcoming, seen.Check,
	} {
		slices.Sort(list)
	}

	return seen
}

// upcomingText writes a line as compare.py does, which knows one kind of new
// price.
func upcomingText(line Upcoming) string {
	kind, amount := line.Kind, "None"
	if kind != UpcomingCharge && kind != UpcomingEnd {
		kind = "new"
	}

	if line.Amount != nil {
		amount = strconv.FormatInt(*line.Amount, 10)
	}

	return fmt.Sprintf("%s %s %s", line.On, kind, amount)
}

func checks(sub *Subscription, today date.Date) []string {
	lines := []string{}

	if missing := sub.MissingBills(today); len(missing) > 0 {
		dates := make([]string, 0, len(missing))
		for _, billing := range missing {
			dates = append(dates, "'"+billing.On.String()+"'")
		}

		lines = append(lines, "missing ["+strings.Join(dates, ", ")+"]")
	}

	if count := len(sub.Waiting()); count > 0 {
		lines = append(lines, fmt.Sprintf("waits %d", count))
	}

	if differs := sub.Differs(today); differs != nil {
		lines = append(lines, "differs "+differs.For.String())
	}

	return lines
}

func namesOf(charge *Charge) string {
	names := make([]string, 0, 2)
	for _, record := range charge.Records() {
		names = append(names, record.ID)
	}

	return strings.Join(names, "+")
}

func textOf(on *date.Date) *string {
	if on == nil {
		return nil
	}

	text := on.String()

	return &text
}
