package bundles

import (
	"strings"
	"testing"
)

// The encoder has not been checked against a published set of reference
// symbols — the README and the explainer page say so, and no scanner
// compatibility is claimed on the strength of these tests. What they do prove
// is everything that can be proved without that reference data.

func TestCode128TableSatisfiesTheStructuralRulesOfTheSymbology(t *testing.T) {
	if err := Code128TableSelfCheck(); err != nil {
		t.Fatalf("the symbol character table is wrong: %v", err)
	}
}

// Round-tripping through an independent decoder is the strongest check
// available here: the decoder knows nothing except the table and the check
// character rule, and it refuses anything that does not satisfy them.
func TestEveryTicketCodeRoundTripsThroughTheDecoder(t *testing.T) {
	codes := []string{
		"LOT-1-M-01",
		"A",
		"LOT-1001-XXL-12",
		"2026.12.01-L-99",
		"ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_.",
		"0123456789",
	}
	for _, code := range codes {
		pattern, err := Code128Pattern(code)
		if err != nil {
			t.Errorf("%q: %v", code, err)
			continue
		}
		// start + data + check + stop
		wantModules := 11*(len([]rune(code))+2) + 13
		if len(pattern) != wantModules {
			t.Errorf("%q: %d modules, want %d", code, len(pattern), wantModules)
		}
		if !strings.HasPrefix(pattern, code128Modules(Code128StartB)) {
			t.Errorf("%q does not open with the Set B start character", code)
		}
		back, err := Code128Decode(pattern)
		if err != nil {
			t.Errorf("%q: decode: %v", code, err)
			continue
		}
		if back != code {
			t.Errorf("%q round-tripped to %q", code, back)
		}
	}
}

// Every Code 128 symbol begins and ends with a bar. A symbol that starts with
// a space is one a reader will not find at all.
func TestEverySymbolBeginsAndEndsWithABar(t *testing.T) {
	pattern, err := Code128Pattern("LOT-1-M-01")
	if err != nil {
		t.Fatalf("pattern: %v", err)
	}
	if pattern[0] != '1' || pattern[len(pattern)-1] != '1' {
		t.Errorf("the symbol runs %c ... %c, want bars at both ends", pattern[0], pattern[len(pattern)-1])
	}
}

func TestTheCheckCharacterIsTheModulo103Weighting(t *testing.T) {
	// Worked by hand from the rule: start B (104) + 1*V(A) + 2*V(B), mod 103.
	// A is value 33, B is 34, so 104 + 33 + 68 = 205; 205 mod 103 = 102.
	got, err := Code128Check("AB")
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if got != 102 {
		t.Errorf("check character for \"AB\" = %d, want 102", got)
	}
	// And a single space, value 0: 104 + 0 = 104; 104 mod 103 = 1.
	if got, err := Code128Check(" "); err != nil || got != 1 {
		t.Errorf("check character for a space = %d (%v), want 1", got, err)
	}
}

// A damaged symbol must be refused, not read as a different ticket. On this
// tool that would be paying the wrong operator for the wrong bundle.
func TestADamagedSymbolIsRefusedRatherThanMisread(t *testing.T) {
	pattern, err := Code128Pattern("LOT-1-M-01")
	if err != nil {
		t.Fatalf("pattern: %v", err)
	}
	// Swap the check character for the one belonging to a different payload.
	other, err := Code128Pattern("LOT-1-M-02")
	if err != nil {
		t.Fatalf("pattern: %v", err)
	}
	stop := code128Modules(Code128Stop)
	body := strings.TrimSuffix(pattern, stop)
	otherBody := strings.TrimSuffix(other, stop)
	tampered := body[:len(body)-11] + otherBody[len(otherBody)-11:] + stop
	if _, err := Code128Decode(tampered); err == nil {
		t.Error("a symbol whose check character disagrees with its data was accepted")
	}

	for _, bad := range []string{
		"",
		"1010101010101",
		strings.Repeat("1", 40),
		body, // no stop character
	} {
		if _, err := Code128Decode(bad); err == nil {
			t.Errorf("Code128Decode(%.20q...) was accepted", bad)
		}
	}
}

func TestCharactersOutsideSetBAreRefused(t *testing.T) {
	for _, bad := range []string{"", "café", "ticket\u0001code", "₹100"} {
		if _, err := Code128Pattern(bad); err == nil {
			t.Errorf("Code128Pattern(%q) was accepted; Set B carries printable ASCII only", bad)
		}
	}
	if _, err := Code128SetBValue('~'); err != nil {
		t.Errorf("tilde is ASCII 126 and is in Set B: %v", err)
	}
	if _, err := Code128SetBValue('\u007f'); err == nil {
		t.Error("ASCII 127 was accepted")
	}
}
