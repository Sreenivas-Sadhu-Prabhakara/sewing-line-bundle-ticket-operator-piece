package bundles

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

// ---------- a coupon pays once ----------

// A noisy line means an operator WILL pass the same ticket over the reader
// twice. The second pass must not pay, must not be silent, and must say what
// the first one recorded.
func TestDoubleScanByTheSameOperatorIsRecordedOnceAndSaysSo(t *testing.T) {
	r := fixture(t)

	first := scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	if first.Outcome != OutcomeRecorded {
		t.Fatalf("first scan outcome = %q, want %q", first.Outcome, OutcomeRecorded)
	}

	second := scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(1))
	if second.Outcome != OutcomeAlreadyRecorded {
		t.Fatalf("second scan outcome = %q, want %q", second.Outcome, OutcomeAlreadyRecorded)
	}
	if !strings.Contains(strings.ToLower(second.Message), "already recorded") {
		t.Errorf("the operator at the scanner must be told it was already recorded; got %q", second.Message)
	}
	if second.Pays.ID != first.Pays.ID {
		t.Errorf("the second scan points at entry #%d, want the original #%d", second.Pays.ID, first.Pays.ID)
	}
	if second.Logged == nil {
		t.Fatal("the second scan must leave a trace in the register, not vanish")
	}
	if second.Logged.Kind != KindDuplicate {
		t.Errorf("logged kind = %q, want %q", second.Logged.Kind, KindDuplicate)
	}

	// The payment is what has to be idempotent.
	live := r.Live()
	if len(live) != 1 {
		t.Fatalf("%d live entries after a double scan, want 1", len(live))
	}
	total, pieces, lines, err := r.OperatorEarnings("OP-01", Date{}, Date{})
	if err != nil {
		t.Fatalf("earnings: %v", err)
	}
	// 25 pieces at 37.5 paise = 937.5 paise, half up = 938.
	if total != 938 || pieces != 25 || lines != 1 {
		t.Errorf("earnings after a double scan = %d paise over %d pieces in %d lines; want 938/25/1", total, pieces, lines)
	}

	// A third pass still pays nothing.
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(2))
	again, _, _, _ := r.OperatorEarnings("OP-01", Date{}, Date{})
	if again != total {
		t.Errorf("a third scan changed the total from %d to %d", total, again)
	}
}

// Two operators reaching for the same bundle is the dispute in miniature. One
// has to win, and the loser has to be told who won and why.
func TestTwoOperatorsOnOneBundleOperationOneWinsAndTheLoserIsTold(t *testing.T) {
	r := fixture(t)

	winner := scan(t, r, "LOT-1-M-01", "NKR", "OP-01", later(0))
	loser := scan(t, r, "LOT-1-M-01", "NKR", "OP-02", later(3))

	if loser.Outcome != OutcomeClaimedByAnother {
		t.Fatalf("loser outcome = %q, want %q", loser.Outcome, OutcomeClaimedByAnother)
	}
	if loser.Pays.Operator != "OP-01" {
		t.Errorf("the coupon pays %q, want OP-01", loser.Pays.Operator)
	}
	for _, want := range []string{"OP-01", "Asha", "#" + itoa(winner.Pays.ID)} {
		if !strings.Contains(loser.Message, want) {
			t.Errorf("the refusal message must name %q so the operator can argue with it; got %q", want, loser.Message)
		}
	}
	if loser.Logged == nil || loser.Logged.Kind != KindConflict {
		t.Fatalf("the refused scan must be recorded as a conflict; got %+v", loser.Logged)
	}
	if loser.Logged.Blocks != winner.Pays.ID {
		t.Errorf("the conflict record points at #%d, want #%d", loser.Logged.Blocks, winner.Pays.ID)
	}

	// The loser earns nothing from it, and the register still says so out loud.
	total, _, _, _ := r.OperatorEarnings("OP-02", Date{}, Date{})
	if total != 0 {
		t.Errorf("the losing operator was paid %d paise", total)
	}
	if len(r.Live()) != 1 {
		t.Errorf("%d live entries, want 1: one bundle and operation pays once", len(r.Live()))
	}
}

func TestADuplicateOrConflictEntryNeverPays(t *testing.T) {
	r := fixture(t)
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(1)) // duplicate
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-02", later(2)) // conflict

	if len(r.Entries) != 3 {
		t.Fatalf("%d entries, want 3: the refused scans are kept", len(r.Entries))
	}
	for _, e := range r.Live() {
		if e.Kind == KindDuplicate || e.Kind == KindConflict {
			t.Fatalf("entry #%d of kind %q is live and would be paid", e.ID, e.Kind)
		}
	}
	sheet, err := r.Payout(testShift, Filter{}, later(10))
	if err != nil {
		t.Fatalf("payout: %v", err)
	}
	if sheet.TotalMinor != 938 {
		t.Errorf("sheet total %d paise, want 938 — the refused scans must contribute nothing", sheet.TotalMinor)
	}
}

// ---------- the rate snapshot ----------

// The promise this tool makes to an operator: a rate revised next week cannot
// reach back into what you already earned. Tested by taking the payout sheet,
// revising the rate, and comparing the serialised sheet byte for byte.
func TestARateRevisionCannotChangeWhatWasAlreadyEarned(t *testing.T) {
	r := fixture(t)
	scan(t, r, "LOT-1-M-01", "SLA", "OP-01", later(0))
	scan(t, r, "LOT-1-M-02", "SLA", "OP-02", later(1))

	before, err := r.Payout(testShift, Filter{}, testNow)
	if err != nil {
		t.Fatalf("payout before: %v", err)
	}
	beforeJSON, err := json.Marshal(before)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	// Double the rate on the operation that was just scanned, effective next
	// Monday, exactly as a revised rate sheet would.
	style, _ := r.Style("TS-402")
	revised := style
	revised.Operations = append([]Operation(nil), style.Operations...)
	for i := range revised.Operations {
		if revised.Operations[i].Code == "SLA" {
			revised.Operations[i].Rate = Rate{MilliMinor: 240000, From: MustParseDate("2026-12-07"), Note: "rate sheet 2026-12 rev 1"}
		}
	}
	if _, err := r.PutStyle(revised); err != nil {
		t.Fatalf("revise the rate: %v", err)
	}
	if op, _ := r.Style("TS-402"); op.Operations[3].Rate.MilliMinor != 240000 {
		t.Fatal("the rate revision did not take effect, so this test proves nothing")
	}

	after, err := r.Payout(testShift, Filter{}, testNow)
	if err != nil {
		t.Fatalf("payout after: %v", err)
	}
	afterJSON, err := json.Marshal(after)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(beforeJSON) != string(afterJSON) {
		t.Errorf("the payout sheet changed when the rate sheet was revised.\nbefore: %s\nafter:  %s", beforeJSON, afterJSON)
	}

	// And the next scan is paid at the new rate, which is the other half of it.
	fresh := scan(t, r, "LOT-1-M-02", "SSC", "OP-02", later(5))
	if fresh.Pays.Rate.MilliMinor != 110000 {
		t.Errorf("an unrevised operation paid %d, want 110000", fresh.Pays.Rate.MilliMinor)
	}
	next := scan(t, r, "LOT-1-M-01", "SSC", "OP-01", later(6))
	if next.Pays.Rate.MilliMinor != 110000 {
		t.Errorf("rate snapshot = %d, want the bill's 110000", next.Pays.Rate.MilliMinor)
	}
}

func TestAnOperationWithNoRateCannotBeScanned(t *testing.T) {
	r := fixture(t)
	// Reach past PutStyle's validation, the way a hand-edited data file would.
	r.Styles[0].Operations[0].Rate = Rate{}
	_, err := r.Scan(ScanRequest{Ticket: "LOT-1-M-01", OpCode: "SHJ", Operator: "OP-01", ShiftDate: testShift}, testNow)
	if err == nil {
		t.Fatal("an unpriced operation was scanned and would have been paid at nought")
	}
	if !strings.Contains(err.Error(), "rate") {
		t.Errorf("the refusal should say the rate is missing; got %v", err)
	}
}

// ---------- corrections ----------

func TestACorrectionSupersedesRatherThanEdits(t *testing.T) {
	r := fixture(t)
	original := scan(t, r, "LOT-1-M-01", "NKR", "OP-01", later(0))

	correction, err := r.Correct(CorrectionRequest{Supersedes: original.Pays.ID, Pieces: 20, Reason: "three pieces went to rework, counted by supervisor"}, later(30))
	if err != nil {
		t.Fatalf("correct: %v", err)
	}
	if correction.Supersedes != original.Pays.ID {
		t.Errorf("the correction points at #%d, want #%d", correction.Supersedes, original.Pays.ID)
	}
	// The original is still there, unchanged. Nothing is edited.
	kept, ok := r.Entry(original.Pays.ID)
	if !ok {
		t.Fatal("the original entry was removed from an append-only register")
	}
	if kept.Pieces != 25 {
		t.Errorf("the original entry now reads %d pieces; it must still read 25", kept.Pieces)
	}
	// The correction inherits the rate snapshot, so correcting a count six
	// weeks later does not reprice the work.
	if correction.Rate != original.Pays.Rate {
		t.Errorf("the correction carries rate %+v, want the original's %+v", correction.Rate, original.Pays.Rate)
	}
	if correction.Operator != "OP-01" || correction.Ticket != "LOT-1-M-01" || correction.OpCode != "NKR" {
		t.Errorf("a correction must not move work: %+v", correction)
	}
	// 20 at 90 paise = 1800.
	total, pieces, lines, _ := r.OperatorEarnings("OP-01", Date{}, Date{})
	if total != 1800 || pieces != 20 || lines != 1 {
		t.Errorf("after correction: %d paise / %d pieces / %d lines, want 1800/20/1", total, pieces, lines)
	}
}

func TestACorrectionChainCannotFork(t *testing.T) {
	r := fixture(t)
	original := scan(t, r, "LOT-1-M-01", "NKR", "OP-01", later(0))
	first, err := r.Correct(CorrectionRequest{Supersedes: original.Pays.ID, Pieces: 20, Reason: "miscounted at the table"}, later(10))
	if err != nil {
		t.Fatalf("first correction: %v", err)
	}
	if _, err := r.Correct(CorrectionRequest{Supersedes: original.Pays.ID, Pieces: 22, Reason: "second thoughts"}, later(20)); err == nil {
		t.Fatal("two corrections superseded the same entry; the register cannot then say which figure stands")
	}
	// Correcting the correction is the way to do it.
	if _, err := r.Correct(CorrectionRequest{Supersedes: first.ID, Pieces: 22, Reason: "recount: twenty-two good pieces"}, later(25)); err != nil {
		t.Fatalf("correcting the correction: %v", err)
	}
	live := r.Live()
	if len(live) != 1 || live[0].Pieces != 22 {
		t.Fatalf("live set after a chain of corrections = %+v, want one entry of 22 pieces", live)
	}
	if problems := r.Verify(); len(problems) != 0 {
		t.Errorf("Verify reported %+v on a clean chain", problems)
	}
}

// THE ORDERING BUG. A sibling tool in this catalog replayed corrections in
// slice order, so a correction that appeared before the entry it superseded
// produced a different figure. The replay here is computed from the
// supersession relation, so the entries can be in any order at all.
func TestCorrectionReplayDoesNotDependOnTheOrderOfTheEntries(t *testing.T) {
	r := fixture(t)
	a := scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	b := scan(t, r, "LOT-1-M-01", "NKR", "OP-02", later(1))
	scan(t, r, "LOT-1-M-02", "SHJ", "OP-03", later(2))
	if _, err := r.Correct(CorrectionRequest{Supersedes: a.Pays.ID, Pieces: 18, Reason: "seven pieces short in the bundle"}, later(10)); err != nil {
		t.Fatalf("correction a: %v", err)
	}
	c2, err := r.Correct(CorrectionRequest{Supersedes: b.Pays.ID, Pieces: 24, Reason: "one piece rejected"}, later(11))
	if err != nil {
		t.Fatalf("correction b: %v", err)
	}
	if _, err := r.Correct(CorrectionRequest{Supersedes: c2.ID, Pieces: 23, Reason: "a second piece rejected"}, later(12)); err != nil {
		t.Fatalf("correction of a correction: %v", err)
	}

	sheet, err := r.Payout(testShift, Filter{}, testNow)
	if err != nil {
		t.Fatalf("payout: %v", err)
	}
	want, err := json.Marshal(sheet)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	wantLive := r.Live()

	original := append([]Entry(nil), r.Entries...)
	orders := map[string][]Entry{
		"reversed":  reverseEntries(original),
		"rotated":   append(append([]Entry(nil), original[3:]...), original[:3]...),
		"shuffled":  shuffleEntries(original),
		"backwards": reverseEntries(shuffleEntries(original)),
	}
	for name, order := range orders {
		r.Entries = append([]Entry(nil), order...)
		gotLive := r.Live()
		if len(gotLive) != len(wantLive) {
			t.Fatalf("%s: %d live entries, want %d", name, len(gotLive), len(wantLive))
		}
		for i := range gotLive {
			if gotLive[i].ID != wantLive[i].ID || gotLive[i].Pieces != wantLive[i].Pieces {
				t.Fatalf("%s: live[%d] = #%d/%d pieces, want #%d/%d", name, i, gotLive[i].ID, gotLive[i].Pieces, wantLive[i].ID, wantLive[i].Pieces)
			}
		}
		got, err := r.Payout(testShift, Filter{}, testNow)
		if err != nil {
			t.Fatalf("%s: payout: %v", name, err)
		}
		gotJSON, err := json.Marshal(got)
		if err != nil {
			t.Fatalf("%s: marshal: %v", name, err)
		}
		if string(gotJSON) != string(want) {
			t.Errorf("%s order produced a different payout sheet.\nwant %s\ngot  %s", name, want, gotJSON)
		}
	}
}

func reverseEntries(in []Entry) []Entry {
	out := make([]Entry, len(in))
	for i, e := range in {
		out[len(in)-1-i] = e
	}
	return out
}

// shuffleEntries interleaves the two halves, which is what a file merged by
// hand or two shifts keyed in at once actually looks like. It is deterministic
// so a failure can be reproduced.
func shuffleEntries(in []Entry) []Entry {
	out := make([]Entry, 0, len(in))
	mid := len(in) / 2
	for i := 0; i < mid || i+mid < len(in); i++ {
		if i+mid < len(in) {
			out = append(out, in[i+mid])
		}
		if i < mid {
			out = append(out, in[i])
		}
	}
	return out
}

func TestACorrectionCannotTargetSomethingThatPaysNothing(t *testing.T) {
	r := fixture(t)
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	dup := scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(1))
	if _, err := r.Correct(CorrectionRequest{Supersedes: dup.Logged.ID, Pieces: 5, Reason: "trying to resurrect a double scan"}, later(5)); err == nil {
		t.Fatal("a double-scan record was corrected into something that pays")
	}
	if _, err := r.Correct(CorrectionRequest{Supersedes: 9999, Pieces: 5, Reason: "no such entry"}, later(5)); err == nil {
		t.Fatal("a correction was accepted against an entry that does not exist")
	}
}

func TestACorrectionNeedsAReasonAndAChange(t *testing.T) {
	r := fixture(t)
	first := scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	if _, err := r.Correct(CorrectionRequest{Supersedes: first.Pays.ID, Pieces: 20, Reason: "x"}, later(1)); err == nil {
		t.Error("a correction was accepted with no usable reason")
	}
	if _, err := r.Correct(CorrectionRequest{Supersedes: first.Pays.ID, Pieces: 25, Reason: "changes nothing at all"}, later(1)); err == nil {
		t.Error("a correction that changes nothing was accepted")
	}
	if _, err := r.Correct(CorrectionRequest{Supersedes: first.Pays.ID, Pieces: 26, Reason: "more pieces than the bundle holds"}, later(1)); err == nil {
		t.Error("a correction claimed more pieces than the bundle holds")
	}
}

// ---------- append-only ----------

func TestShiftDateIsAssertedAndRecordingTimeIsTheClock(t *testing.T) {
	r := fixture(t)
	result, err := r.Scan(ScanRequest{
		Ticket: "LOT-1-M-01", OpCode: "SHJ", Operator: "OP-01",
		ShiftDate: MustParseDate("2026-11-28"),
	}, testNow)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if result.Pays.ShiftDate.String() != "2026-11-28" {
		t.Errorf("shift date = %s, want the asserted 2026-11-28", result.Pays.ShiftDate)
	}
	if !result.Pays.RecordedAt.Equal(testNow) {
		t.Errorf("recorded at %s, want the clock's %s", result.Pays.RecordedAt, testNow)
	}
	if late := result.Pays.LateBy(Date{}); late != 3 {
		t.Errorf("LateBy = %d, want 3 days between the asserted shift and the recording", late)
	}
	flags := r.BundleFlags("LOT-1-M-01")
	if !hasFlag(flags, FlagRecordedLate) {
		t.Errorf("an entry keyed in three days after its shift must be visible; flags = %+v", flags)
	}
}

func TestAFutureShiftDateIsRefused(t *testing.T) {
	r := fixture(t)
	_, err := r.Scan(ScanRequest{Ticket: "LOT-1-M-01", OpCode: "SHJ", Operator: "OP-01", ShiftDate: MustParseDate("2026-12-02")}, testNow)
	if err == nil {
		t.Fatal("work was recorded for a shift that has not happened")
	}
	_, err = r.Scan(ScanRequest{Ticket: "LOT-1-M-01", OpCode: "SHJ", Operator: "OP-01"}, testNow)
	if err == nil {
		t.Fatal("an entry was accepted with no shift date at all")
	}
}

func TestAClockThatHasGoneBackwardsBlocksTheAppend(t *testing.T) {
	r := fixture(t)
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(10))
	_, err := r.Scan(ScanRequest{Ticket: "LOT-1-M-01", OpCode: "NKR", Operator: "OP-01", ShiftDate: testShift}, later(5))
	if err == nil {
		t.Fatal("an entry was appended with a recording time before the entry above it")
	}
	if !strings.Contains(err.Error(), "clock") {
		t.Errorf("the refusal should name the clock; got %v", err)
	}
}

func TestVerifyFindsDamageAHandEditedFileCouldDo(t *testing.T) {
	r := fixture(t)
	first := scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	if _, err := r.Correct(CorrectionRequest{Supersedes: first.Pays.ID, Pieces: 20, Reason: "a genuine recount"}, later(5)); err != nil {
		t.Fatalf("correct: %v", err)
	}
	if problems := r.Verify(); len(problems) != 0 {
		t.Fatalf("a clean register reported %+v", problems)
	}

	// Remove the superseded entry the way a text editor would.
	r.Entries = r.Entries[1:]
	problems := r.Verify()
	if len(problems) == 0 {
		t.Fatal("a correction pointing at a missing entry was not reported; it would simply pay")
	}
	found := false
	for _, p := range problems {
		if strings.Contains(p.What, "missing entry") {
			found = true
		}
	}
	if !found {
		t.Errorf("Verify reported %+v, want a dangling correction", problems)
	}
}

func TestEntriesAreNeverRenumberedAfterAHandEdit(t *testing.T) {
	r := fixture(t)
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	scan(t, r, "LOT-1-M-01", "NKR", "OP-01", later(1))
	r.NextID = 1 // as a hand-edited file might claim
	r.Normalise()
	if r.NextID != 3 {
		t.Fatalf("NextID = %d after normalising a register whose highest entry is #2; want 3", r.NextID)
	}
	next := scan(t, r, "LOT-1-M-01", "NTS", "OP-01", later(2))
	if next.Pays.ID != 3 {
		t.Errorf("a fresh entry took id %d, which would collide with an existing one", next.Pays.ID)
	}
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

func hasFlag(flags []Flag, kind string) bool {
	for _, f := range flags {
		if f.Kind == kind {
			return true
		}
	}
	return false
}
