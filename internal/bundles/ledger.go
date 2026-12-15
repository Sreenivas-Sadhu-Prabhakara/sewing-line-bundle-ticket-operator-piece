package bundles

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Kind is what an entry in the register is.
//
// Only two kinds pay: a scan and a correction. The other three are the record
// of something that happened and must not be lost — a bundle scanned twice, a
// bundle two operators both claimed, an operation somebody declares was never
// performed. Keeping them in the same append-only list as the scans is what
// makes the question "why does my coupon count not match my pay" answerable,
// and that question is the dispute this tool exists to end.
type Kind string

const (
	// KindScan is work recorded. It pays.
	KindScan Kind = "scan"
	// KindCorrection supersedes an earlier scan or correction with a
	// different piece count and a reason. It pays; what it supersedes stops
	// paying. Nothing is edited and nothing is deleted.
	KindCorrection Kind = "correction"
	// KindDuplicate is the same operator scanning the same bundle and
	// operation again. It pays nothing, and it is recorded rather than
	// dropped so that a noisy scanner leaves a trace.
	KindDuplicate Kind = "duplicate"
	// KindConflict is a second operator scanning a bundle and operation
	// another operator already holds. It pays nothing and names who holds it.
	KindConflict Kind = "conflict"
	// KindNotDone is a deliberate declaration that an operation was not
	// performed on a bundle — a step that does not apply to this size, a
	// panel that went to rework. It pays nothing. It is the ONLY thing in
	// this tool that means "no work was done"; the absence of a scan never
	// does.
	KindNotDone Kind = "not-done"
)

// Pays reports whether a kind contributes to earnings. Written once, here, so
// that every view agrees about it.
func (k Kind) Pays() bool { return k == KindScan || k == KindCorrection }

// Label is how a kind reads on a screen.
func (k Kind) Label() string {
	switch k {
	case KindScan:
		return "scan"
	case KindCorrection:
		return "correction"
	case KindDuplicate:
		return "double scan, not paid"
	case KindConflict:
		return "claimed by another operator, not paid"
	case KindNotDone:
		return "declared not done"
	}
	return string(k)
}

// Entry is one line of the append-only register.
//
// Nothing in this package changes an Entry once it has been appended. There is
// no Set method, no Delete method and no API route for either. A mistake is
// put right by appending a correction that references it.
type Entry struct {
	// ID is assigned on append and never reused, even if the file is edited
	// by hand and an entry is removed. Corrections reference it.
	ID   int64 `json:"id"`
	Kind Kind  `json:"kind"`

	Ticket   string `json:"ticket"`
	OpCode   string `json:"opCode"`
	OpSeq    int    `json:"opSeq"`
	Operator string `json:"operator"`
	Line     string `json:"line"`

	// Pieces is what was claimed. On a duplicate or a conflict it is what the
	// losing scan tried to claim, and it is not paid.
	Pieces int `json:"pieces"`

	// Rate is the snapshot. This is the field that makes a rate revision
	// next Monday unable to rewrite what was earned last Friday.
	Rate Rate `json:"rate"`

	// ShiftDate is asserted by a person: the shift this work belongs to.
	ShiftDate Date `json:"shiftDate"`
	// RecordedAt is read from the clock when the entry is appended. It is
	// never supplied by a caller and never back-dated.
	RecordedAt time.Time `json:"recordedAt"`

	// Supersedes is set on a correction only: the entry it replaces.
	Supersedes int64 `json:"supersedes,omitempty"`
	// Blocks is set on a duplicate or a conflict only: the entry that
	// already held this bundle and operation.
	Blocks int64 `json:"blocks,omitempty"`
	// Reason is required on a correction and on a declaration that an
	// operation was not done. It is shown wherever the entry is shown.
	Reason string `json:"reason,omitempty"`
}

// LateBy is how many days after the shift it is asserted for the entry was
// actually recorded. Nought is the normal case. Anything above nought is shown
// in the interface: an entry keyed in three days after the shift is not wrong,
// but a payout sheet that does not say so is hiding something.
func (e Entry) LateBy(_ Date) int {
	if e.ShiftDate.Zero() || e.RecordedAt.IsZero() {
		return 0
	}
	recorded := NewDate(e.RecordedAt.Year(), e.RecordedAt.Month(), e.RecordedAt.Day())
	days := DaysBetween(e.ShiftDate, recorded)
	if days < 0 {
		return 0
	}
	return days
}

// Outcome is what happened to a scan.
const (
	// OutcomeRecorded: the scan was accepted and pays.
	OutcomeRecorded = "recorded"
	// OutcomeAlreadyRecorded: the same operator had already scanned this
	// bundle and operation. The work is counted once.
	OutcomeAlreadyRecorded = "already-recorded"
	// OutcomeClaimedByAnother: another operator holds this bundle and
	// operation. The scan does not pay and the scanner is told who holds it.
	OutcomeClaimedByAnother = "claimed-by-another-operator"
)

// ScanRequest is an operator scanning a coupon off a bundle ticket.
type ScanRequest struct {
	Ticket   string `json:"ticket"`
	OpCode   string `json:"opCode"`
	Operator string `json:"operator"`
	// Pieces left at nought means the whole bundle, which is the usual case:
	// an operator takes the bundle, does the operation on all of it, and
	// tears the coupon.
	Pieces    int  `json:"pieces"`
	ShiftDate Date `json:"shiftDate"`
}

// ScanResult is what the operator at the scanner is told.
type ScanResult struct {
	Outcome string `json:"outcome"`
	Message string `json:"message"`
	// Pays is the entry that stands for this bundle and operation — the new
	// one on a fresh scan, the existing one on a double scan or a conflict.
	Pays Entry `json:"pays"`
	// Logged is the entry that was appended when the scan did not pay. It is
	// there so a double scan leaves a trace rather than vanishing.
	Logged *Entry `json:"logged,omitempty"`
	// AmountMinor is what Pays comes to, in minor units.
	AmountMinor int64 `json:"amountMinor"`
	// Flags are the sequence problems this bundle now has. A scan can be
	// perfectly valid and still raise a flag: that is the point.
	Flags []Flag `json:"flags"`
}

// Scan records one coupon.
//
// It is idempotent in the only sense that matters on a sewing floor: a bundle
// and operation is paid once, to one operator, however many times the barcode
// is passed over the reader. The second pass is answered, loudly, with who
// holds it and what it was paid.
func (r *Register) Scan(req ScanRequest, now time.Time) (ScanResult, error) {
	bundle, _, style, err := r.StyleOfBundle(req.Ticket)
	if err != nil {
		return ScanResult{}, err
	}
	op, ok := style.Operation(req.OpCode)
	if !ok {
		return ScanResult{}, fmt.Errorf("operation %q is not in style %s's bill, so there is no coupon for it on ticket %s and no rate to pay it at; check the operation code against the rate sheet", normaliseCode(req.OpCode), style.Code, bundle.Ticket)
	}
	if err := op.Rate.Validate(); err != nil {
		return ScanResult{}, fmt.Errorf("operation %s of style %s cannot be scanned: %w", op.Code, style.Code, err)
	}
	operator, ok := r.Operator(req.Operator)
	if !ok {
		return ScanResult{}, fmt.Errorf("there is no operator %q in this register; add the operator before their scans can be paid", normaliseCode(req.Operator))
	}
	if !operator.Active {
		return ScanResult{}, fmt.Errorf("operator %s (%s) is marked as not on the line; mark them active before recording their work", operator.Code, operator.Name)
	}
	pieces := req.Pieces
	if pieces == 0 {
		pieces = bundle.Pieces
	}
	if pieces < 1 || pieces > bundle.Pieces {
		return ScanResult{}, fmt.Errorf("bundle %s holds %d pieces; %d cannot be claimed against it", bundle.Ticket, bundle.Pieces, pieces)
	}
	if err := r.checkShiftDate(req.ShiftDate, now); err != nil {
		return ScanResult{}, err
	}

	line := bundle.Line
	if strings.TrimSpace(line) == "" {
		line = operator.Line
	}

	base := Entry{
		Ticket:     bundle.Ticket,
		OpCode:     op.Code,
		OpSeq:      op.Seq,
		Operator:   operator.Code,
		Line:       line,
		Pieces:     pieces,
		Rate:       op.Rate,
		ShiftDate:  req.ShiftDate,
		RecordedAt: now.UTC(),
	}

	if holder, held := r.Holder(bundle.Ticket, op.Code); held {
		record := base
		record.Blocks = holder.ID
		if holder.Operator == operator.Code {
			record.Kind = KindDuplicate
			record.Reason = fmt.Sprintf("already recorded as entry #%d; this second scan was not paid", holder.ID)
		} else {
			record.Kind = KindConflict
			other, _ := r.Operator(holder.Operator)
			record.Reason = fmt.Sprintf("entry #%d already recorded operation %s on bundle %s for operator %s (%s); this scan was not paid", holder.ID, op.Code, bundle.Ticket, holder.Operator, other.Name)
		}
		logged, err := r.append(record, now)
		if err != nil {
			return ScanResult{}, err
		}
		amount, err := holder.Rate.Amount(holder.Pieces)
		if err != nil {
			return ScanResult{}, err
		}
		outcome := OutcomeAlreadyRecorded
		message := fmt.Sprintf("Already recorded. Operation %s on bundle %s was recorded for you as entry #%d, %d pieces at %s %s a piece, %s%s. It has not been paid twice.",
			op.Code, bundle.Ticket, holder.ID, holder.Pieces, holder.Rate.PaiseString(), r.Unit.Market.MinorName(), r.Unit.Market.Symbol(), MinorString(amount))
		if record.Kind == KindConflict {
			other, _ := r.Operator(holder.Operator)
			outcome = OutcomeClaimedByAnother
			message = fmt.Sprintf("Not paid to you. Operation %s on bundle %s was already recorded as entry #%d for operator %s (%s) at %s. One bundle and operation pays one operator. If the ticket really was yours, a supervisor corrects entry #%d with a reason; it is not overwritten.",
				op.Code, bundle.Ticket, holder.ID, holder.Operator, other.Name, holder.RecordedAt.Format(time.RFC3339), holder.ID)
		}
		return ScanResult{
			Outcome:     outcome,
			Message:     message,
			Pays:        holder,
			Logged:      &logged,
			AmountMinor: amount,
			Flags:       r.BundleFlags(bundle.Ticket),
		}, nil
	}

	base.Kind = KindScan
	saved, err := r.append(base, now)
	if err != nil {
		return ScanResult{}, err
	}
	amount, err := saved.Rate.Amount(saved.Pieces)
	if err != nil {
		return ScanResult{}, err
	}
	return ScanResult{
		Outcome: OutcomeRecorded,
		Message: fmt.Sprintf("Recorded as entry #%d: %s, operation %s, %d pieces at %s %s a piece, %s%s to %s (%s).",
			saved.ID, saved.Ticket, saved.OpCode, saved.Pieces, saved.Rate.PaiseString(), r.Unit.Market.MinorName(), r.Unit.Market.Symbol(), MinorString(amount), operator.Code, operator.Name),
		Pays:        saved,
		AmountMinor: amount,
		Flags:       r.BundleFlags(bundle.Ticket),
	}, nil
}

// CorrectionRequest supersedes an entry with a different piece count.
//
// Only the piece count changes. A correction cannot move work to a different
// operator, a different bundle, a different operation or a different shift,
// and it cannot reprice it: it inherits the rate snapshot of the entry it
// supersedes, so putting a miscount right six weeks later still pays the rate
// that was in force on the day. To move work to another operator, cancel it
// here with nought pieces and a reason, then scan it to the right one.
type CorrectionRequest struct {
	Supersedes int64  `json:"supersedes"`
	Pieces     int    `json:"pieces"`
	Reason     string `json:"reason"`
}

// Correct appends a correction.
func (r *Register) Correct(req CorrectionRequest, now time.Time) (Entry, error) {
	target, ok := r.Entry(req.Supersedes)
	if !ok {
		return Entry{}, fmt.Errorf("there is no entry #%d in this register", req.Supersedes)
	}
	if !target.Kind.Pays() {
		return Entry{}, fmt.Errorf("entry #%d is a %s, which pays nothing, so there is nothing in it to correct", target.ID, target.Kind.Label())
	}
	if by, superseded := r.SupersededBy(target.ID); superseded {
		return Entry{}, fmt.Errorf("entry #%d has already been superseded by entry #%d; correct #%d instead, so the chain of corrections stays a chain and not a fork", target.ID, by.ID, by.ID)
	}
	reason := strings.TrimSpace(req.Reason)
	if len(reason) < 4 {
		return Entry{}, fmt.Errorf("a correction needs a reason an operator can read; %q is not one", req.Reason)
	}
	bundle, ok := r.Bundle(target.Ticket)
	if !ok {
		return Entry{}, fmt.Errorf("entry #%d is against ticket %s, which is not in this register", target.ID, target.Ticket)
	}
	if req.Pieces < 0 || req.Pieces > bundle.Pieces {
		return Entry{}, fmt.Errorf("bundle %s holds %d pieces; a correction to %d pieces is not possible (nought cancels the entry)", bundle.Ticket, bundle.Pieces, req.Pieces)
	}
	if req.Pieces == target.Pieces {
		return Entry{}, fmt.Errorf("entry #%d already records %d pieces; a correction that changes nothing would only add noise to the register", target.ID, target.Pieces)
	}

	correction := target
	correction.ID = 0
	correction.Kind = KindCorrection
	correction.Pieces = req.Pieces
	correction.Supersedes = target.ID
	correction.Blocks = 0
	correction.Reason = reason
	correction.RecordedAt = now.UTC()
	// ShiftDate, Rate, Operator, Ticket, OpCode, OpSeq and Line are inherited
	// from the entry being corrected and are deliberately not settable here.
	return r.append(correction, now)
}

// NotDoneRequest declares that an operation was genuinely not performed.
type NotDoneRequest struct {
	Ticket    string `json:"ticket"`
	OpCode    string `json:"opCode"`
	By        string `json:"by"`
	Reason    string `json:"reason"`
	ShiftDate Date   `json:"shiftDate"`
}

// DeclareNotDone records that an operation will not be performed on a bundle.
//
// This exists because the absence of a scan is not a statement about anything.
// A bundle with no scan against operation 40 may have had operation 40 done by
// somebody whose scan was never recorded. Only this entry says the work was
// not done, and it carries a reason and a name.
func (r *Register) DeclareNotDone(req NotDoneRequest, now time.Time) (Entry, error) {
	bundle, _, style, err := r.StyleOfBundle(req.Ticket)
	if err != nil {
		return Entry{}, err
	}
	op, ok := style.Operation(req.OpCode)
	if !ok {
		return Entry{}, fmt.Errorf("operation %q is not in style %s's bill", normaliseCode(req.OpCode), style.Code)
	}
	if holder, held := r.Holder(bundle.Ticket, op.Code); held {
		return Entry{}, fmt.Errorf("operation %s on bundle %s is already recorded as done, as entry #%d for operator %s; if that entry is wrong, correct it with a reason rather than declaring the work undone", op.Code, bundle.Ticket, holder.ID, holder.Operator)
	}
	by := normaliseCode(req.By)
	if _, ok := r.Operator(by); !ok {
		return Entry{}, fmt.Errorf("a declaration that work was not done has to be signed by somebody in the register; %q is not an operator code in it", by)
	}
	reason := strings.TrimSpace(req.Reason)
	if len(reason) < 4 {
		return Entry{}, fmt.Errorf("a declaration that an operation was not done needs a reason an operator can read; %q is not one", req.Reason)
	}
	if err := r.checkShiftDate(req.ShiftDate, now); err != nil {
		return Entry{}, err
	}
	return r.append(Entry{
		Kind:       KindNotDone,
		Ticket:     bundle.Ticket,
		OpCode:     op.Code,
		OpSeq:      op.Seq,
		Operator:   by,
		Line:       bundle.Line,
		Pieces:     0,
		Rate:       op.Rate,
		ShiftDate:  req.ShiftDate,
		RecordedAt: now.UTC(),
		Reason:     reason,
	}, now)
}

// checkShiftDate refuses a shift that has not happened. A shift date in the
// past is allowed and normal — last night's coupons get keyed in this morning —
// and how far in the past it is appears on every view, so a week-old shift
// entered today is visible rather than hidden.
func (r *Register) checkShiftDate(shift Date, now time.Time) error {
	if shift.Zero() {
		return fmt.Errorf("an entry needs the shift date it belongs to; this is a date a person asserts and is kept separate from the time the entry was recorded")
	}
	today := NewDate(now.Year(), now.Month(), now.Day())
	if shift.After(today) {
		return fmt.Errorf("shift date %s is in the future; work cannot be recorded before the shift it was done on", shift)
	}
	return nil
}

// append is the only way an entry gets into the register.
func (r *Register) append(e Entry, now time.Time) (Entry, error) {
	if e.Kind == "" {
		return Entry{}, fmt.Errorf("an entry needs a kind")
	}
	if r.NextID < 1 {
		r.NextID = 1
	}
	// The register is append-only, so its recording times have to run
	// forwards. A clock that has gone backwards — a machine whose time was
	// just corrected — is reported rather than written into the register,
	// because an entry recorded before the one above it in the file is
	// exactly what a back-dated entry would look like.
	if n := len(r.Entries); n > 0 {
		last := r.Entries[n-1].RecordedAt
		if !last.IsZero() && e.RecordedAt.Before(last) {
			return Entry{}, fmt.Errorf("this machine's clock reads %s, which is before entry #%d was recorded at %s; nothing can be appended to an append-only register until the clock is put right",
				e.RecordedAt.Format(time.RFC3339), r.Entries[n-1].ID, last.Format(time.RFC3339))
		}
	}
	e.ID = r.NextID
	r.NextID++
	r.Entries = append(r.Entries, e)
	return e, nil
}

// ---------- reading the register back ----------

// Entry finds one entry by ID.
func (r *Register) Entry(id int64) (Entry, bool) {
	for _, e := range r.Entries {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}

// SupersededBy reports the correction that replaced an entry, if any.
func (r *Register) SupersededBy(id int64) (Entry, bool) {
	for _, e := range r.Entries {
		if e.Kind == KindCorrection && e.Supersedes == id {
			return e, true
		}
	}
	return Entry{}, false
}

// Live is the set of entries that currently stand and pay, sorted by ID.
//
// This is the replay, and it is the one place in the tool that decides what is
// owed. Two properties are deliberate and are tested:
//
//   - It pays only kinds that pay. A double scan, a conflict and a declaration
//     that work was not done are in the register and are not in this set.
//   - It does not depend on the ORDER the entries sit in. A correction is
//     recognised by the supersession relation, not by its position, so a
//     correction that arrives before the entry it supersedes — a file merged
//     by hand, two shifts keyed in out of order — produces exactly the same
//     figures. A sibling tool in this catalog shipped the opposite and had to
//     be fixed; ledger_test.go reverses and rotates the entries and asserts
//     the figures are identical.
func (r *Register) Live() []Entry {
	superseded := make(map[int64]bool, len(r.Entries))
	for _, e := range r.Entries {
		if e.Kind == KindCorrection && e.Supersedes > 0 {
			superseded[e.Supersedes] = true
		}
	}
	out := make([]Entry, 0, len(r.Entries))
	for _, e := range r.Entries {
		if !e.Kind.Pays() || superseded[e.ID] {
			continue
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Holder is the live entry that holds a bundle and operation, if one does.
// This is what makes a second scan a duplicate rather than a second payment.
func (r *Register) Holder(ticket, opCode string) (Entry, bool) {
	ticket, opCode = normaliseCode(ticket), normaliseCode(opCode)
	for _, e := range r.Live() {
		if e.Ticket == ticket && e.OpCode == opCode {
			return e, true
		}
	}
	return Entry{}, false
}

// NotDoneDeclaration is the latest standing declaration that an operation was
// not performed on a bundle, if there is one and no live scan overrides it.
//
// A scan always wins: if the work turns out to have been done after all and
// somebody scans it, the declaration stops applying. The declaration is not
// deleted — nothing here is — it is simply no longer the answer.
func (r *Register) NotDoneDeclaration(ticket, opCode string) (Entry, bool) {
	ticket, opCode = normaliseCode(ticket), normaliseCode(opCode)
	if _, held := r.Holder(ticket, opCode); held {
		return Entry{}, false
	}
	var found Entry
	ok := false
	for _, e := range r.Entries {
		if e.Kind == KindNotDone && e.Ticket == ticket && e.OpCode == opCode && e.ID > found.ID {
			found, ok = e, true
		}
	}
	return found, ok
}

// EntriesFor is every entry against a bundle, newest last, for the audit trail
// an operator is entitled to see.
func (r *Register) EntriesFor(ticket string) []Entry {
	ticket = normaliseCode(ticket)
	out := []Entry{}
	for _, e := range r.Entries {
		if e.Ticket == ticket {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Problem is something wrong with the register itself, as opposed to something
// wrong on the sewing floor.
type Problem struct {
	EntryID int64  `json:"entryId"`
	What    string `json:"what"`
	Detail  string `json:"detail"`
}

// Verify re-reads the register looking for damage a hand-edited file could
// have done. Every append this package performs makes these impossible, so
// anything Verify reports came from outside it.
//
// It is here because the dangerous failure is the quiet one: a correction
// pointing at an entry that is no longer in the file would otherwise simply
// pay twice, and a forked correction chain would put two operators on the same
// coupon, both silently.
func (r *Register) Verify() []Problem {
	out := []Problem{}
	byID := make(map[int64]Entry, len(r.Entries))
	for _, e := range r.Entries {
		if _, clash := byID[e.ID]; clash {
			out = append(out, Problem{EntryID: e.ID, What: "duplicate entry id",
				Detail: fmt.Sprintf("entry id %d appears more than once, so a correction pointing at it cannot be read", e.ID)})
		}
		byID[e.ID] = e
	}
	supersedes := map[int64][]int64{}
	for _, e := range r.Entries {
		if e.Kind != KindCorrection {
			if e.Supersedes != 0 {
				out = append(out, Problem{EntryID: e.ID, What: "supersedes on a non-correction",
					Detail: fmt.Sprintf("entry #%d is a %s and claims to supersede #%d; only a correction may", e.ID, e.Kind, e.Supersedes)})
			}
			continue
		}
		if e.Supersedes == 0 {
			out = append(out, Problem{EntryID: e.ID, What: "correction supersedes nothing",
				Detail: fmt.Sprintf("entry #%d is a correction with no entry to correct", e.ID)})
			continue
		}
		if _, ok := byID[e.Supersedes]; !ok {
			out = append(out, Problem{EntryID: e.ID, What: "correction points at a missing entry",
				Detail: fmt.Sprintf("entry #%d corrects #%d, which is not in this register; #%d may have been removed by hand", e.ID, e.Supersedes, e.Supersedes)})
		}
		supersedes[e.Supersedes] = append(supersedes[e.Supersedes], e.ID)
	}
	for target, corrections := range supersedes {
		if len(corrections) > 1 {
			sort.Slice(corrections, func(i, j int) bool { return corrections[i] < corrections[j] })
			out = append(out, Problem{EntryID: target, What: "forked correction chain",
				Detail: fmt.Sprintf("entry #%d is superseded by more than one correction (%v); the register cannot say which figure stands", target, corrections)})
		}
	}
	for _, e := range r.Entries {
		if e.Kind.Pays() && !e.Rate.Set() {
			out = append(out, Problem{EntryID: e.ID, What: "paying entry with no rate",
				Detail: fmt.Sprintf("entry #%d pays but carries no rate snapshot, so what it is worth cannot be worked out", e.ID)})
		}
		if _, ok := r.Bundle(e.Ticket); !ok {
			out = append(out, Problem{EntryID: e.ID, What: "entry against a missing bundle",
				Detail: fmt.Sprintf("entry #%d is against ticket %s, which is not in this register", e.ID, e.Ticket)})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].EntryID < out[j].EntryID })
	return out
}
