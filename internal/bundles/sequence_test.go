package bundles

import (
	"strings"
	"testing"
)

func flagFor(t *testing.T, flags []Flag, kind, opCode string) Flag {
	t.Helper()
	for _, f := range flags {
		if f.Kind == kind && (opCode == "" || f.OpCode == opCode) {
			return f
		}
	}
	t.Fatalf("no %s flag for operation %q in %+v", kind, opCode, flags)
	return Flag{}
}

// Scanning operation 40 when 30 was never recorded is a signal. It is either a
// skipped step or a missed scan, and the tool says so rather than accepting it
// quietly.
func TestASkippedOperationIsFlaggedWithTheBundleAndTheGap(t *testing.T) {
	r := fixture(t)
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	scan(t, r, "LOT-1-M-01", "NKR", "OP-01", later(1))
	// NTS (sequence 30) is never recorded.
	scan(t, r, "LOT-1-M-01", "SLA", "OP-02", later(2))

	flags := r.BundleFlags("LOT-1-M-01")
	gap := flagFor(t, flags, FlagGap, "NTS")
	if gap.OpSeq != 30 {
		t.Errorf("the gap is reported at sequence %d, want 30", gap.OpSeq)
	}
	if gap.Ticket != "LOT-1-M-01" {
		t.Errorf("the gap must name the bundle; got %q", gap.Ticket)
	}
	// Trap 10: a flag that does not say which rule it came from is a bare
	// verdict nobody can act on.
	if gap.Rule == "" || !strings.Contains(gap.Rule, "TS-402") {
		t.Errorf("the gap must cite the bill it breaches; rule = %q", gap.Rule)
	}
	for _, want := range []string{"skipped", "missed", "not been paid"} {
		if !strings.Contains(gap.Detail, want) {
			t.Errorf("the gap must say both readings are possible; %q missing from %q", want, gap.Detail)
		}
	}
	// Operation 50 is above the furthest recorded and is simply not done yet,
	// which is not a gap.
	for _, f := range flags {
		if f.Kind == FlagGap && f.OpCode == "SSC" {
			t.Errorf("work that has not reached an operation yet was reported as a gap: %+v", f)
		}
	}
}

func TestARepeatedOperationIsFlagged(t *testing.T) {
	r := fixture(t)
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(1)) // the same operator again
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-02", later(2)) // and somebody else

	flag := flagFor(t, r.BundleFlags("LOT-1-M-01"), FlagRepeatedScan, "SHJ")
	if !strings.Contains(flag.Detail, "2 more time") {
		t.Errorf("the flag should count both later scans; got %q", flag.Detail)
	}
	if !strings.Contains(flag.Rule, "pays one operator once") {
		t.Errorf("the flag must cite the rule; got %q", flag.Rule)
	}
	if len(r.Live()) != 1 {
		t.Errorf("%d live entries after a repeat; want 1", len(r.Live()))
	}
}

// The one that has to be settled before the shift is paid: the garment has
// gone to finishing and nobody can go back and look at it.
func TestABundleThatFinishesWithAGapIsFlagged(t *testing.T) {
	r := fixture(t)
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	scan(t, r, "LOT-1-M-01", "NKR", "OP-01", later(1))
	// NTS skipped.
	scan(t, r, "LOT-1-M-01", "SLA", "OP-02", later(2))
	scan(t, r, "LOT-1-M-01", "SSC", "OP-03", later(3)) // the last operation

	flags := r.BundleFlags("LOT-1-M-01")
	finished := flagFor(t, flags, FlagFinishedWithGap, "SSC")
	if !strings.Contains(finished.Detail, "left the line") {
		t.Errorf("the flag should say why it is urgent; got %q", finished.Detail)
	}
	flagFor(t, flags, FlagGap, "NTS")

	// A complete bundle raises nothing.
	for _, op := range []string{"SHJ", "NKR", "NTS", "SLA", "SSC"} {
		scan(t, r, "LOT-1-M-02", op, "OP-01", later(10))
	}
	if clean := r.BundleFlags("LOT-1-M-02"); len(clean) != 0 {
		t.Errorf("a bundle scanned at every operation raised %+v", clean)
	}
}

func TestDeclaringAnOperationNotDoneClosesTheGapDeliberately(t *testing.T) {
	r := fixture(t)
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	scan(t, r, "LOT-1-M-01", "SLA", "OP-02", later(1))
	if !hasFlag(r.BundleFlags("LOT-1-M-01"), FlagGap) {
		t.Fatal("the gap was not raised, so this test proves nothing")
	}

	if _, err := r.DeclareNotDone(NotDoneRequest{
		Ticket: "LOT-1-M-01", OpCode: "NKR", By: "OP-03",
		Reason: "no rib on this size, confirmed with the cutting room", ShiftDate: testShift,
	}, later(5)); err != nil {
		t.Fatalf("declare not done: %v", err)
	}
	if _, err := r.DeclareNotDone(NotDoneRequest{
		Ticket: "LOT-1-M-01", OpCode: "NTS", By: "OP-03",
		Reason: "no rib on this size, so nothing to top-stitch", ShiftDate: testShift,
	}, later(6)); err != nil {
		t.Fatalf("declare not done: %v", err)
	}
	if flags := r.BundleFlags("LOT-1-M-01"); hasFlag(flags, FlagGap) {
		t.Errorf("a declared operation is still reported as a gap: %+v", flags)
	}
	// A declaration pays nothing.
	for _, e := range r.Live() {
		if e.Kind == KindNotDone {
			t.Fatalf("a not-done declaration is live and would be paid: %+v", e)
		}
	}
	// And it needs a reason and a name.
	if _, err := r.DeclareNotDone(NotDoneRequest{Ticket: "LOT-1-M-02", OpCode: "NKR", By: "OP-03", Reason: "no", ShiftDate: testShift}, later(7)); err == nil {
		t.Error("a declaration was accepted with no usable reason")
	}
	if _, err := r.DeclareNotDone(NotDoneRequest{Ticket: "LOT-1-M-02", OpCode: "NKR", By: "NOBODY", Reason: "not applicable to this size", ShiftDate: testShift}, later(7)); err == nil {
		t.Error("a declaration was accepted unsigned")
	}
}

func TestADeclarationCannotOverwriteRecordedWork(t *testing.T) {
	r := fixture(t)
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	_, err := r.DeclareNotDone(NotDoneRequest{Ticket: "LOT-1-M-01", OpCode: "SHJ", By: "OP-03", Reason: "claiming it was never done", ShiftDate: testShift}, later(1))
	if err == nil {
		t.Fatal("recorded work was declared undone, which would quietly unpay an operator")
	}
	if !strings.Contains(err.Error(), "correct it") {
		t.Errorf("the refusal should point at the correction path; got %v", err)
	}
}

// The reconciliation is the shift-end answer to "did we lose any work today?".
func TestReconcileListsEveryBundleThatSkippedAnOperation(t *testing.T) {
	r := fixture(t)
	// Bundle 1 skips NTS and finishes.
	for _, op := range []string{"SHJ", "NKR", "SLA", "SSC"} {
		scan(t, r, "LOT-1-M-01", op, "OP-01", later(0))
	}
	// Bundle 2 is clean as far as it has got.
	scan(t, r, "LOT-1-M-02", "SHJ", "OP-02", later(1))
	scan(t, r, "LOT-1-M-02", "NKR", "OP-02", later(2))

	rec := r.Reconcile(Filter{})
	if rec.Bundles != 2 {
		t.Fatalf("examined %d bundles, want 2", rec.Bundles)
	}
	if rec.BundlesWithGaps != 1 {
		t.Fatalf("%d bundles with gaps, want 1", rec.BundlesWithGaps)
	}
	if len(rec.Rows) != 1 {
		t.Fatalf("%d rows, want 1: %+v", len(rec.Rows), rec.Rows)
	}
	row := rec.Rows[0]
	if row.Ticket != "LOT-1-M-01" || row.OpCode != "NTS" || row.OpSeq != 30 {
		t.Errorf("row = %+v, want the NTS gap on LOT-1-M-01", row)
	}
	if !row.Finished {
		t.Error("the bundle has been scanned at the last operation and the row does not say so")
	}
	// 25 pieces at 55 paise = 1375 paise at risk.
	if row.WouldPayMinor != 1375 || rec.AtRiskMinor != 1375 {
		t.Errorf("value at risk = %d / %d paise, want 1375", row.WouldPayMinor, rec.AtRiskMinor)
	}
	for _, want := range []string{"NOT a finding that the work was not done", "unknown"} {
		if !strings.Contains(rec.Note, want) {
			t.Errorf("the reconciliation must not read as a verdict; %q missing from the note", want)
		}
	}
}

// Trap 11: an empty result must never read as "all clear". A bundle whose
// style cannot be resolved is listed, not counted as clean.
func TestABundleThatCannotBeReadIsReportedRatherThanPassed(t *testing.T) {
	r := fixture(t)
	r.Lots = nil // as a hand-edited file might leave it
	flags := r.BundleFlags("LOT-1-M-01")
	if !hasFlag(flags, FlagUnreadableBundle) {
		t.Fatalf("an unresolvable bundle produced %+v instead of a loud flag", flags)
	}
	rec := r.Reconcile(Filter{})
	if len(rec.Unreadable) != 2 {
		t.Errorf("%d unreadable bundles listed, want 2", len(rec.Unreadable))
	}
	if len(rec.Rows) != 0 {
		t.Errorf("unreadable bundles produced gap rows: %+v", rec.Rows)
	}
}

func TestFiltersNarrowTheReconciliation(t *testing.T) {
	r := fixture(t)
	if _, err := r.Issue(IssueRequest{
		Lot: "LOT-2", Style: "TS-402", CutOn: MustParseDate("2026-11-30"), Line: "LINE-B",
		PiecesPerBundle: 25, Sizes: []SizeQuantity{{Size: "L", Pieces: 25}},
	}); err != nil {
		t.Fatalf("issue: %v", err)
	}
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	scan(t, r, "LOT-1-M-01", "SLA", "OP-01", later(1))
	scan(t, r, "LOT-2-L-01", "SHJ", "OP-01", later(2))
	scan(t, r, "LOT-2-L-01", "SLA", "OP-01", later(3))

	if got := r.Reconcile(Filter{Line: "LINE-B"}); got.Bundles != 1 || len(got.Rows) != 2 {
		t.Errorf("line filter: %d bundles / %d rows, want 1/2", got.Bundles, len(got.Rows))
	}
	if got := r.Reconcile(Filter{Lot: "lot-1"}); got.Bundles != 2 {
		t.Errorf("lot filter: %d bundles, want 2", got.Bundles)
	}
	if got := r.Reconcile(Filter{Style: "TS-402"}); got.Bundles != 3 {
		t.Errorf("style filter: %d bundles, want 3", got.Bundles)
	}
	if got := r.Reconcile(Filter{Style: "NOPE"}); got.Bundles != 0 || len(got.Rows) != 0 {
		t.Errorf("a filter that matches nothing returned %+v", got)
	}
}

func TestAnOperationOutsideTheBillIsRefusedAtTheScanner(t *testing.T) {
	r := fixture(t)
	_, err := r.Scan(ScanRequest{Ticket: "LOT-1-M-01", OpCode: "XXX", Operator: "OP-01", ShiftDate: testShift}, testNow)
	if err == nil {
		t.Fatal("an operation that is not in the bill was scanned")
	}
	if !strings.Contains(err.Error(), "TS-402") {
		t.Errorf("the refusal should name the style whose bill was checked; got %v", err)
	}
	_, err = r.Scan(ScanRequest{Ticket: "NOT-A-TICKET", OpCode: "SHJ", Operator: "OP-01", ShiftDate: testShift}, testNow)
	if err == nil {
		t.Fatal("a ticket that is not in the register was scanned")
	}
}

func TestAnOperationCannotBeDroppedFromABillThatHasEntries(t *testing.T) {
	r := fixture(t)
	scan(t, r, "LOT-1-M-01", "NTS", "OP-01", later(0))
	style, _ := r.Style("TS-402")
	trimmed := style
	trimmed.Operations = []Operation{}
	for _, op := range style.Operations {
		if op.Code != "NTS" {
			trimmed.Operations = append(trimmed.Operations, op)
		}
	}
	if _, err := r.PutStyle(trimmed); err == nil {
		t.Fatal("an operation with entries against it was deleted from the bill, which would hide the gap it leaves")
	}
}
