package tracker

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/money"
	"github.com/zekihan/subscription-tracker/internal/rules"
	"github.com/zekihan/subscription-tracker/internal/store"
)

var monthNames = [...]string{
	time.January.String(),
	time.February.String(),
	time.March.String(),
	time.April.String(),
	time.May.String(),
	time.June.String(),
	time.July.String(),
	time.August.String(),
	time.September.String(),
	time.October.String(),
	time.November.String(),
	time.December.String(),
}

// dayText writes "14 December", with the year when it isn't this one.
func (current *state) dayText(on date.Date) string {
	year, month, day := on.Civil()
	text := strconv.Itoa(day) + " " + monthNames[month-1]

	if thisYear, _, _ := current.today.Civil(); year != thisYear {
		text += " " + strconv.Itoa(year)
	}

	return text
}

func short(minor int64, currency string) string {
	return money.Amount{Minor: minor, Currency: currency}.Short()
}

// priceText writes "₺99,90 a month" or "varies, every 2 years".
func priceText(price *rules.Price) string {
	return amountText(price) + ", " + every(price)
}

func amountText(price *rules.Price) string {
	switch {
	case price.Kind == rules.Fixed:
		return short(*price.Amount, price.Currency)
	case price.Amount != nil:
		return "about " + short(*price.Amount, price.Currency)
	default:
		return "varies in " + price.Currency
	}
}

// every writes "monthly" or "every 2 years".
func every(price *rules.Price) string {
	if price.Count == 1 {
		return map[string]string{
			rules.UnitDay: "daily", rules.UnitWeek: "weekly",
			rules.UnitMonth: "monthly", rules.UnitYear: "yearly",
		}[price.Unit]
	}

	return fmt.Sprintf("every %d %ss", price.Count, price.Unit)
}

func recordText(record *rules.Record) string {
	text := short(record.Amount, record.Currency)
	if record.Kind == rules.Refund {
		return "refund of " + text
	}

	if record.Kind == rules.Extra {
		return "extra " + text
	}

	return text
}

func (current *state) recordOnText(record *rules.Record) string {
	return recordText(record) + " on " + current.dayText(record.On)
}

func (current *state) chargeText(charge *rules.Charge) string {
	texts := make([]string, 0, len(charge.Records()))
	for _, record := range charge.Records() {
		texts = append(texts, current.recordOnText(record))
	}

	return strings.Join(texts, " and ")
}

func methodLabel(method *store.PaymentMethod) string {
	if method.LastDigits == nil {
		return method.Name
	}

	return method.Name + " " + *method.LastDigits
}

func joined(names []string) string {
	switch len(names) {
	case 0:
		return "none"
	case 1:
		return names[0]
	default:
		return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	}
}

func counted(count int, one, many string) string {
	if count == 1 {
		return "1 " + one
	}

	return strconv.Itoa(count) + " " + many
}
