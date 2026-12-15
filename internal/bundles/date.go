package bundles

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Date is a calendar day with no time and no zone.
//
// Two different kinds of date appear in this tool and they are deliberately
// different types of thing. The SHIFT DATE on an entry is a Date: a day a
// person asserts, typed off a bundle ticket or a shift board, which may be
// yesterday because the night shift was keyed in this morning. The RECORDING
// TIME is a time.Time read from the clock and never typed by anybody. Mixing
// the two is how a piece-rate register stops being evidence of anything.
type Date struct {
	Year  int        `json:"year"`
	Month time.Month `json:"month"`
	Day   int        `json:"day"`
}

// ISO is the only date format this tool reads or writes: YYYY-MM-DD, which is
// what an <input type="date"> sends and what a spreadsheet sorts correctly.
const ISO = "2006-01-02"

// NewDate normalises as it builds. Callers that need a day refused rather than
// rolled over into the next month use ParseDate.
func NewDate(year int, month time.Month, day int) Date {
	return fromTime(time.Date(year, month, day, 0, 0, 0, 0, time.UTC))
}

func fromTime(t time.Time) Date {
	return Date{Year: t.Year(), Month: t.Month(), Day: t.Day()}
}

// Time is the midnight UTC instant of the day, used only as the engine for
// comparisons. It never escapes this package as a time.
func (d Date) Time() time.Time {
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC)
}

// Zero reports whether the date was never set. "Not recorded" is a meaningful
// state in this tool and is never silently turned into a real day.
func (d Date) Zero() bool { return d.Year == 0 && d.Month == 0 && d.Day == 0 }

// String renders YYYY-MM-DD, or "" for a date that was never set.
func (d Date) String() string {
	if d.Zero() {
		return ""
	}
	return d.Time().Format(ISO)
}

func (d Date) Before(o Date) bool { return d.Time().Before(o.Time()) }
func (d Date) After(o Date) bool  { return d.Time().After(o.Time()) }
func (d Date) Equal(o Date) bool  { return d == o }

// ParseDate reads YYYY-MM-DD and refuses a day that does not exist in its
// month, so 2026-02-30 is an error rather than quietly becoming 2 March. An
// empty string parses to the zero date without complaint.
func ParseDate(raw string) (Date, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Date{}, nil
	}
	t, err := time.ParseInLocation(ISO, raw, time.UTC)
	if err != nil {
		return Date{}, fmt.Errorf("%q is not a date in YYYY-MM-DD form", raw)
	}
	// time.Parse normalises an impossible day instead of refusing it, so the
	// only reliable check is to format it back and compare.
	if t.Format(ISO) != raw {
		return Date{}, fmt.Errorf("%q is not a real date", raw)
	}
	return fromTime(t), nil
}

// MustParseDate is for tests and literals in this repository, where a bad date
// is a bug rather than bad input.
func MustParseDate(raw string) Date {
	d, err := ParseDate(raw)
	if err != nil {
		panic(err)
	}
	return d
}

// MarshalJSON writes the ISO string the interface expects, and the zero date as
// "" rather than a 0000-00-00 that no date input will accept.
func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

// UnmarshalJSON accepts the ISO string, and also the year/month/day object a
// data file written by an older build may hold.
func (d *Date) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		parsed, err := ParseDate(s)
		if err != nil {
			return err
		}
		*d = parsed
		return nil
	}
	var shape struct {
		Year  int        `json:"year"`
		Month time.Month `json:"month"`
		Day   int        `json:"day"`
	}
	if err := json.Unmarshal(raw, &shape); err != nil {
		return fmt.Errorf("could not read a date from %s", string(raw))
	}
	if shape.Year == 0 && shape.Month == 0 && shape.Day == 0 {
		*d = Date{}
		return nil
	}
	*d = NewDate(shape.Year, shape.Month, shape.Day)
	return nil
}

// Today is the day on this machine, in this machine's own zone. The shift that
// is running now is the local day, not a UTC one.
func Today() Date {
	now := time.Now()
	return NewDate(now.Year(), now.Month(), now.Day())
}

// DaysBetween counts whole days from a to b, negative when b is earlier.
func DaysBetween(a, b Date) int {
	if a.Zero() || b.Zero() {
		return 0
	}
	return int(b.Time().Sub(a.Time()).Hours() / 24)
}
