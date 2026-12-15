package bundles

import (
	"strings"
	"testing"
)

func opWIP(t *testing.T, wip WIP, style, code string) OperationWIP {
	t.Helper()
	for _, s := range wip.Styles {
		if s.Style != style {
			continue
		}
		for _, op := range s.Operations {
			if op.Code == code {
				return op
			}
		}
	}
	t.Fatalf("no operation %s of style %s in %+v", code, style, wip)
	return OperationWIP{}
}

// The three states are kept apart in the model, which is where it has to start.
func TestOperationStateKeepsRecordedNotDoneAndUnknownApart(t *testing.T) {
	r := fixture(t)
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	if _, err := r.DeclareNotDone(NotDoneRequest{
		Ticket: "LOT-1-M-01", OpCode: "NKR", By: "OP-03",
		Reason: "no rib on this size", ShiftDate: testShift,
	}, later(1)); err != nil {
		t.Fatalf("declare: %v", err)
	}

	if state, entry := r.OperationState("LOT-1-M-01", "SHJ"); state != StateRecorded || entry.Pieces != 25 {
		t.Errorf("a scanned operation reads %q / %d pieces, want %q / 25", state, entry.Pieces, StateRecorded)
	}
	if state, _ := r.OperationState("LOT-1-M-01", "NKR"); state != StateNotDone {
		t.Errorf("a declared operation reads %q, want %q", state, StateNotDone)
	}
	if state, _ := r.OperationState("LOT-1-M-01", "NTS"); state != StateUnknown {
		t.Errorf("an operation with no entry reads %q, want %q — it is unknown, not nought", state, StateUnknown)
	}

	// A scan after a declaration wins: the work turned out to have been done.
	scan(t, r, "LOT-1-M-01", "NKR", "OP-02", later(5))
	if state, _ := r.OperationState("LOT-1-M-01", "NKR"); state != StateRecorded {
		t.Errorf("after a scan the operation reads %q, want %q", state, StateRecorded)
	}
	// And the declaration is still in the register, because nothing is deleted.
	found := false
	for _, e := range r.EntriesFor("LOT-1-M-01") {
		if e.Kind == KindNotDone {
			found = true
		}
	}
	if !found {
		t.Error("the superseded declaration was removed from an append-only register")
	}
}

// The WIP view has to keep them apart too, because "nothing left to do" and
// "nobody scanned it" look the same in a single column and are not.
func TestWorkInProgressNeverFoldsNotRecordedIntoNotDone(t *testing.T) {
	r := fixture(t)
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	if _, err := r.DeclareNotDone(NotDoneRequest{
		Ticket: "LOT-1-M-02", OpCode: "SHJ", By: "OP-03",
		Reason: "bundle went back to cutting, parts short", ShiftDate: testShift,
	}, later(1)); err != nil {
		t.Fatalf("declare: %v", err)
	}

	wip := r.WorkInProgress(Filter{}, testNow)
	if wip.Bundles != 2 || wip.Pieces != 50 {
		t.Fatalf("WIP covers %d bundles / %d pieces, want 2/50", wip.Bundles, wip.Pieces)
	}
	shj := opWIP(t, wip, "TS-402", "SHJ")
	if shj.BundlesRecorded != 1 || shj.PiecesRecorded != 25 {
		t.Errorf("recorded = %d bundles / %d pieces, want 1/25", shj.BundlesRecorded, shj.PiecesRecorded)
	}
	if shj.BundlesNotDone != 1 || shj.PiecesNotDone != 25 {
		t.Errorf("declared not done = %d bundles / %d pieces, want 1/25", shj.BundlesNotDone, shj.PiecesNotDone)
	}
	if shj.BundlesNotRecorded != 0 {
		t.Errorf("not recorded = %d bundles, want 0", shj.BundlesNotRecorded)
	}
	if shj.EarnedMinor != 938 {
		t.Errorf("earned = %d paise, want 938", shj.EarnedMinor)
	}

	nts := opWIP(t, wip, "TS-402", "NTS")
	if nts.BundlesNotRecorded != 2 || nts.PiecesNotRecorded != 50 {
		t.Errorf("an operation nobody has reached reads %d bundles / %d pieces not recorded, want 2/50", nts.BundlesNotRecorded, nts.PiecesNotRecorded)
	}
	if nts.BundlesNotDone != 0 {
		t.Errorf("unrecorded work was counted as not done: %+v", nts)
	}
	for _, want := range []string{"not a count of work that was not done", "may be work nobody scanned"} {
		if !strings.Contains(wip.Note, want) {
			t.Errorf("the WIP view must say what \"not recorded\" means; %q missing", want)
		}
	}
}

// The payout sheet is the thing an operator checks. Every column they need to
// follow the arithmetic has to be on it.
func TestPayoutSheetIsCheckableByTheOperator(t *testing.T) {
	r := fixture(t)
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	scan(t, r, "LOT-1-M-01", "NKR", "OP-01", later(1))
	scan(t, r, "LOT-1-M-02", "SHJ", "OP-02", later(2))

	sheet, err := r.Payout(testShift, Filter{}, later(60))
	if err != nil {
		t.Fatalf("payout: %v", err)
	}
	if sheet.Rounding != RoundingRule {
		t.Error("the sheet does not state its rounding rule")
	}
	if sheet.Symbol != "₹" || sheet.MinorName != "paise" {
		t.Errorf("the sheet does not name its money: %q / %q", sheet.Symbol, sheet.MinorName)
	}

	var asha OperatorPayout
	for _, row := range sheet.Operators {
		if row.Code == "OP-01" {
			asha = row
		}
	}
	if len(asha.Lines) != 2 {
		t.Fatalf("OP-01 has %d lines, want 2", len(asha.Lines))
	}
	line := asha.Lines[0]
	if line.Ticket == "" || line.Lot == "" || line.Size == "" || line.Style == "" {
		t.Errorf("a line must name the bundle it came from: %+v", line)
	}
	if line.OpCode == "" || line.OpName == "" || line.OpSeq == 0 {
		t.Errorf("a line must name the operation: %+v", line)
	}
	if line.Pieces != 25 {
		t.Errorf("pieces = %d, want 25", line.Pieces)
	}
	if line.RateText != "37.5" {
		t.Errorf("rate = %q, want \"37.5\"", line.RateText)
	}
	if line.RateFrom.String() != "2026-11-01" {
		t.Errorf("the rate's effective date is %q; without it an operator cannot tell which rate sheet they were paid from", line.RateFrom)
	}
	if line.RateNote == "" {
		t.Error("the rate's source is not on the line")
	}
	if line.AmountMinor != 938 {
		t.Errorf("amount = %d, want 938 (25 x 37.5 paise, half up)", line.AmountMinor)
	}
	if line.RecordedAt.IsZero() || line.ShiftDate.Zero() {
		t.Errorf("both the asserted shift and the recording time belong on the line: %+v", line)
	}

	// 938 + 2250 for OP-01, 938 for OP-02.
	if asha.TotalMinor != 938+2250 {
		t.Errorf("OP-01 total = %d, want %d", asha.TotalMinor, 938+2250)
	}
	if sheet.TotalMinor != 938+2250+938 {
		t.Errorf("sheet total = %d, want %d", sheet.TotalMinor, 938+2250+938)
	}
	if !sheet.Reconciles {
		t.Error("the sheet does not reconcile against its own lines")
	}
}

// The sum of the line amounts has to be the sheet total. A sheet that does not
// add up must say so rather than be paid.
func TestTheSumOfTheLinesIsTheSheetTotal(t *testing.T) {
	r := fixture(t)
	operators := []string{"OP-01", "OP-02", "OP-03"}
	for i, op := range []string{"SHJ", "NKR", "NTS", "SLA", "SSC"} {
		scan(t, r, "LOT-1-M-01", op, operators[i%len(operators)], later(2*i))
		scan(t, r, "LOT-1-M-02", op, operators[(i+1)%len(operators)], later(2*i+1))
	}
	first, _ := r.Holder("LOT-1-M-01", "SHJ")
	if _, err := r.Correct(CorrectionRequest{Supersedes: first.ID, Pieces: 20, Reason: "five pieces short in the bundle"}, later(40)); err != nil {
		t.Fatalf("correct: %v", err)
	}

	sheet, err := r.Payout(testShift, Filter{}, later(60))
	if err != nil {
		t.Fatalf("payout: %v", err)
	}
	lineSum, pieces, lines := int64(0), 0, 0
	operatorSum := int64(0)
	for _, row := range sheet.Operators {
		operatorSum += row.TotalMinor
		rowSum := int64(0)
		for _, line := range row.Lines {
			lineSum += line.AmountMinor
			rowSum += line.AmountMinor
			pieces += line.Pieces
			lines++
		}
		if rowSum != row.TotalMinor {
			t.Errorf("%s: lines add to %d, subtotal says %d", row.Code, rowSum, row.TotalMinor)
		}
	}
	if lineSum != sheet.TotalMinor {
		t.Errorf("the lines add to %d and the sheet says %d", lineSum, sheet.TotalMinor)
	}
	if operatorSum != sheet.TotalMinor {
		t.Errorf("the operator subtotals add to %d and the sheet says %d", operatorSum, sheet.TotalMinor)
	}
	if pieces != sheet.Pieces || lines != sheet.Lines {
		t.Errorf("the sheet counts %d pieces over %d lines; the lines come to %d over %d", sheet.Pieces, sheet.Lines, pieces, lines)
	}
	if !sheet.Reconciles {
		t.Error("the sheet does not reconcile")
	}

	// The superseded entry is on the sheet at nought with its reason, because
	// an operator whose figure changed is entitled to see the old one.
	refusedFound := false
	for _, row := range sheet.Operators {
		for _, line := range row.Refused {
			if line.EntryID == first.ID {
				refusedFound = true
				if line.AmountMinor != 0 {
					t.Errorf("the superseded line still pays %d", line.AmountMinor)
				}
				if !strings.Contains(line.Reason, "superseded by") {
					t.Errorf("the superseded line does not say what replaced it: %q", line.Reason)
				}
			}
		}
	}
	if !refusedFound {
		t.Error("the superseded entry is simply missing from the sheet rather than shown at nought")
	}
}

// Trap 11 on a payout sheet: an operator with no scans has NOT necessarily
// earned nothing. The two claims are kept in different lists with different
// words.
func TestAnOperatorWithNoScansIsNotAnOperatorWhoEarnedNothing(t *testing.T) {
	r := fixture(t)
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))

	sheet, err := r.Payout(testShift, Filter{}, later(60))
	if err != nil {
		t.Fatalf("payout: %v", err)
	}
	for _, row := range sheet.Operators {
		if row.Code != "OP-01" {
			t.Errorf("operator %s appears in the paid list with a total of %d; they have nothing recorded and do not belong there", row.Code, row.TotalMinor)
		}
	}
	if len(sheet.NoScansRecorded) != 2 {
		t.Fatalf("%d operators with nothing recorded, want 2 (OP-02 and OP-03)", len(sheet.NoScansRecorded))
	}
	for _, row := range sheet.NoScansRecorded {
		if row.Status != PayoutNoScansRecorded {
			t.Errorf("%s status = %q, want %q", row.Code, row.Status, PayoutNoScansRecorded)
		}
		if row.TotalMinor != 0 || len(row.Lines) != 0 {
			t.Errorf("%s carries figures it should not: %+v", row.Code, row)
		}
		for _, want := range []string{"not a finding that they did no work", "not an amount of nought", "absence of information"} {
			if !strings.Contains(row.Note, want) {
				t.Errorf("%s: the note must not read as nought earned; %q missing from %q", row.Code, want, row.Note)
			}
		}
	}

	// An operator whose every scan was refused is in the same position: they
	// have entries, none of them paid, and that is not a finding either.
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-02", later(5)) // conflict, pays nothing
	sheet, err = r.Payout(testShift, Filter{}, later(60))
	if err != nil {
		t.Fatalf("payout: %v", err)
	}
	var beena OperatorPayout
	for _, row := range sheet.Operators {
		if row.Code == "OP-02" {
			beena = row
		}
	}
	if beena.Code == "" {
		t.Fatal("an operator with a refused scan vanished from the sheet")
	}
	if beena.Status != PayoutNoScansRecorded {
		t.Errorf("OP-02 status = %q, want %q", beena.Status, PayoutNoScansRecorded)
	}
	if len(beena.Refused) != 1 {
		t.Fatalf("OP-02 has %d refused lines, want 1", len(beena.Refused))
	}
	if !strings.Contains(beena.Refused[0].KindLabel, "not paid") {
		t.Errorf("the refused line does not say it was not paid: %q", beena.Refused[0].KindLabel)
	}
	if !strings.Contains(beena.Note, "not a finding that they did no work") {
		t.Errorf("OP-02's note reads as nought earned: %q", beena.Note)
	}
	if sheet.TotalMinor != 938 {
		t.Errorf("the refused scan changed the sheet total to %d", sheet.TotalMinor)
	}
}

func TestAnInactiveOperatorIsNotListedAsOwedNothing(t *testing.T) {
	r := fixture(t)
	if _, err := r.PutOperator(Operator{Code: "OP-03", Name: "Chitra", Line: "LINE-A", Active: false}); err != nil {
		t.Fatalf("operator: %v", err)
	}
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	sheet, err := r.Payout(testShift, Filter{}, later(60))
	if err != nil {
		t.Fatalf("payout: %v", err)
	}
	for _, row := range sheet.NoScansRecorded {
		if row.Code == "OP-03" {
			t.Error("an operator marked as off the line is listed as having nothing recorded for the shift")
		}
	}
	// And they cannot be scanned for either.
	if _, err := r.Scan(ScanRequest{Ticket: "LOT-1-M-01", OpCode: "NKR", Operator: "OP-03", ShiftDate: testShift}, later(5)); err == nil {
		t.Error("work was recorded against an operator marked as off the line")
	}
}

func TestPayoutIsPerShiftAndPerLine(t *testing.T) {
	r := fixture(t)
	if _, err := r.Issue(IssueRequest{
		Lot: "LOT-2", Style: "TS-402", CutOn: MustParseDate("2026-11-30"), Line: "LINE-B",
		PiecesPerBundle: 25, Sizes: []SizeQuantity{{Size: "L", Pieces: 25}},
	}); err != nil {
		t.Fatalf("issue: %v", err)
	}
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	scan(t, r, "LOT-2-L-01", "SHJ", "OP-01", later(1))
	if _, err := r.Scan(ScanRequest{
		Ticket: "LOT-1-M-02", OpCode: "SHJ", Operator: "OP-01",
		ShiftDate: MustParseDate("2026-11-30"),
	}, later(2)); err != nil {
		t.Fatalf("scan on another shift: %v", err)
	}

	today, err := r.Payout(testShift, Filter{}, later(60))
	if err != nil {
		t.Fatalf("payout: %v", err)
	}
	if today.TotalMinor != 2*938 {
		t.Errorf("today's sheet = %d, want %d: the other shift must not be on it", today.TotalMinor, 2*938)
	}
	lineA, err := r.Payout(testShift, Filter{Line: "LINE-A"}, later(60))
	if err != nil {
		t.Fatalf("payout: %v", err)
	}
	if lineA.TotalMinor != 938 {
		t.Errorf("LINE-A sheet = %d, want 938", lineA.TotalMinor)
	}
	if _, err := r.Payout(Date{}, Filter{}, later(60)); err == nil {
		t.Error("a payout sheet was produced with no shift date")
	}
}

func TestOperatorEarningsWindowAndTheAbsenceOfAny(t *testing.T) {
	r := fixture(t)
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	if _, err := r.Scan(ScanRequest{Ticket: "LOT-1-M-02", OpCode: "SHJ", Operator: "OP-01", ShiftDate: MustParseDate("2026-11-29")}, later(1)); err != nil {
		t.Fatalf("scan: %v", err)
	}
	total, pieces, lines, err := r.OperatorEarnings("OP-01", MustParseDate("2026-12-01"), MustParseDate("2026-12-01"))
	if err != nil {
		t.Fatalf("earnings: %v", err)
	}
	if total != 938 || pieces != 25 || lines != 1 {
		t.Errorf("one shift: %d/%d/%d, want 938/25/1", total, pieces, lines)
	}
	total, _, lines, err = r.OperatorEarnings("OP-01", Date{}, Date{})
	if err != nil {
		t.Fatalf("earnings: %v", err)
	}
	if total != 2*938 || lines != 2 {
		t.Errorf("both shifts: %d over %d lines, want %d over 2", total, lines, 2*938)
	}
	if _, _, _, err := r.OperatorEarnings("NOBODY", Date{}, Date{}); err == nil {
		t.Error("earnings were returned for an operator who is not in the register")
	}
}

func TestIssueCutsTheRemainderBundleRatherThanLosingIt(t *testing.T) {
	r := New()
	r.Unit = Unit{Name: "u", Market: Philippines}
	if _, err := r.PutStyle(Style{Code: "ST-1", Name: "Simple", Operations: []Operation{
		{Seq: 10, Code: "A", Name: "First", Rate: testRate(50000)},
	}}); err != nil {
		t.Fatalf("style: %v", err)
	}
	result, err := r.Issue(IssueRequest{
		Lot: "L-9", Style: "ST-1", CutOn: testShift, PiecesPerBundle: 25,
		Sizes: []SizeQuantity{{Size: "M", Pieces: 54}},
	})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if len(result.Bundles) != 3 {
		t.Fatalf("%d bundles, want 3 (25 + 25 + 4)", len(result.Bundles))
	}
	if result.Bundles[2].Pieces != 4 {
		t.Errorf("the remainder bundle holds %d pieces, want 4", result.Bundles[2].Pieces)
	}
	if result.Pieces != 54 {
		t.Errorf("%d pieces issued, want 54 — nothing may be lost or rounded up", result.Pieces)
	}
	if result.Bundles[0].Ticket != "L-9-M-01" {
		t.Errorf("ticket = %q, want \"L-9-M-01\"", result.Bundles[0].Ticket)
	}
	// Philippine market reads in centavos.
	if r.Unit.Market.MinorName() != "centavos" {
		t.Errorf("minor unit = %q", r.Unit.Market.MinorName())
	}
	if _, err := r.Issue(IssueRequest{Lot: "L-9", Style: "ST-1", CutOn: testShift, PiecesPerBundle: 25, Sizes: []SizeQuantity{{Size: "M", Pieces: 10}}}); err == nil {
		t.Error("the same lot number was cut twice, which would put two tickets with the same code on the floor")
	}
}
