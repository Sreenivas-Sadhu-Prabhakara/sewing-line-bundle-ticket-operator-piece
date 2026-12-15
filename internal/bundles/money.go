package bundles

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Money in this tool is an int64 count of minor units — paise in India,
// centavos in the Philippines. There is no float anywhere in the arithmetic
// that produces a wage, because a wage that is a tenth of a paisa out is a
// wage somebody will argue about, and because 0.1 + 0.2 is not 0.3 in binary
// floating point.
//
// Piece rates, however, are routinely finer than one minor unit. A shoulder
// join at 37.5 paise a piece is an ordinary rate on an ordinary rate sheet,
// and a tool that could only hold whole paise would silently round every rate
// on the sheet before it ever multiplied by a piece count. So a rate is held
// in THOUSANDTHS of a minor unit per piece:
//
//	37.5 paise a piece  =  37500 milli-paise  =  Rate{MilliMinor: 37500}
//
// and the rounding happens once, at the line of the payout sheet, where it can
// be seen and checked.

// MilliPerMinor is how many thousandths make up one minor unit.
const MilliPerMinor = 1000

// MinorPerMajor is how many minor units make one rupee or one peso. Both
// currencies this tool serves are divided into a hundred.
const MinorPerMajor = 100

// RoundingRule is the one rounding rule in this tool, stated here, shown in
// the interface and on the payout sheet, and proved in money_test.go.
const RoundingRule = "half up, at each payout line, to the nearest minor unit (paise or centavo); the sheet total is the sum of the already-rounded lines, never a rounding of a bigger sum"

// Rate is a piece rate as it stood when the work was recorded.
//
// It travels with the scan, not with the style, which is the whole point: a
// rate sheet revised next Monday changes what the next bundle pays and cannot
// reach back into what somebody has already earned.
type Rate struct {
	// MilliMinor is thousandths of one minor unit per piece.
	MilliMinor int64 `json:"milliMinor"`
	// From is the date the unit asserts this rate took effect — a date off
	// the rate sheet, typed by a person, not read from the clock.
	From Date `json:"from"`
	// Note is where the rate came from: the rate-sheet reference, the
	// revision number, the meeting it was agreed at. Free text, the unit's
	// own words, and the thing an operator can ask to see.
	Note string `json:"note"`
}

// Set reports whether a rate has actually been entered. An operation with no
// rate is not an operation that pays nothing; it is one nobody has priced, and
// scanning against it is refused rather than paid at zero.
func (r Rate) Set() bool { return r.MilliMinor > 0 }

// Validate refuses a rate that cannot be paid.
func (r Rate) Validate() error {
	if r.MilliMinor <= 0 {
		return fmt.Errorf("a piece rate must be more than nought; %d thousandths of a minor unit is not a rate anybody can be paid", r.MilliMinor)
	}
	// A rate of a thousand rupees a piece is a typo, not a rate. The cap is
	// generous enough for any garment operation and tight enough to catch a
	// rate typed in rupees into a field that wants paise.
	if r.MilliMinor > 100*MinorPerMajor*MilliPerMinor {
		return fmt.Errorf("a piece rate of %s a piece is far outside anything this tool will accept; check whether the figure was typed in rupees where paise were wanted", r.String())
	}
	if r.From.Zero() {
		return fmt.Errorf("a piece rate needs the date it took effect, so the payout sheet can say which rate sheet an operator was paid from")
	}
	return nil
}

// String renders a rate in major units with up to five decimal places and no
// trailing zeroes: 0.375 for 37.5 paise, 2 for two rupees.
func (r Rate) String() string {
	return trimDecimal(r.MilliMinor, MinorPerMajor*MilliPerMinor)
}

// PaiseString renders the rate in minor units, which is how a rate sheet in a
// sewing unit is usually written: "37.5".
func (r Rate) PaiseString() string {
	return trimDecimal(r.MilliMinor, MilliPerMinor)
}

// Amount is what a number of pieces at this rate comes to, in whole minor
// units, rounded half up.
//
// Half up is chosen over banker's rounding because it is the rule a person
// doing the same sum on paper will use, and a payout sheet an operator cannot
// reproduce by hand is a payout sheet that does not settle an argument. The
// bias it introduces is at most half a paise a line and is in the operator's
// favour.
//
// Pieces are never negative: a correction that takes work away is recorded as
// a superseding entry with a smaller piece count, never as a negative one.
func (r Rate) Amount(pieces int) (int64, error) {
	if pieces < 0 {
		return 0, fmt.Errorf("a piece count cannot be negative; %d is not a number of pieces", pieces)
	}
	if !r.Set() {
		return 0, fmt.Errorf("this work has no piece rate recorded against it, so there is no amount to pay; price the operation on the rate sheet first")
	}
	// Guard the multiplication before doing it. At the rate ceiling above,
	// this only trips on a piece count nobody could sew, but an overflow
	// here would turn a wage negative and must never be possible.
	if pieces > 0 && r.MilliMinor > math.MaxInt64/int64(pieces) {
		return 0, fmt.Errorf("%d pieces at %s a piece is too large a figure for this tool", pieces, r.String())
	}
	milli := r.MilliMinor * int64(pieces)
	return (milli + MilliPerMinor/2) / MilliPerMinor, nil
}

// ParseRateMinor reads a rate written in minor units per piece — "37.5", "40",
// "0.5" — which is how rate sheets in sewing units are written. Up to three
// decimal places are kept; a fourth is refused rather than quietly dropped,
// because dropping it is exactly the silent rounding this type exists to stop.
func ParseRateMinor(raw string) (int64, error) {
	return parseScaled(raw, MilliPerMinor, "paise or centavos per piece")
}

// ParseRateMajor reads a rate written in rupees or pesos per piece — "0.375".
// Up to five decimal places are kept.
func ParseRateMajor(raw string) (int64, error) {
	return parseScaled(raw, MinorPerMajor*MilliPerMinor, "rupees or pesos per piece")
}

// parseScaled reads a decimal string into an integer count of 1/scale units,
// by hand rather than through a float, and refuses anything finer than the
// scale can hold.
func parseScaled(raw string, scale int64, unit string) (int64, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return 0, fmt.Errorf("no rate was given (expected a figure in %s)", unit)
	}
	if strings.HasPrefix(text, "+") {
		text = text[1:]
	}
	if strings.HasPrefix(text, "-") {
		return 0, fmt.Errorf("%q is negative; a piece rate cannot be", raw)
	}
	whole, frac, hasFrac := strings.Cut(text, ".")
	if whole == "" {
		whole = "0"
	}
	if hasFrac && frac == "" {
		frac = "0"
	}
	digits := int64(1)
	for digits < scale {
		digits *= 10
	}
	places := 0
	for d := digits; d > 1; d /= 10 {
		places++
	}
	if len(frac) > places {
		return 0, fmt.Errorf("%q has more than %d decimal places; this tool holds a rate to %d places in %s and will not round one away without saying so", raw, places, places, unit)
	}
	for len(frac) < places {
		frac += "0"
	}
	wholeValue, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not a figure in %s", raw, unit)
	}
	fracValue := int64(0)
	if frac != "" {
		fracValue, err = strconv.ParseInt(frac, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("%q is not a figure in %s", raw, unit)
		}
	}
	if wholeValue > (math.MaxInt64-fracValue)/scale {
		return 0, fmt.Errorf("%q is too large a rate for this tool", raw)
	}
	return wholeValue*scale + fracValue, nil
}

// MinorString renders an amount of minor units as major units with exactly two
// decimal places: 1234 paise is "12.34".
func MinorString(minor int64) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	return fmt.Sprintf("%s%d.%02d", sign, minor/MinorPerMajor, minor%MinorPerMajor)
}

// trimDecimal renders value/scale with no trailing zeroes and no trailing dot.
func trimDecimal(value, scale int64) string {
	places := 0
	for d := scale; d > 1; d /= 10 {
		places++
	}
	text := fmt.Sprintf("%d.%0*d", value/scale, places, value%scale)
	text = strings.TrimRight(text, "0")
	return strings.TrimSuffix(text, ".")
}
