// Package money parses, writes and converts amounts, which are integers in the
// smallest unit of their currency.
package money

import (
	"errors"
	"fmt"
	"maps"
	"math/big"
	"strconv"
	"strings"
)

const (
	// Home is the currency of all totals.
	Home = "TRY"
	// Max bounds a single amount, in smallest units.
	Max = int64(1_000_000_000_000)

	usualDecimals = 2
	groupDigits   = 3
	decimalBase   = 10
)

var (
	ErrAmount = errors.New(
		`must be a plain number with a dot and no thousands separator, such as "1299.90"`,
	)
	ErrCurrency = errors.New("must be an ISO 4217 code, such as TRY or USD")
	ErrTooLarge = errors.New("is too large")
)

// Amount is a number of smallest units and their currency.
type Amount struct {
	Currency string
	Minor    int64
}

const codes = `AED AFN ALL AMD AOA ARS AUD AWG AZN BAM BBD BDT BHD BIF BMD BND BOB BRL BSD BTN BWP
BYN BZD CAD CDF CHF CLP CNY COP CRC CUP CVE CZK DJF DKK DOP DZD EGP ERN ETB EUR FJD FKP GBP GEL GHS
GIP GMD GNF GTQ GYD HKD HNL HTG HUF IDR ILS INR IQD IRR ISK JMD JOD JPY KES KGS KHR KMF KPW KRW KWD
KYD KZT LAK LBP LKR LRD LSL LYD MAD MDL MGA MKD MMK MNT MOP MRU MUR MVR MWK MXN MYR MZN NAD NGN NIO
NOK NPR NZD OMR PAB PEN PGK PHP PKR PLN PYG QAR RON RSD RUB RWF SAR SBD SCR SDG SEK SGD SHP SLE SOS
SRD SSP STN SVC SYP SZL THB TJS TMT TND TOP TRY TTD TWD TZS UAH UGX USD UYU UZS VES VND VUV WST XAF
XCD XCG XOF XPF YER ZAR ZMW ZWG`

var decimals = currencyDecimals()

var symbols = map[string]string{
	"TRY": "₺", "USD": "$", "EUR": "€", "GBP": "£", "JPY": "¥",
}

func currencyDecimals() map[string]int {
	table := make(map[string]int)
	for code := range strings.FieldsSeq(codes) {
		table[code] = usualDecimals
	}

	for code := range strings.FieldsSeq(
		"BIF CLP DJF GNF ISK JPY KMF KRW PYG RWF UGX VND VUV XAF XOF XPF",
	) {
		table[code] = 0
	}

	for code := range strings.FieldsSeq("BHD IQD JOD KWD LYD OMR TND") {
		table[code] = 3
	}

	return table
}

// Currencies returns every known code with its number of decimals.
func Currencies() map[string]int { return maps.Clone(decimals) }

// Decimals returns how many decimals a currency has.
func Decimals(currency string) (int, bool) {
	count, ok := decimals[currency]

	return count, ok
}

// Parse reads a plain number with a dot, such as "1299.90". Any other form is
// refused, because "1.299" could mean two things.
func Parse(input, currency string) (int64, error) {
	places, ok := Decimals(currency)
	if !ok {
		return 0, ErrCurrency
	}

	whole, fraction, hasDot := strings.Cut(input, ".")
	if whole == "" || hasDot && fraction == "" || !digits(whole) || !digits(fraction) ||
		len(whole) > 1 && whole[0] == '0' {
		return 0, ErrAmount
	}

	if len(fraction) > places {
		return 0, fmt.Errorf("%w; %s has %d decimals", ErrAmount, currency, places)
	}

	minor, err := strconv.ParseInt(
		whole+fraction+strings.Repeat("0", places-len(fraction)), decimalBase, 64,
	)
	if err != nil || minor > Max {
		return 0, ErrTooLarge
	}

	return minor, nil
}

func digits(text string) bool {
	return !strings.ContainsFunc(text, func(char rune) bool { return char < '0' || char > '9' })
}

// Text writes an amount as "1.299,90 TRY".
func (amount Amount) Text() string { return amount.number() + " " + amount.Currency }

// Short writes an amount with its symbol, as "₺1.299,90".
func (amount Amount) Short() string {
	symbol, ok := symbols[amount.Currency]
	if !ok {
		return amount.Text()
	}

	if amount.Minor < 0 {
		return "-" + symbol + Amount{Minor: -amount.Minor, Currency: amount.Currency}.number()
	}

	return symbol + amount.number()
}

func (amount Amount) number() string {
	places, ok := Decimals(amount.Currency)
	if !ok {
		places = usualDecimals
	}

	sign, minor := "", amount.Minor
	if minor < 0 {
		sign, minor = "-", -minor
	}

	text := fmt.Sprintf("%0*d", places+1, minor)
	whole, fraction := text[:len(text)-places], text[len(text)-places:]

	var grouped strings.Builder

	for index, digit := range whole {
		if index > 0 && (len(whole)-index)%groupDigits == 0 {
			grouped.WriteByte('.')
		}

		grouped.WriteRune(digit)
	}

	if places > 0 {
		grouped.WriteString("," + fraction)
	}

	return sign + grouped.String()
}

// Convert returns an amount of source in smallest units of target, with both
// rates in whole units of one common currency.
func Convert(amount *big.Rat, source, target string, sourceRate, targetRate *big.Rat) *big.Rat {
	result := new(big.Rat).Mul(amount, sourceRate)
	result.Quo(result, targetRate)

	from, _ := Decimals(source)
	into, _ := Decimals(target)
	scale := new(big.Int).Exp(big.NewInt(decimalBase), big.NewInt(int64(abs(into-from))), nil)

	if into >= from {
		return result.Mul(result, new(big.Rat).SetInt(scale))
	}

	return result.Quo(result, new(big.Rat).SetInt(scale))
}

// Round rounds halves up.
func Round(value *big.Rat) int64 {
	const half = 2

	numerator := new(big.Int).Mul(value.Num(), big.NewInt(half))
	numerator.Add(numerator, value.Denom())

	// Div rounds towards minus infinity for a positive divisor.
	return numerator.Div(numerator, new(big.Int).Mul(value.Denom(), big.NewInt(half))).Int64()
}

func abs(value int) int {
	if value < 0 {
		return -value
	}

	return value
}
