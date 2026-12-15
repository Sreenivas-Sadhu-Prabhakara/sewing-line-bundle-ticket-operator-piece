package bundles

import (
	"math"
	"strings"
	"testing"
)

// The rounding rule is stated in RoundingRule and proved here. A payout sheet
// an operator cannot reproduce with a pencil is a payout sheet that does not
// settle an argument, so the rule is the one a person would use: half up.
func TestAmountRoundsHalfUpAtTheLine(t *testing.T) {
	cases := []struct {
		name   string
		milli  int64
		pieces int
		want   int64
	}{
		// 37.5 paise a piece, which is an ordinary rate on an ordinary sheet.
		{"exactly half rounds up", 37500, 25, 938},      // 937.5
		{"just under half rounds down", 37499, 25, 937}, // 937.475
		{"just over half rounds up", 37501, 25, 938},    // 937.525
		{"whole paise need no rounding", 90000, 25, 2250},
		{"a single piece", 37500, 1, 38}, // 37.5
		{"no pieces is no money", 37500, 0, 0},
		{"a rate of one thousandth", 1, 500, 1},      // 0.5 -> 1
		{"a rate of one thousandth, 499", 1, 499, 0}, // 0.499 -> 0
		{"a rate of one thousandth, 1500", 1, 1500, 2},
		{"a big bundle", 120000, 1000, 120000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := testRate(tc.milli).Amount(tc.pieces)
			if err != nil {
				t.Fatalf("Amount: %v", err)
			}
			if got != tc.want {
				t.Errorf("%d pieces at %d milli = %d minor units, want %d", tc.pieces, tc.milli, got, tc.want)
			}
		})
	}
}

// Half up means the operator never loses the half paise. Summing many lines
// that each sit on the half shows the rule is applied per line and not once at
// the end.
func TestRoundingIsAppliedPerLineAndNotToTheTotal(t *testing.T) {
	rate := testRate(37500) // every 25-piece line is 937.5
	lineTotal := int64(0)
	for i := 0; i < 8; i++ {
		amount, err := rate.Amount(25)
		if err != nil {
			t.Fatalf("Amount: %v", err)
		}
		lineTotal += amount
	}
	if lineTotal != 8*938 {
		t.Errorf("eight lines of 937.5 summed to %d, want %d (each line rounded, then added)", lineTotal, 8*938)
	}
	// Rounding the sum instead would give 7500, half a paise per line less.
	if rounded, _ := rate.Amount(8 * 25); rounded == lineTotal {
		t.Skip("the two orders agree for this rate, so the test proves nothing here")
	} else if rounded != 7500 {
		t.Errorf("rounding the sum gives %d; the test's premise is wrong", rounded)
	}
}

func TestAmountRefusesWhatItCannotPrice(t *testing.T) {
	if _, err := (Rate{}).Amount(10); err == nil {
		t.Error("an unpriced operation returned an amount instead of an error")
	}
	if _, err := testRate(37500).Amount(-1); err == nil {
		t.Error("a negative piece count was priced")
	}
	// An overflow would turn a wage negative, which must be impossible.
	if _, err := (Rate{MilliMinor: math.MaxInt64 / 2, From: testShift}).Amount(5); err == nil {
		t.Error("a multiplication that overflows int64 was not refused")
	}
}

func TestRateValidateCatchesTheTypo(t *testing.T) {
	if err := (Rate{MilliMinor: 37500, From: testShift}).Validate(); err != nil {
		t.Errorf("a good rate was refused: %v", err)
	}
	if err := (Rate{MilliMinor: 0, From: testShift}).Validate(); err == nil {
		t.Error("a rate of nought was accepted")
	}
	if err := (Rate{MilliMinor: -1, From: testShift}).Validate(); err == nil {
		t.Error("a negative rate was accepted")
	}
	if err := (Rate{MilliMinor: 37500}).Validate(); err == nil {
		t.Error("a rate with no effective date was accepted; the payout sheet could not then say which rate sheet it came from")
	}
	// 2,000 rupees a piece: somebody typed rupees into a paise field, twice over.
	if err := (Rate{MilliMinor: 200 * MinorPerMajor * MilliPerMinor, From: testShift}).Validate(); err == nil {
		t.Error("an absurd rate was accepted")
	}
}

func TestParseRateKeepsThreeDecimalsAndRefusesAFourth(t *testing.T) {
	cases := map[string]int64{
		"37.5":  37500,
		"37.50": 37500,
		"0.5":   500,
		"40":    40000,
		"0.001": 1,
		".5":    500,
		" 90 ":  90000,
		"+12.5": 12500,
	}
	for raw, want := range cases {
		got, err := ParseRateMinor(raw)
		if err != nil {
			t.Errorf("ParseRateMinor(%q): %v", raw, err)
			continue
		}
		if got != want {
			t.Errorf("ParseRateMinor(%q) = %d, want %d", raw, got, want)
		}
	}
	for _, raw := range []string{"37.5001", "", "abc", "-1", "1.2.3"} {
		if _, err := ParseRateMinor(raw); err == nil {
			t.Errorf("ParseRateMinor(%q) was accepted", raw)
		}
	}
	if _, err := ParseRateMinor("37.5001"); err == nil || !strings.Contains(err.Error(), "decimal places") {
		t.Errorf("a rate finer than the tool holds must say so rather than be rounded away; got %v", err)
	}
}

func TestParseRateMajorReadsRupeesPerPiece(t *testing.T) {
	got, err := ParseRateMajor("0.375")
	if err != nil {
		t.Fatalf("ParseRateMajor: %v", err)
	}
	if got != 37500 {
		t.Errorf("0.375 rupees a piece = %d, want 37500 thousandths of a paise", got)
	}
	if _, err := ParseRateMajor("0.3750001"); err == nil {
		t.Error("a rate finer than five decimal places was accepted")
	}
}

func TestRenderingShowsTheUnit(t *testing.T) {
	rate := testRate(37500)
	if got := rate.PaiseString(); got != "37.5" {
		t.Errorf("PaiseString = %q, want \"37.5\"", got)
	}
	if got := rate.String(); got != "0.375" {
		t.Errorf("String = %q, want \"0.375\"", got)
	}
	if got := testRate(90000).PaiseString(); got != "90" {
		t.Errorf("PaiseString = %q, want \"90\"", got)
	}
	if got := MinorString(938); got != "9.38" {
		t.Errorf("MinorString(938) = %q, want \"9.38\"", got)
	}
	if got := MinorString(5); got != "0.05" {
		t.Errorf("MinorString(5) = %q, want \"0.05\"", got)
	}
	if got := MinorString(0); got != "0.00" {
		t.Errorf("MinorString(0) = %q, want \"0.00\"", got)
	}
}

func TestMarketsAreNotGuessed(t *testing.T) {
	for _, raw := range []string{"IN", "in", " ph ", "PH"} {
		if _, err := ParseMarket(raw); err != nil {
			t.Errorf("ParseMarket(%q): %v", raw, err)
		}
	}
	// Trap 12: a select that submits its own label text must not resolve to a
	// market. "— choose —" is not India.
	for _, raw := range []string{"", "India", "— choose —", "us"} {
		if _, err := ParseMarket(raw); err == nil {
			t.Errorf("ParseMarket(%q) was accepted", raw)
		}
	}
}
