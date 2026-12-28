package money

import (
	"math/big"
	"testing"
)

func TestParse(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		input, currency string
		want            int64
	}{
		{"99.90", "TRY", 9990},
		{"99.9", "TRY", 9990},
		{"1299.90", "TRY", 129990},
		{"0", "USD", 0},
		{"0.05", "USD", 5},
		{"1000", "JPY", 1000},
		{"1.299", "KWD", 1299},
		{"10000000000", "TRY", Max},
	} {
		got, err := Parse(test.input, test.currency)
		if err != nil || got != test.want {
			t.Errorf("Parse(%q, %s) = %d, %v", test.input, test.currency, got, err)
		}
	}

	for _, test := range [][2]string{
		{"1.299", "TRY"},
		{"1.299,90", "TRY"},
		{"99,90", "TRY"},
		{"1,299.90", "TRY"},
		{"", "TRY"},
		{".5", "TRY"},
		{"5.", "TRY"},
		{"-5", "TRY"},
		{"+5", "TRY"},
		{" 5", "TRY"},
		{"5 TRY", "TRY"},
		{"1e3", "TRY"},
		{"05", "TRY"},
		{"10.5", "JPY"},
		{"5", "XYZ"},
		{"10000000000.01", "TRY"},
		{"99999999999999999999", "TRY"},
		{"٣", "TRY"},
	} {
		got, err := Parse(test[0], test[1])
		if err == nil {
			t.Errorf("Parse(%q, %s) = %d", test[0], test[1], got)
		}
	}
}

func TestText(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		text   string
		short  string
		amount Amount
	}{
		{amount: Amount{Minor: 129990, Currency: "TRY"}, text: "1.299,90 TRY", short: "₺1.299,90"},
		{amount: Amount{Minor: -24238, Currency: "TRY"}, text: "-242,38 TRY", short: "-₺242,38"},
		{amount: Amount{Minor: 5, Currency: "USD"}, text: "0,05 USD", short: "$0,05"},
		{amount: Amount{Minor: 1000, Currency: "JPY"}, text: "1.000 JPY", short: "¥1.000"},
		{amount: Amount{Minor: 1234567, Currency: "KWD"}, text: "1.234,567 KWD", short: "1.234,567 KWD"},
		{amount: Amount{Minor: 100000000, Currency: "EUR"}, text: "1.000.000,00 EUR", short: "€1.000.000,00"},
	} {
		if test.amount.Text() != test.text || test.amount.Short() != test.short {
			t.Errorf("%+v = %q, %q", test.amount, test.amount.Text(), test.amount.Short())
		}
	}
}

func TestConvertAndRound(t *testing.T) {
	t.Parallel()

	one := big.NewRat(1, 1)
	// 1.000 JPY at 0,25 TRY is 250,00 TRY.
	if got := Round(
		Convert(big.NewRat(1000, 1), "JPY", "TRY", big.NewRat(1, 4), one),
	); got != 25000 {
		t.Errorf("yen = %d", got)
	}

	if got := Round(
		Convert(big.NewRat(25000, 1), "TRY", "JPY", one, big.NewRat(1, 4)),
	); got != 1000 {
		t.Errorf("lira = %d", got)
	}

	for value, want := range map[*big.Rat]int64{
		big.NewRat(5, 2): 3, big.NewRat(-5, 2): -2, big.NewRat(7, 3): 2, big.NewRat(8, 3): 3,
	} {
		if got := Round(value); got != want {
			t.Errorf("Round(%s) = %d, want %d", value, got, want)
		}
	}
}
