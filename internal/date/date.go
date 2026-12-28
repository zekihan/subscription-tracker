// Package date holds calendar dates without a time or a zone. They are
// YYYY-MM-DD strings outside the program and day numbers inside it.
//
//nolint:funcorder,mnd // Helpers follow what uses them, and calendars are full of numbers.
package date

import (
	"database/sql/driver"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"
)

// Date is a calendar day, counted from 1970-01-01.
type Date int32 //nolint:recvcheck // Only reading changes it.

const (
	// Min and Max lie outside every date the app accepts.
	Min Date = math.MinInt32
	Max Date = math.MaxInt32

	// FirstYear and LastYear bound the dates that Parse accepts.
	FirstYear = 1970
	LastYear  = 2199
	// FirstInput is the first year that a date from outside can have. A program
	// without a date sends 1970-01-01.
	FirstInput = 2000

	monthsPerYear = 12
	dateLength    = len(time.DateOnly)
	monthLength   = len("2006-01")
)

var (
	ErrDate  = errors.New("must be a date as YYYY-MM-DD")
	ErrMonth = errors.New("must be a month as YYYY-MM")
)

// Of returns the day of a year and month, falling back to the month's last day.
func Of(year, month, day int) Date {
	return days(year, month, min(day, DaysIn(year, month)))
}

// Parse reads YYYY-MM-DD.
func Parse(text string) (Date, error) {
	if len(text) != dateLength || text[4] != '-' || text[7] != '-' {
		return 0, ErrDate
	}

	year, yearErr := strconv.ParseUint(text[:4], 10, 16)
	month, monthErr := strconv.ParseUint(text[5:7], 10, 8)
	day, dayErr := strconv.ParseUint(text[8:], 10, 8)

	if yearErr != nil || monthErr != nil || dayErr != nil ||
		year < FirstYear || year > LastYear || month < 1 || month > monthsPerYear ||
		day < 1 || int(day) > DaysIn(int(year), int(month)) {
		return 0, ErrDate
	}

	return days(int(year), int(month), int(day)), nil
}

// In returns the calendar date of an instant in a time zone.
func In(now time.Time, zone *time.Location) Date {
	year, month, day := now.In(zone).Date()

	return days(year, int(month), day)
}

// Civil returns the year, month and day.
func (on Date) Civil() (int, int, int) {
	// Days since 1 March of year 0, in eras of 400 years.
	const (
		daysToEpoch = 719468
		daysPerEra  = 146097
	)

	shifted := int(on) + daysToEpoch
	era := floorDiv(shifted, daysPerEra)
	dayOfEra := shifted - era*daysPerEra
	yearOfEra := (dayOfEra - dayOfEra/1460 + dayOfEra/36524 - dayOfEra/146096) / 365
	dayOfYear := dayOfEra - (365*yearOfEra + yearOfEra/4 - yearOfEra/100)
	shiftedMonth := (5*dayOfYear + 2) / 153
	day := dayOfYear - (153*shiftedMonth+2)/5 + 1
	month := shiftedMonth + 3
	year := yearOfEra + era*400

	if month > monthsPerYear {
		month -= monthsPerYear
		year++
	}

	return year, month, day
}

// Day returns the day of the month.
func (on Date) Day() int {
	_, _, day := on.Civil()

	return day
}

// Month returns the month that the date belongs to.
func (on Date) Month() Month {
	year, month, _ := on.Civil()

	return MonthOf(year, month)
}

// Add returns the date some days later.
func (on Date) Add(count int) Date {
	return on + Date(count) //nolint:gosec // Counts are small.
}

// Sub returns the days from other to d.
func (on Date) Sub(other Date) int { return int(on) - int(other) }

func (on Date) String() string {
	year, month, day := on.Civil()

	return fmt.Sprintf("%04d-%02d-%02d", year, month, day)
}

// MarshalText writes YYYY-MM-DD, also for JSON.
func (on Date) MarshalText() ([]byte, error) { return []byte(on.String()), nil }

// UnmarshalText reads YYYY-MM-DD, also from JSON.
func (on *Date) UnmarshalText(text []byte) error {
	parsed, err := Parse(string(text))
	if err != nil {
		return err
	}

	*on = parsed

	return nil
}

// Value stores the date as text.
func (on Date) Value() (driver.Value, error) { return on.String(), nil }

// Scan reads a stored date.
func (on *Date) Scan(value any) error {
	text, ok := value.(string)
	if !ok {
		return fmt.Errorf("scan date from %T: %w", value, ErrDate)
	}

	return on.UnmarshalText([]byte(text))
}

// Month is a calendar month, counted from January of year 0.
type Month int32 //nolint:recvcheck // Only reading changes it.

// MonthOf returns the month of a year.
func MonthOf(year, month int) Month {
	return Month(year*monthsPerYear + month - 1) //nolint:gosec // Years are small.
}

// ParseMonth reads YYYY-MM.
func ParseMonth(text string) (Month, error) {
	if len(text) != monthLength {
		return 0, ErrMonth
	}

	first, err := Parse(text + "-01")
	if err != nil {
		return 0, ErrMonth
	}

	return first.Month(), nil
}

// First and Last return the first and last day.
func (month Month) First() Date {
	year, number := month.civil()

	return days(year, number, 1)
}

func (month Month) Last() Date { return (month + 1).First() - 1 }

// On returns a day of the month, falling back to its last day.
func (month Month) On(day int) Date {
	year, number := month.civil()

	return Of(year, number, day)
}

func (month Month) civil() (int, int) {
	year := floorDiv(int(month), monthsPerYear)

	return year, int(month) - year*monthsPerYear + 1
}

func (month Month) String() string {
	year, number := month.civil()

	return fmt.Sprintf("%04d-%02d", year, number)
}

// MarshalText writes YYYY-MM, also for JSON.
func (month Month) MarshalText() ([]byte, error) { return []byte(month.String()), nil }

// UnmarshalText reads YYYY-MM, also from JSON.
func (month *Month) UnmarshalText(text []byte) error {
	parsed, err := ParseMonth(string(text))
	if err != nil {
		return err
	}

	*month = parsed

	return nil
}

// Value stores the month as text.
func (month Month) Value() (driver.Value, error) { return month.String(), nil }

// Scan reads a stored month.
func (month *Month) Scan(value any) error {
	text, ok := value.(string)
	if !ok {
		return fmt.Errorf("scan month from %T: %w", value, ErrMonth)
	}

	return month.UnmarshalText([]byte(text))
}

// DaysIn returns the length of a month.
func DaysIn(year, month int) int {
	switch month {
	case 2:
		if year%4 == 0 && (year%100 != 0 || year%400 == 0) {
			return 29
		}

		return 28
	case 4, 6, 9, 11:
		return 30
	default:
		return 31
	}
}

func days(year, month, day int) Date {
	const (
		daysToEpoch  = 719468
		daysPerEra   = 146097
		yearsPerEra  = 400
		marchOffset  = 9
		firstOfMarch = 3
	)

	if month < firstOfMarch {
		year--

		month += marchOffset
	} else {
		month -= firstOfMarch
	}

	era := floorDiv(year, yearsPerEra)
	yearOfEra := year - era*yearsPerEra
	dayOfYear := (153*month+2)/5 + day - 1
	dayOfEra := yearOfEra*365 + yearOfEra/4 - yearOfEra/100 + dayOfYear

	return Date(era*daysPerEra + dayOfEra - daysToEpoch) //nolint:gosec // Years are small.
}

func floorDiv(value, by int) int {
	quotient := value / by
	if value%by < 0 {
		quotient--
	}

	return quotient
}
