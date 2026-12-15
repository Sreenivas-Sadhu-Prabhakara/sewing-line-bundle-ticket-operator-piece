package bundles

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Filter narrows a view. An empty field means "do not filter on this", which
// is why the filter is a struct of strings rather than a set of booleans: the
// interface can leave a box blank and get everything.
type Filter struct {
	Line  string `json:"line"`
	Lot   string `json:"lot"`
	Style string `json:"style"`
}

func (f Filter) matchBundle(r *Register, b Bundle) bool {
	if f.Line != "" && !strings.EqualFold(strings.TrimSpace(b.Line), strings.TrimSpace(f.Line)) {
		return false
	}
	if f.Lot != "" && b.Lot != normaliseCode(f.Lot) {
		return false
	}
	if f.Style != "" {
		lot, ok := r.Lot(b.Lot)
		if !ok || lot.Style != normaliseCode(f.Style) {
			return false
		}
	}
	return true
}

// ---------- work in progress ----------

// Three states, kept apart everywhere in this tool, because on a payout sheet
// two of them are opposite claims about whether a person worked:
//
//   - RECORDED: a scan stands for this bundle and operation. Somebody did it
//     and somebody is being paid for it.
//   - DECLARED NOT DONE: somebody signed a declaration, with a reason, that
//     the operation was not performed. This is the only thing in the tool that
//     means no work was done.
//   - NOT RECORDED: there is no entry at all. This means NOTHING is known. The
//     work may have been done by somebody whose scan was missed. It is never
//     counted as "not done", never shown as nought, and never left out of a
//     total that would then read as complete.
const (
	StateRecorded = "recorded"
	StateNotDone  = "declared-not-done"
	StateUnknown  = "not-recorded"
)

// OperationWIP is one step of one style across the bundles in view.
type OperationWIP struct {
	Seq      int    `json:"seq"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	RateText string `json:"rateText"`

	BundlesRecorded int `json:"bundlesRecorded"`
	PiecesRecorded  int `json:"piecesRecorded"`

	// Not recorded: unknown, not zero, not "no work done".
	BundlesNotRecorded int `json:"bundlesNotRecorded"`
	PiecesNotRecorded  int `json:"piecesNotRecorded"`

	BundlesNotDone int `json:"bundlesNotDone"`
	PiecesNotDone  int `json:"piecesNotDone"`

	EarnedMinor int64 `json:"earnedMinor"`
}

// StyleWIP groups the steps of one style, because two styles on one line have
// different bills and adding their operations together would be meaningless.
type StyleWIP struct {
	Style      string         `json:"style"`
	Name       string         `json:"name"`
	Bundles    int            `json:"bundles"`
	Pieces     int            `json:"pieces"`
	Operations []OperationWIP `json:"operations"`
}

// WIP is work in progress by operation and line.
type WIP struct {
	Filter     Filter     `json:"filter"`
	Bundles    int        `json:"bundles"`
	Pieces     int        `json:"pieces"`
	Styles     []StyleWIP `json:"styles"`
	Unreadable []Flag     `json:"unreadable"`
	Note       string     `json:"note"`
	AsOf       time.Time  `json:"asOf"`
}

// WorkInProgress counts, for every operation of every style in view, how many
// bundles and pieces have a scan standing against them, how many have a signed
// declaration that the operation was not performed, and how many have neither.
//
// The third figure is the one most tools get wrong. It is reported as its own
// column, with its own words, and it is never folded into either of the other
// two.
func (r *Register) WorkInProgress(filter Filter, now time.Time) WIP {
	out := WIP{Filter: filter, Styles: []StyleWIP{}, Unreadable: []Flag{}, AsOf: now.UTC()}
	out.Note = "\"Not recorded\" means no entry exists for that bundle and operation. It is not a count of work that was not done — it may be work nobody scanned. Only the \"declared not done\" column says work was not performed, and every figure in it is signed with a reason."

	type key struct{ style string }
	grouped := map[key][]Bundle{}
	order := []string{}
	for _, bundle := range r.Bundles {
		if !filter.matchBundle(r, bundle) {
			continue
		}
		_, _, style, err := r.StyleOfBundle(bundle.Ticket)
		if err != nil {
			out.Unreadable = append(out.Unreadable, Flag{
				Ticket: bundle.Ticket, Kind: FlagUnreadableBundle, Detail: err.Error(),
				Rule: "a bundle whose style cannot be resolved is listed here rather than counted as having nothing outstanding",
			})
			continue
		}
		k := key{style.Code}
		if _, seen := grouped[k]; !seen {
			order = append(order, style.Code)
		}
		grouped[k] = append(grouped[k], bundle)
		out.Bundles++
		out.Pieces += bundle.Pieces
	}
	sort.Strings(order)

	for _, code := range order {
		style, _ := r.Style(code)
		group := grouped[key{code}]
		sw := StyleWIP{Style: style.Code, Name: style.Name, Operations: []OperationWIP{}}
		for _, bundle := range group {
			sw.Bundles++
			sw.Pieces += bundle.Pieces
		}
		for _, op := range style.Operations {
			row := OperationWIP{Seq: op.Seq, Code: op.Code, Name: op.Name, RateText: op.Rate.PaiseString()}
			for _, bundle := range group {
				switch state, entry := r.OperationState(bundle.Ticket, op.Code); state {
				case StateRecorded:
					row.BundlesRecorded++
					row.PiecesRecorded += entry.Pieces
					amount, err := entry.Rate.Amount(entry.Pieces)
					if err == nil {
						row.EarnedMinor += amount
					}
				case StateNotDone:
					row.BundlesNotDone++
					row.PiecesNotDone += bundle.Pieces
				default:
					row.BundlesNotRecorded++
					row.PiecesNotRecorded += bundle.Pieces
				}
			}
			sw.Operations = append(sw.Operations, row)
		}
		out.Styles = append(out.Styles, sw)
	}
	return out
}

// OperationState is the one place that decides which of the three states a
// bundle and operation is in. Every view asks this function rather than
// working it out again.
func (r *Register) OperationState(ticket, opCode string) (string, Entry) {
	if entry, held := r.Holder(ticket, opCode); held {
		return StateRecorded, entry
	}
	if entry, declared := r.NotDoneDeclaration(ticket, opCode); declared {
		return StateNotDone, entry
	}
	return StateUnknown, Entry{}
}

// ---------- the payout sheet ----------

// How an operator appears on a payout sheet. The second is not a nought.
const (
	PayoutRecorded        = "recorded"
	PayoutNoScansRecorded = "no-scans-recorded"
)

// PayoutLine is one coupon as it appears on the sheet an operator checks.
//
// Every field here exists so that a person holding their own torn coupons can
// follow the arithmetic: which bundle, which operation, how many pieces, what
// rate, which rate sheet that rate came off, and what the multiplication came
// to. A payout sheet that shows only a total is a payout sheet that cannot
// settle an argument, and settling the argument is the whole point.
type PayoutLine struct {
	EntryID     int64     `json:"entryId"`
	Kind        Kind      `json:"kind"`
	KindLabel   string    `json:"kindLabel"`
	Ticket      string    `json:"ticket"`
	Lot         string    `json:"lot"`
	Size        string    `json:"size"`
	Style       string    `json:"style"`
	Line        string    `json:"line"`
	OpSeq       int       `json:"opSeq"`
	OpCode      string    `json:"opCode"`
	OpName      string    `json:"opName"`
	Pieces      int       `json:"pieces"`
	RateText    string    `json:"rateText"`
	RateFrom    Date      `json:"rateFrom"`
	RateNote    string    `json:"rateNote"`
	AmountMinor int64     `json:"amountMinor"`
	Supersedes  int64     `json:"supersedes,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	ShiftDate   Date      `json:"shiftDate"`
	RecordedAt  time.Time `json:"recordedAt"`
	LateDays    int       `json:"lateDays"`
}

// OperatorPayout is one operator's share of a shift.
type OperatorPayout struct {
	Code       string       `json:"code"`
	Name       string       `json:"name"`
	Line       string       `json:"line"`
	Status     string       `json:"status"`
	Lines      []PayoutLine `json:"lines"`
	Pieces     int          `json:"pieces"`
	TotalMinor int64        `json:"totalMinor"`
	// Refused are this operator's scans that were not paid — double scans and
	// bundles another operator already held. They are on the sheet, at nought,
	// because an operator who tore a coupon and was not paid for it is
	// entitled to see why rather than to find the line simply missing.
	Refused []PayoutLine `json:"refused"`
	Note    string       `json:"note"`
}

// PayoutSheet is a shift's pay, derived by replaying the register.
type PayoutSheet struct {
	Unit      Unit   `json:"unit"`
	ShiftDate Date   `json:"shiftDate"`
	Filter    Filter `json:"filter"`
	Symbol    string `json:"symbol"`
	MinorName string `json:"minorName"`
	Rounding  string `json:"rounding"`

	Operators []OperatorPayout `json:"operators"`
	// NoScansRecorded is every operator on the roster for this line who has
	// no entry at all for this shift. They are NOT in Operators with a total
	// of nought, because nought earned and nothing recorded are different
	// claims and only one of them is safe to pay.
	NoScansRecorded []OperatorPayout `json:"noScansRecorded"`

	Lines      int   `json:"lines"`
	Pieces     int   `json:"pieces"`
	TotalMinor int64 `json:"totalMinor"`
	// Reconciles is the arithmetic check the sheet does on itself: the total
	// is the sum of the line amounts, and the sum of the operator totals is
	// the same figure. False means the sheet must not be paid.
	Reconciles  bool      `json:"reconciles"`
	OpenGaps    int       `json:"openGaps"`
	Problems    []Problem `json:"problems"`
	Note        string    `json:"note"`
	GeneratedAt time.Time `json:"generatedAt"`
}

// Payout builds the sheet for one shift date.
//
// It is derived every time from the entries. No total is stored anywhere in
// the data file, so there is no stored total that can disagree with the
// entries it came from.
func (r *Register) Payout(shift Date, filter Filter, now time.Time) (PayoutSheet, error) {
	if shift.Zero() {
		return PayoutSheet{}, fmt.Errorf("a payout sheet needs the shift date it covers")
	}
	sheet := PayoutSheet{
		Unit:            r.Unit,
		ShiftDate:       shift,
		Filter:          filter,
		Symbol:          r.Unit.Market.Symbol(),
		MinorName:       r.Unit.Market.MinorName(),
		Rounding:        RoundingRule,
		Operators:       []OperatorPayout{},
		NoScansRecorded: []OperatorPayout{},
		Problems:        r.Verify(),
		GeneratedAt:     now.UTC(),
	}
	sheet.Note = "Check your own line. Every row shows the bundle, the operation, the pieces, the rate it was paid at and the date that rate took effect. Pieces times rate, rounded " + RoundingRule + ", is the amount. The total is the sum of the rows above it and nothing else."

	byOperator := map[string]*OperatorPayout{}
	ensure := func(code string) *OperatorPayout {
		if existing, ok := byOperator[code]; ok {
			return existing
		}
		operator, known := r.Operator(code)
		name := operator.Name
		if !known {
			name = "not in the operator register"
		}
		row := &OperatorPayout{
			Code:    code,
			Name:    name,
			Line:    operator.Line,
			Status:  PayoutRecorded,
			Lines:   []PayoutLine{},
			Refused: []PayoutLine{},
		}
		byOperator[code] = row
		return row
	}

	for _, entry := range r.Entries {
		if !entry.ShiftDate.Equal(shift) {
			continue
		}
		bundle, ok := r.Bundle(entry.Ticket)
		if !ok {
			continue // Verify has already reported this entry; it is not paid.
		}
		if !filter.matchBundle(r, bundle) {
			continue
		}
		if entry.Kind == KindNotDone {
			continue
		}
		line, err := r.payoutLine(entry)
		if err != nil {
			return PayoutSheet{}, err
		}
		row := ensure(entry.Operator)
		switch {
		case entry.Kind.Pays() && r.isLive(entry.ID):
			row.Lines = append(row.Lines, line)
			row.Pieces += line.Pieces
			row.TotalMinor += line.AmountMinor
			sheet.Lines++
			sheet.Pieces += line.Pieces
			sheet.TotalMinor += line.AmountMinor
		case entry.Kind.Pays():
			// Superseded by a correction: shown as refused at nought so the
			// operator can see the figure that was replaced and why.
			line.AmountMinor = 0
			if by, ok := r.SupersededBy(entry.ID); ok {
				line.Reason = fmt.Sprintf("superseded by entry #%d: %s", by.ID, by.Reason)
			}
			row.Refused = append(row.Refused, line)
		default:
			line.AmountMinor = 0
			row.Refused = append(row.Refused, line)
		}
	}

	// Operators on the roster for this line with nothing recorded at all.
	for _, operator := range r.Operators {
		if _, seen := byOperator[operator.Code]; seen {
			continue
		}
		if !operator.Active {
			continue
		}
		if filter.Line != "" && !strings.EqualFold(strings.TrimSpace(operator.Line), strings.TrimSpace(filter.Line)) {
			continue
		}
		sheet.NoScansRecorded = append(sheet.NoScansRecorded, OperatorPayout{
			Code:    operator.Code,
			Name:    operator.Name,
			Line:    operator.Line,
			Status:  PayoutNoScansRecorded,
			Lines:   []PayoutLine{},
			Refused: []PayoutLine{},
			Note:    "No entry of any kind was recorded for this operator on this shift. That is not a finding that they did no work and it is not an amount of nought: it is an absence of information. Find out which bundles they worked and record the scans, or record that they were not on the line, before this sheet is paid.",
		})
	}
	sort.SliceStable(sheet.NoScansRecorded, func(i, j int) bool { return sheet.NoScansRecorded[i].Code < sheet.NoScansRecorded[j].Code })

	codes := make([]string, 0, len(byOperator))
	for code := range byOperator {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	checksum := int64(0)
	for _, code := range codes {
		row := byOperator[code]
		sort.SliceStable(row.Lines, func(i, j int) bool { return row.Lines[i].EntryID < row.Lines[j].EntryID })
		sort.SliceStable(row.Refused, func(i, j int) bool { return row.Refused[i].EntryID < row.Refused[j].EntryID })
		if len(row.Lines) == 0 {
			row.Status = PayoutNoScansRecorded
			row.Note = "This operator has entries on this shift but none of them was paid: every scan was a double scan, a bundle another operator already held, or an entry since superseded. Each refused row below says which. This is not a finding that they did no work."
		}
		checksum += row.TotalMinor
		sheet.Operators = append(sheet.Operators, *row)
	}

	// The sheet checks its own arithmetic two ways before it says it balances:
	// the total against the sum of every line on it, and the total against the
	// sum of the operator sub-totals.
	lineSum := int64(0)
	lineCount := 0
	for _, row := range sheet.Operators {
		for _, line := range row.Lines {
			lineSum += line.AmountMinor
			lineCount++
		}
	}
	sheet.Reconciles = lineSum == sheet.TotalMinor && checksum == sheet.TotalMinor && lineCount == sheet.Lines

	reconciliation := r.Reconcile(filter)
	sheet.OpenGaps = len(reconciliation.Rows)
	return sheet, nil
}

func (r *Register) isLive(id int64) bool {
	_, superseded := r.SupersededBy(id)
	return !superseded
}

func (r *Register) payoutLine(entry Entry) (PayoutLine, error) {
	bundle, lot, style, err := r.StyleOfBundle(entry.Ticket)
	if err != nil {
		return PayoutLine{}, err
	}
	opName := ""
	if op, ok := style.Operation(entry.OpCode); ok {
		opName = op.Name
	} else {
		opName = "not in the current operation bill"
	}
	amount := int64(0)
	if entry.Kind.Pays() {
		amount, err = entry.Rate.Amount(entry.Pieces)
		if err != nil {
			return PayoutLine{}, fmt.Errorf("entry #%d cannot be priced: %w", entry.ID, err)
		}
	}
	return PayoutLine{
		EntryID:     entry.ID,
		Kind:        entry.Kind,
		KindLabel:   entry.Kind.Label(),
		Ticket:      entry.Ticket,
		Lot:         bundle.Lot,
		Size:        bundle.Size,
		Style:       lot.Style,
		Line:        entry.Line,
		OpSeq:       entry.OpSeq,
		OpCode:      entry.OpCode,
		OpName:      opName,
		Pieces:      entry.Pieces,
		RateText:    entry.Rate.PaiseString(),
		RateFrom:    entry.Rate.From,
		RateNote:    entry.Rate.Note,
		AmountMinor: amount,
		Supersedes:  entry.Supersedes,
		Reason:      entry.Reason,
		ShiftDate:   entry.ShiftDate,
		RecordedAt:  entry.RecordedAt,
		LateDays:    entry.LateBy(Date{}),
	}, nil
}

// Shifts is every shift date that has an entry against it, newest first, so
// the interface can offer the ones that exist rather than a blank date box.
func (r *Register) Shifts() []Date {
	seen := map[Date]bool{}
	for _, e := range r.Entries {
		if !e.ShiftDate.Zero() {
			seen[e.ShiftDate] = true
		}
	}
	out := make([]Date, 0, len(seen))
	for d := range seen {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].After(out[j]) })
	return out
}

// OperatorEarnings is one operator's total across every shift, derived the same
// way as the sheet, for the question "what have I earned this week?".
func (r *Register) OperatorEarnings(code string, from, to Date) (int64, int, int, error) {
	code = normaliseCode(code)
	if _, ok := r.Operator(code); !ok {
		return 0, 0, 0, fmt.Errorf("there is no operator %q in this register", code)
	}
	total, pieces, lines := int64(0), 0, 0
	for _, e := range r.Live() {
		if e.Operator != code {
			continue
		}
		if !from.Zero() && e.ShiftDate.Before(from) {
			continue
		}
		if !to.Zero() && e.ShiftDate.After(to) {
			continue
		}
		amount, err := e.Rate.Amount(e.Pieces)
		if err != nil {
			return 0, 0, 0, fmt.Errorf("entry #%d cannot be priced: %w", e.ID, err)
		}
		total += amount
		pieces += e.Pieces
		lines++
	}
	return total, pieces, lines, nil
}
