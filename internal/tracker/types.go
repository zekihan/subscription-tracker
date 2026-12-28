//nolint:tagliatelle,govet // Wire names are snake_case and fields stay in the order of docs/API.md.
package tracker

import (
	"github.com/zekihan/subscription-tracker/internal/date"
	"github.com/zekihan/subscription-tracker/internal/money"
)

// Money is an amount as text and in the smallest unit of its currency.
type Money struct {
	Text     string `json:"text"`
	Minor    int64  `json:"minor"`
	Currency string `json:"currency"`
}

func moneyOf(minor int64, currency string) Money {
	return Money{
		Text: money.Amount{
			Minor:    minor,
			Currency: currency,
		}.Text(),
		Minor:    minor,
		Currency: currency,
	}
}

func optionalMoney(minor *int64, currency string) *Money {
	if minor == nil {
		return nil
	}

	amount := moneyOf(*minor, currency)

	return &amount
}

// PaymentMethod is a card, or another way to pay.
type PaymentMethod struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	LastDigits *string     `json:"last_digits"`
	Expires    *date.Month `json:"expires"`
	Label      string      `json:"label"`
}

// PaymentMethodUse is a payment method with what it pays for.
type PaymentMethodUse struct {
	PaymentMethod

	Subscriptions []Named `json:"subscriptions"`
}

// Named is a subscription's ID and name.
type Named struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Price is what is charged and how often, from a first charge date on.
type Price struct {
	ID            string     `json:"id"`
	FirstChargeOn date.Date  `json:"first_charge_on"`
	Until         *date.Date `json:"until"`
	Kind          string     `json:"kind"`
	Amount        *Money     `json:"amount"`
	Currency      string     `json:"currency"`
	IntervalUnit  string     `json:"interval_unit"`
	IntervalCount int        `json:"interval_count"`
	Every         string     `json:"every"`
	BillingDay    *int       `json:"billing_day"`
	StartsPeriod  bool       `json:"starts_period"`
	Applies       bool       `json:"applies"`
}

// Subscription is a subscription as lists show it.
type Subscription struct {
	ID               string         `json:"id"`
	Name             string         `json:"name"`
	Status           string         `json:"status"`
	Price            Price          `json:"price"`
	Expected         *Money         `json:"expected"`
	EstimatedMonthly *Money         `json:"estimated_monthly"`
	Unknown          *string        `json:"unknown"`
	NextCharge       *Coming        `json:"next_charge"`
	EndsOn           *date.Date     `json:"ends_on"`
	CancelBy         *date.Date     `json:"cancel_by"`
	CancelAvoids     *date.Date     `json:"cancel_avoids"`
	StatementNames   []string       `json:"statement_names"`
	Tags             []string       `json:"tags"`
	Members          []string       `json:"members"`
	Seats            *int           `json:"seats"`
	PaidWith         *PaymentMethod `json:"paid_with"`
	Account          string         `json:"account"`
	NoticeDays       *int           `json:"notice_days"`
}

// SubscriptionDetail adds everything else about a subscription.
type SubscriptionDetail struct {
	Subscription

	Notes    string      `json:"notes"`
	EndDates []date.Date `json:"end_dates"`
	Prices   []Price     `json:"prices"`
	Charges  []Charge    `json:"charges"`
	Missing  []Missing   `json:"missing"`
	Removed  []Record    `json:"removed"`
}

// Record is one receipt or statement line.
type Record struct {
	ID          string     `json:"id"`
	Source      string     `json:"source"`
	Kind        string     `json:"kind"`
	Date        date.Date  `json:"date"`
	Amount      Money      `json:"amount"`
	Original    *Money     `json:"original"`
	BillingDate *date.Date `json:"billing_date"`
	Decision    *string    `json:"decision"`
	KeepPrice   bool       `json:"keep_price"`
	RecordedAt  string     `json:"recorded_at"`
	RemovedAt   *string    `json:"removed_at"`
	Note        string     `json:"note"`
}

// Charge is what records come to: a receipt, a statement line, a pair of them,
// or a fixed price that is assumed to have been paid.
type Charge struct {
	State       string     `json:"state"`
	Kind        string     `json:"kind"`
	Date        date.Date  `json:"date"`
	BillingDate *date.Date `json:"billing_date"`
	Amount      Money      `json:"amount"`
	Cost        *Money     `json:"cost"`
	Receipt     *Record    `json:"receipt"`
	Statement   *Record    `json:"statement"`
	Repeats     []Record   `json:"repeats"`
	Waiting     *Waiting   `json:"waiting"`
}

// Waiting says why a charge waits and how the owner can answer.
type Waiting struct {
	// ChargeID is the one to give to decide_charge.
	ChargeID string   `json:"charge_id"`
	Reason   string   `json:"reason"`
	Text     string   `json:"text"`
	Others   []Other  `json:"others"`
	Answers  []string `json:"answers"`
}

// Other is a charge that stands in the way of a waiting one.
type Other struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	CanPair bool   `json:"can_pair"`
}

// Missing is a billing date of a variable price without an amount.
type Missing struct {
	SubscriptionID string    `json:"subscription_id"`
	Name           string    `json:"name"`
	BillingDate    date.Date `json:"billing_date"`
	About          *Money    `json:"about"`
}

// Coming is a charge that is still to come.
type Coming struct {
	Date      date.Date `json:"date"`
	Amount    *Money    `json:"amount"`
	Cost      *Money    `json:"cost"`
	Estimated bool      `json:"estimated"`
}

// Upcoming is a line of the upcoming charges.
type Upcoming struct {
	Coming

	SubscriptionID string     `json:"subscription_id"`
	Name           string     `json:"name"`
	Kind           string     `json:"kind"`
	Every          string     `json:"every"`
	LessOften      bool       `json:"less_often_than_monthly"`
	CancelBy       *date.Date `json:"cancel_by"`
	CancelAvoids   *date.Date `json:"cancel_avoids"`
}

// ToCheck is something that needs the owner.
type ToCheck struct {
	Type           string         `json:"type"`
	Text           string         `json:"text"`
	SubscriptionID *string        `json:"subscription_id"`
	Name           string         `json:"name"`
	Charge         *Charge        `json:"charge"`
	Missing        []Missing      `json:"missing"`
	Price          *Price         `json:"price"`
	PaymentMethod  *PaymentMethod `json:"payment_method"`
	Subscriptions  []Named        `json:"subscriptions"`
}

// Kinds of lines on the To check list.
const (
	CheckWaiting = "waiting"
	CheckMissing = "missing"
	CheckDiffers = "differs"
	CheckExpires = "card_expires"
)

// States of a charge.
const (
	StateCounted = "counted"
	StateWaiting = "waiting"
	StateAssumed = "assumed"
)

// Unknown reasons.
const (
	UnknownAmount = "no_amount"
	UnknownRate   = "no_rate"
)

// Unconverted is a total in a currency whose rate isn't known yet.
type Unconverted struct {
	Money

	Names []string `json:"names"`
}

// Overview is what Home shows.
type Overview struct {
	Today  date.Date  `json:"today"`
	Month  date.Month `json:"month"`
	SoFar  Money      `json:"so_far"`
	ToCome Money      `json:"to_come"`
	// ToComeUnknown names what is still due this month without a known amount.
	ToComeUnknown    []Named       `json:"to_come_unknown"`
	EstimatedMonthly Money         `json:"estimated_monthly"`
	EstimatedYearly  Money         `json:"estimated_yearly"`
	Unknown          []UnknownCost `json:"unknown"`
	Missing          []Missing     `json:"missing"`
	NotConverted     []Unconverted `json:"not_converted"`
	RatesFrom        *date.Date    `json:"rates_from"`
	ToCheck          []ToCheck     `json:"to_check"`
	// ToCheckMore says how many lines are left out.
	ToCheckMore []MoreToCheck `json:"to_check_more"`
	Upcoming    []Upcoming    `json:"upcoming"`
}

// UnknownCost names a subscription that is left out of the estimate.
type UnknownCost struct {
	Named

	Reason string `json:"reason"`
}

// Month is what a month cost or will cost.
type Month struct {
	Month        date.Month    `json:"month"`
	Actual       *Money        `json:"actual"`
	Scheduled    *Money        `json:"scheduled"`
	Missing      []Missing     `json:"missing"`
	NotConverted []Unconverted `json:"not_converted"`
	Unknown      []Named       `json:"unknown"`
	Charges      []MonthCharge `json:"charges,omitempty"`
}

// MonthCharge is a charge in a month.
type MonthCharge struct {
	SubscriptionID string    `json:"subscription_id"`
	Name           string    `json:"name"`
	Date           date.Date `json:"date"`
	Kind           string    `json:"kind"`
	Amount         *Money    `json:"amount"`
	Cost           *Money    `json:"cost"`
	Estimated      bool      `json:"estimated"`
}
