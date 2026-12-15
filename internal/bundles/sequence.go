package bundles

import (
	"fmt"
	"sort"
)

// Flag kinds. An operation bill is an order, and a bundle that has been
// scanned at step 5 while step 3 was never recorded is telling you one of two
// things: either the step was skipped, or the scan was missed. Both matter and
// neither is noise. A skipped step is a garment that will come back from
// finishing; a missed scan is an operator who did the work and will not be
// paid for it.
//
// So a gap is never swallowed. It is reported with the bundle and the step,
// and it stays reported until somebody either records the scan or declares the
// operation not done, with a reason. The tool does not guess which it was.
const (
	FlagGap              = "gap-in-sequence"
	FlagRepeatedScan     = "repeated-scan"
	FlagFinishedWithGap  = "finished-with-gap"
	FlagRecordedLate     = "recorded-after-the-shift"
	FlagUnreadableBundle = "bundle-cannot-be-read"
	FlagNotInBill        = "operation-not-in-bill"
)

// Flag is one thing worth somebody's attention, with the rule it came from.
//
// Rule is not decoration. A flag that does not say what it is a breach of is a
// bare verdict, and a bare verdict is something an operator cannot argue with
// and a supervisor cannot act on.
type Flag struct {
	Ticket string `json:"ticket"`
	Kind   string `json:"kind"`
	OpSeq  int    `json:"opSeq"`
	OpCode string `json:"opCode"`
	Detail string `json:"detail"`
	Rule   string `json:"rule"`
}

// BundleFlags is every sequence problem one bundle currently has.
//
// An empty result means this bundle raised no flag — it does NOT mean the
// bundle is complete or that everything on it has been paid. The work-in-
// progress view is what says how far a bundle has got; this says only whether
// what has been recorded is internally consistent.
func (r *Register) BundleFlags(ticket string) []Flag {
	ticket = normaliseCode(ticket)
	bundle, lot, style, err := r.StyleOfBundle(ticket)
	if err != nil {
		// A bundle that cannot be resolved is reported as a flag rather than
		// as an empty list. An empty list here would read as "nothing wrong".
		return []Flag{{
			Ticket: ticket,
			Kind:   FlagUnreadableBundle,
			Detail: err.Error(),
			Rule:   "every entry has to resolve to a bundle, a cut lot and a style with an operation bill; one that does not cannot be checked at all",
		}}
	}
	_ = lot

	live := map[string]Entry{}
	highestSeq, highestOp := 0, ""
	for _, e := range r.Live() {
		if e.Ticket != ticket {
			continue
		}
		live[e.OpCode] = e
		if e.OpSeq > highestSeq {
			highestSeq, highestOp = e.OpSeq, e.OpCode
		}
	}

	out := []Flag{}

	// Steps below the furthest one recorded that have neither a scan nor a
	// declaration that they were not done.
	for _, op := range style.Operations {
		if op.Seq >= highestSeq {
			continue
		}
		if _, scanned := live[op.Code]; scanned {
			continue
		}
		if declared, ok := r.NotDoneDeclaration(ticket, op.Code); ok {
			_ = declared
			continue
		}
		out = append(out, Flag{
			Ticket: ticket,
			Kind:   FlagGap,
			OpSeq:  op.Seq,
			OpCode: op.Code,
			Detail: fmt.Sprintf("operation %s (%s) is at sequence %d in style %s's bill and has no recorded scan, while sequence %d (%s) on the same bundle does. Either the step was skipped, or the scan was missed and somebody has not been paid for it.", op.Code, op.Name, op.Seq, style.Code, highestSeq, highestOp),
			Rule:   fmt.Sprintf("style %s's operation bill puts %s at sequence %d, before sequence %d", style.Code, op.Code, op.Seq, highestSeq),
		})
	}

	// Steps somebody tried to claim twice. The second claim was refused and
	// recorded; it is shown here because a bundle scanned repeatedly is worth
	// looking at even when nothing was paid twice.
	attempts := map[string][]Entry{}
	for _, e := range r.Entries {
		if e.Ticket != ticket {
			continue
		}
		if e.Kind == KindDuplicate || e.Kind == KindConflict {
			attempts[e.OpCode] = append(attempts[e.OpCode], e)
		}
	}
	codes := make([]string, 0, len(attempts))
	for code := range attempts {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		list := attempts[code]
		op, _ := style.Operation(code)
		holder := int64(0)
		if h, ok := r.Holder(ticket, code); ok {
			holder = h.ID
		}
		out = append(out, Flag{
			Ticket: ticket,
			Kind:   FlagRepeatedScan,
			OpSeq:  op.Seq,
			OpCode: code,
			Detail: fmt.Sprintf("operation %s on this bundle was scanned %d more time(s) after entry #%d had already recorded it. None of the later scans was paid. %s", code, len(list), holder, list[len(list)-1].Reason),
			Rule:   "one bundle and one operation pays one operator once; every later scan of the same pair is recorded and not paid",
		})
	}

	// A bundle that has reached the last step of its bill while earlier steps
	// are still missing. This is the one that has to be settled before the
	// shift is paid, because once the garment has gone to finishing nobody
	// can go back and look at it.
	if last, ok := style.Last(); ok {
		if _, done := live[last.Code]; done {
			gaps := 0
			for _, f := range out {
				if f.Kind == FlagGap {
					gaps++
				}
			}
			if gaps > 0 {
				out = append(out, Flag{
					Ticket: ticket,
					Kind:   FlagFinishedWithGap,
					OpSeq:  last.Seq,
					OpCode: last.Code,
					Detail: fmt.Sprintf("bundle %s has been scanned at the last operation in style %s's bill (%s, sequence %d) with %d earlier operation(s) still unrecorded. The bundle has left the line; settle the gaps now or the work behind them is lost.", ticket, style.Code, last.Code, last.Seq, gaps),
					Rule:   fmt.Sprintf("%s is the last of %d operations in style %s's bill", last.Code, len(style.Operations), style.Code),
				})
			}
		}
	}

	// Entries keyed in well after the shift they are asserted for. Not wrong,
	// and not hidden either.
	for _, e := range r.Live() {
		if e.Ticket != ticket {
			continue
		}
		if late := e.LateBy(Date{}); late > 1 {
			out = append(out, Flag{
				Ticket: ticket,
				Kind:   FlagRecordedLate,
				OpSeq:  e.OpSeq,
				OpCode: e.OpCode,
				Detail: fmt.Sprintf("entry #%d asserts shift date %s and was recorded %d days later, on %s.", e.ID, e.ShiftDate, late, e.RecordedAt.Format(ISO)),
				Rule:   "the recording time comes from this machine's clock and the shift date is asserted by a person; a gap of more than a day between them is shown",
			})
		}
	}

	// Entries against operations the style's bill no longer has. PutStyle
	// refuses to drop a priced operation that has entries, so this can only
	// come from a hand-edited file — which is exactly when it needs saying.
	for _, e := range r.Live() {
		if e.Ticket != ticket {
			continue
		}
		if _, ok := style.Operation(e.OpCode); !ok {
			out = append(out, Flag{
				Ticket: ticket,
				Kind:   FlagNotInBill,
				OpSeq:  e.OpSeq,
				OpCode: e.OpCode,
				Detail: fmt.Sprintf("entry #%d records operation %s, which is not in style %s's bill. The entry still pays at the rate it snapshotted; the bill cannot explain where it belongs in the sequence.", e.ID, e.OpCode, style.Code),
				Rule:   fmt.Sprintf("every entry has to name an operation in the bill of the style its bundle was cut as; style %s's bill holds %d operations", style.Code, len(style.Operations)),
			})
		}
	}

	_ = bundle
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].OpSeq != out[j].OpSeq {
			return out[i].OpSeq < out[j].OpSeq
		}
		return out[i].Kind < out[j].Kind
	})
	return out
}

// MissedScan is one bundle-and-operation that the sequence says should have
// been recorded and was not.
type MissedScan struct {
	Ticket   string `json:"ticket"`
	Lot      string `json:"lot"`
	Size     string `json:"size"`
	Style    string `json:"style"`
	Line     string `json:"line"`
	Pieces   int    `json:"pieces"`
	OpSeq    int    `json:"opSeq"`
	OpCode   string `json:"opCode"`
	OpName   string `json:"opName"`
	RateText string `json:"rateText"`
	// WouldPayMinor is what this missed scan would be worth at the rate on
	// today's bill, if it turns out to be a missed scan rather than a skipped
	// step. It is an estimate of what is at stake and is labelled as one: it
	// is not owed to anybody until an operator is named and a scan recorded.
	WouldPayMinor int64  `json:"wouldPayMinor"`
	Finished      bool   `json:"finished"`
	Rule          string `json:"rule"`
}

// Reconciliation is the shift-end answer to "did we lose any work today?".
type Reconciliation struct {
	Bundles         int          `json:"bundles"`
	BundlesWithGaps int          `json:"bundlesWithGaps"`
	Rows            []MissedScan `json:"rows"`
	Unreadable      []Flag       `json:"unreadable"`
	AtRiskMinor     int64        `json:"atRiskMinor"`
	Note            string       `json:"note"`
}

// Reconcile lists every bundle that has skipped an operation, so a gap is
// closed on purpose rather than lost.
//
// The two ways to close one are both deliberate: record the scan against the
// operator who did the work, or declare the operation not done with a reason.
// There is no third way and the tool will not pick for you, because the two
// are opposite claims about whether a person worked.
func (r *Register) Reconcile(filter Filter) Reconciliation {
	out := Reconciliation{Rows: []MissedScan{}, Unreadable: []Flag{}}
	out.Note = "Each row is an operation the sequence says should have been recorded and was not. It is NOT a finding that the work was not done, and it is NOT a finding that it was: an unrecorded operation is unknown. Close each row by recording the scan against the operator who did the work, or by declaring the operation not done with a reason."

	for _, bundle := range r.Bundles {
		if !filter.matchBundle(r, bundle) {
			continue
		}
		out.Bundles++
		_, _, style, err := r.StyleOfBundle(bundle.Ticket)
		if err != nil {
			out.Unreadable = append(out.Unreadable, Flag{
				Ticket: bundle.Ticket, Kind: FlagUnreadableBundle, Detail: err.Error(),
				Rule: "a bundle whose style cannot be resolved cannot be reconciled at all, and is listed here rather than counted as clean",
			})
			continue
		}
		flags := r.BundleFlags(bundle.Ticket)
		finished := false
		if last, ok := style.Last(); ok {
			if _, held := r.Holder(bundle.Ticket, last.Code); held {
				finished = true
			}
		}
		gaps := 0
		for _, f := range flags {
			if f.Kind != FlagGap {
				continue
			}
			gaps++
			op, _ := style.Operation(f.OpCode)
			amount, _ := op.Rate.Amount(bundle.Pieces)
			out.Rows = append(out.Rows, MissedScan{
				Ticket:        bundle.Ticket,
				Lot:           bundle.Lot,
				Size:          bundle.Size,
				Style:         style.Code,
				Line:          bundle.Line,
				Pieces:        bundle.Pieces,
				OpSeq:         f.OpSeq,
				OpCode:        f.OpCode,
				OpName:        op.Name,
				RateText:      op.Rate.PaiseString(),
				WouldPayMinor: amount,
				Finished:      finished,
				Rule:          f.Rule,
			})
			out.AtRiskMinor += amount
		}
		if gaps > 0 {
			out.BundlesWithGaps++
		}
	}
	sort.SliceStable(out.Rows, func(i, j int) bool {
		if out.Rows[i].Finished != out.Rows[j].Finished {
			return out.Rows[i].Finished // finished bundles first: they cannot be looked at again
		}
		if out.Rows[i].Ticket != out.Rows[j].Ticket {
			return out.Rows[i].Ticket < out.Rows[j].Ticket
		}
		return out.Rows[i].OpSeq < out.Rows[j].OpSeq
	})
	return out
}
