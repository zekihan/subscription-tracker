package date

import (
	"encoding/json"
	"testing"
	"time"
)

func TestDatesMatchTheStandardLibrary(t *testing.T) {
	t.Parallel()

	instant := time.Date(1970, time.January, 1, 0, 0, 0, 0, time.UTC)

	for count := range 365 * 230 {
		day := Date(count)
		want := instant.AddDate(0, 0, count)

		if day.String() != want.Format(time.DateOnly) || In(want, time.UTC) != day {
			t.Fatalf("day %d is %s, want %s", count, day, want.Format(time.DateOnly))
		}

		if day.Month().String() != want.Format("2006-01") {
			t.Fatalf("%s is in month %s", day, day.Month())
		}

		if want.Year() <= LastYear {
			parsed, err := Parse(day.String())
			if err != nil || parsed != day {
				t.Fatalf("parse %s: %v, %v", day, parsed, err)
			}
		}
	}
}

func TestParseRejects(t *testing.T) {
	t.Parallel()

	for _, text := range []string{
		"", "2026-1-1", "2026-02-29", "2026-13-01", "2026-00-10", "2026-01-00", "20260101",
		"2026/01/01", "1969-12-31", "2200-01-01", "2026-01-32", "+026-01-01", "2026-01-01T00:00",
	} {
		parsed, err := Parse(text)
		if err == nil {
			t.Errorf("Parse(%q) = %s", text, parsed)
		}
	}

	_, err := ParseMonth("2026-1")
	if err == nil {
		t.Error("a month needs two digits")
	}
}

func TestToday(t *testing.T) {
	t.Parallel()

	zone, err := time.LoadLocation("Europe/Istanbul")
	if err != nil {
		t.Fatal(err)
	}

	// Around midnight on the 1st, the time zone decides the month.
	late := time.Date(2026, time.December, 31, 21, 30, 0, 0, time.UTC)
	if got := In(late, zone).String(); got != "2027-01-01" {
		t.Errorf("today in Istanbul = %s", got)
	}

	if got := In(late, time.UTC).String(); got != "2026-12-31" {
		t.Errorf("today in UTC = %s", got)
	}
}

func TestMonths(t *testing.T) {
	t.Parallel()

	month, err := ParseMonth("2027-02")
	if err != nil {
		t.Fatal(err)
	}

	if month.First().String() != "2027-02-01" || month.Last().String() != "2027-02-28" ||
		month.On(31).String() != "2027-02-28" || (month-2).String() != "2026-12" {
		t.Errorf("%s runs from %s to %s", month, month.First(), month.Last())
	}

	encoded, err := json.Marshal(map[string]any{"on": month.First(), "in": month})
	if err != nil || string(encoded) != `{"in":"2027-02","on":"2027-02-01"}` {
		t.Errorf("json = %s, %v", encoded, err)
	}
}
