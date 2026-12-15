package bundles

import (
	"testing"
	"time"
)

// One fixture for the whole package: a five-operation T-shirt bill, three
// operators on one line, and a cut lot of fifty pieces in two bundles of
// twenty-five. Every test that needs a sewing floor starts here, so a test
// that fails is failing about its own subject and not about its setup.

var (
	testShift = MustParseDate("2026-12-01")
	testNow   = time.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)
)

func later(minutes int) time.Time { return testNow.Add(time.Duration(minutes) * time.Minute) }

func testRate(milli int64) Rate {
	return Rate{MilliMinor: milli, From: MustParseDate("2026-11-01"), Note: "rate sheet 2026-11 rev 1"}
}

func fixture(t *testing.T) *Register {
	t.Helper()
	r := New()
	r.Unit = Unit{Name: "Test unit", Market: India, ShiftHours: "8"}

	if _, err := r.PutStyle(Style{
		Code: "TS-402",
		Name: "Short-sleeve crew-neck T-shirt",
		Operations: []Operation{
			{Seq: 10, Code: "SHJ", Name: "Shoulder join", Rate: testRate(37500)},
			{Seq: 20, Code: "NKR", Name: "Neck rib attach", Rate: testRate(90000)},
			{Seq: 30, Code: "NTS", Name: "Neck top-stitch", Rate: testRate(55000)},
			{Seq: 40, Code: "SLA", Name: "Sleeve attach", Rate: testRate(120000)},
			{Seq: 50, Code: "SSC", Name: "Side seam close", Rate: testRate(110000)},
		},
	}); err != nil {
		t.Fatalf("style: %v", err)
	}

	for _, operator := range []Operator{
		{Code: "OP-01", Name: "Asha", Line: "LINE-A", Active: true},
		{Code: "OP-02", Name: "Beena", Line: "LINE-A", Active: true},
		{Code: "OP-03", Name: "Chitra", Line: "LINE-A", Active: true},
	} {
		if _, err := r.PutOperator(operator); err != nil {
			t.Fatalf("operator: %v", err)
		}
	}

	if _, err := r.Issue(IssueRequest{
		Lot: "LOT-1", Style: "TS-402", Colour: "Navy", Order: "PO-1",
		CutOn: MustParseDate("2026-11-30"), Line: "LINE-A",
		PiecesPerBundle: 25,
		Sizes:           []SizeQuantity{{Size: "M", Pieces: 50}},
	}); err != nil {
		t.Fatalf("issue: %v", err)
	}
	return r
}

// scan is the common case: one operator, one bundle, one operation, the whole
// bundle, on the test shift.
func scan(t *testing.T, r *Register, ticket, op, operator string, at time.Time) ScanResult {
	t.Helper()
	result, err := r.Scan(ScanRequest{Ticket: ticket, OpCode: op, Operator: operator, ShiftDate: testShift}, at)
	if err != nil {
		t.Fatalf("scan %s/%s by %s: %v", ticket, op, operator, err)
	}
	return result
}
