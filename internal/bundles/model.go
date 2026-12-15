package bundles

import (
	"fmt"
	"sort"
	"strings"
)

// Market is which of the two countries the unit is in. It settles the currency
// and nothing else: the bundle system, the coupon, the piece rate and the
// disputes are the same in Tiruppur and in Cavite.
type Market string

const (
	India       Market = "IN"
	Philippines Market = "PH"
)

// Label, Symbol and MinorName describe a market for the interface.
func (m Market) Label() string {
	switch m {
	case India:
		return "India"
	case Philippines:
		return "Philippines"
	}
	return string(m)
}

func (m Market) Symbol() string {
	switch m {
	case India:
		return "₹"
	case Philippines:
		return "₱"
	}
	return ""
}

func (m Market) MinorName() string {
	switch m {
	case India:
		return "paise"
	case Philippines:
		return "centavos"
	}
	return "minor units"
}

// AllMarkets is the list the interface offers.
func AllMarkets() []Market { return []Market{India, Philippines} }

// ParseMarket refuses anything that is not one of the two, rather than
// defaulting to one of them. A select box that submits its own label text is a
// trap this catalog has fallen into twice, so an unknown value is an error
// here and not a silent India.
func ParseMarket(raw string) (Market, error) {
	switch Market(strings.ToUpper(strings.TrimSpace(raw))) {
	case India:
		return India, nil
	case Philippines:
		return Philippines, nil
	}
	return "", fmt.Errorf("%q is not a market this tool knows; it is \"IN\" for India or \"PH\" for the Philippines", raw)
}

// Unit is the sewing unit itself: who the register belongs to and what money
// it pays in.
type Unit struct {
	Name   string `json:"name"`
	Market Market `json:"market"`
	// ShiftHours is recorded for the payout sheet's header only. This tool
	// does not compute a minimum-wage top-up, and says so.
	ShiftHours string `json:"shiftHours"`
}

// Operation is one step in a style's operation bill: the sequence it is done
// in, the code on the coupon, what it is, and what it pays a piece.
type Operation struct {
	Seq  int    `json:"seq"`
	Code string `json:"code"`
	Name string `json:"name"`
	Rate Rate   `json:"rate"`
}

// Style is a garment and its operation bill. The bill is configuration, not
// the register: it can be edited, and editing it never changes an entry that
// has already been recorded, because every entry carries its own snapshot of
// the sequence number and the rate it was recorded at.
type Style struct {
	Code       string      `json:"code"`
	Name       string      `json:"name"`
	Operations []Operation `json:"operations"`
}

// Operation finds a step by code.
func (s Style) Operation(code string) (Operation, bool) {
	code = normaliseCode(code)
	for _, op := range s.Operations {
		if op.Code == code {
			return op, true
		}
	}
	return Operation{}, false
}

// Last is the final step in the bill, the one whose presence means a bundle
// has come off the line.
func (s Style) Last() (Operation, bool) {
	if len(s.Operations) == 0 {
		return Operation{}, false
	}
	return s.Operations[len(s.Operations)-1], true
}

// Lot is a cut lot: one cutting of one style, in one colour, against one order.
type Lot struct {
	Number string `json:"number"`
	Style  string `json:"style"`
	Colour string `json:"colour"`
	Order  string `json:"order"`
	CutOn  Date   `json:"cutOn"`
}

// Bundle is a tied bundle of cut parts with a ticket on it. The ticket code is
// what the barcode carries and what an operator scans.
type Bundle struct {
	Ticket string `json:"ticket"`
	Lot    string `json:"lot"`
	Size   string `json:"size"`
	Number int    `json:"number"`
	Pieces int    `json:"pieces"`
	Line   string `json:"line"`
}

// Operator is a person paid by the piece. The name is personal data and never
// leaves this machine; see the README for who can read the data file.
type Operator struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Line   string `json:"line"`
	Active bool   `json:"active"`
}

// Register is everything the tool holds, in one plain JSON file.
//
// Entries are append-only. There is no method on this type that edits or
// deletes one, and there is no API route that does either. Earnings and
// work-in-progress are worked out by replaying Entries every time they are
// asked for; no total is stored anywhere, so no total can drift away from the
// entries it is supposed to be a summary of.
type Register struct {
	Unit      Unit       `json:"unit"`
	Styles    []Style    `json:"styles"`
	Lots      []Lot      `json:"lots"`
	Bundles   []Bundle   `json:"bundles"`
	Operators []Operator `json:"operators"`
	Entries   []Entry    `json:"entries"`
	NextID    int64      `json:"nextId"`
}

// New is an empty register for a unit in India, which the owner changes.
func New() *Register {
	return &Register{
		Unit:      Unit{Market: India},
		Styles:    []Style{},
		Lots:      []Lot{},
		Bundles:   []Bundle{},
		Operators: []Operator{},
		Entries:   []Entry{},
		NextID:    1,
	}
}

// Normalise puts the register in a known shape after it has been loaded from
// disk: nil slices become empty ones, codes are normalised, the operation bills
// are sorted by sequence, and NextID is pulled up past the highest entry ID
// that is actually present.
//
// That last part matters. If NextID were trusted from the file and the file had
// been hand-edited, a new entry could be given an ID an older entry already
// has, and a correction pointing at that ID would then be ambiguous. Entries
// are never renumbered; NextID is simply raised.
func (r *Register) Normalise() {
	if r.Styles == nil {
		r.Styles = []Style{}
	}
	if r.Lots == nil {
		r.Lots = []Lot{}
	}
	if r.Bundles == nil {
		r.Bundles = []Bundle{}
	}
	if r.Operators == nil {
		r.Operators = []Operator{}
	}
	if r.Entries == nil {
		r.Entries = []Entry{}
	}
	if r.Unit.Market == "" {
		r.Unit.Market = India
	}
	for i := range r.Styles {
		r.Styles[i].Code = normaliseCode(r.Styles[i].Code)
		for j := range r.Styles[i].Operations {
			r.Styles[i].Operations[j].Code = normaliseCode(r.Styles[i].Operations[j].Code)
		}
		sortOperations(r.Styles[i].Operations)
	}
	for i := range r.Lots {
		r.Lots[i].Number = normaliseCode(r.Lots[i].Number)
		r.Lots[i].Style = normaliseCode(r.Lots[i].Style)
	}
	for i := range r.Bundles {
		r.Bundles[i].Ticket = normaliseCode(r.Bundles[i].Ticket)
		r.Bundles[i].Lot = normaliseCode(r.Bundles[i].Lot)
		r.Bundles[i].Size = normaliseCode(r.Bundles[i].Size)
	}
	for i := range r.Operators {
		r.Operators[i].Code = normaliseCode(r.Operators[i].Code)
	}
	for i := range r.Entries {
		r.Entries[i].Ticket = normaliseCode(r.Entries[i].Ticket)
		r.Entries[i].OpCode = normaliseCode(r.Entries[i].OpCode)
		r.Entries[i].Operator = normaliseCode(r.Entries[i].Operator)
		if r.Entries[i].ID >= r.NextID {
			r.NextID = r.Entries[i].ID + 1
		}
	}
	if r.NextID < 1 {
		r.NextID = 1
	}
}

func sortOperations(ops []Operation) {
	sort.SliceStable(ops, func(i, j int) bool {
		if ops[i].Seq != ops[j].Seq {
			return ops[i].Seq < ops[j].Seq
		}
		return ops[i].Code < ops[j].Code
	})
}

// ---------- lookups ----------

// Style finds a style by code. The second return is false when it is not in the
// register, which callers must check: a missing style is reported, never
// treated as a style with an empty operation bill.
func (r *Register) Style(code string) (Style, bool) {
	code = normaliseCode(code)
	for _, s := range r.Styles {
		if s.Code == code {
			return s, true
		}
	}
	return Style{}, false
}

// Lot finds a cut lot by number.
func (r *Register) Lot(number string) (Lot, bool) {
	number = normaliseCode(number)
	for _, l := range r.Lots {
		if l.Number == number {
			return l, true
		}
	}
	return Lot{}, false
}

// Bundle finds a bundle by the ticket code on it.
func (r *Register) Bundle(ticket string) (Bundle, bool) {
	ticket = normaliseCode(ticket)
	for _, b := range r.Bundles {
		if b.Ticket == ticket {
			return b, true
		}
	}
	return Bundle{}, false
}

// Operator finds an operator by card code.
func (r *Register) Operator(code string) (Operator, bool) {
	code = normaliseCode(code)
	for _, o := range r.Operators {
		if o.Code == code {
			return o, true
		}
	}
	return Operator{}, false
}

// StyleOfBundle walks ticket to lot to style, and names which hop failed when
// one does rather than returning an empty style.
func (r *Register) StyleOfBundle(ticket string) (Bundle, Lot, Style, error) {
	bundle, ok := r.Bundle(ticket)
	if !ok {
		return Bundle{}, Lot{}, Style{}, fmt.Errorf("no bundle in this register carries the ticket %q; check the ticket or issue the bundle first", normaliseCode(ticket))
	}
	lot, ok := r.Lot(bundle.Lot)
	if !ok {
		return bundle, Lot{}, Style{}, fmt.Errorf("bundle %s says it belongs to cut lot %q, and there is no such lot in this register", bundle.Ticket, bundle.Lot)
	}
	style, ok := r.Style(lot.Style)
	if !ok {
		return bundle, lot, Style{}, fmt.Errorf("cut lot %s says it is style %q, and there is no such style in this register", lot.Number, lot.Style)
	}
	return bundle, lot, style, nil
}

// Lines is every sewing line that appears on a bundle or against an operator,
// sorted, for the filters in the interface.
func (r *Register) Lines() []string {
	seen := map[string]bool{}
	for _, b := range r.Bundles {
		if strings.TrimSpace(b.Line) != "" {
			seen[b.Line] = true
		}
	}
	for _, o := range r.Operators {
		if strings.TrimSpace(o.Line) != "" {
			seen[o.Line] = true
		}
	}
	out := make([]string, 0, len(seen))
	for line := range seen {
		out = append(out, line)
	}
	sort.Strings(out)
	return out
}

// ---------- edits to the configuration ----------

// PutStyle adds or replaces a style and its operation bill.
//
// It refuses to drop an operation that entries have already been recorded
// against. Dropping it would leave those entries pointing at a step the bill no
// longer has, and the sequence audit would then report a bundle as complete
// because the step it is missing had been quietly deleted.
func (r *Register) PutStyle(style Style) (Style, error) {
	style.Code = normaliseCode(style.Code)
	if style.Code == "" {
		return Style{}, fmt.Errorf("a style needs a code")
	}
	if err := validCode(style.Code, "style code"); err != nil {
		return Style{}, err
	}
	if strings.TrimSpace(style.Name) == "" {
		return Style{}, fmt.Errorf("style %s needs a name", style.Code)
	}
	if len(style.Operations) == 0 {
		return Style{}, fmt.Errorf("style %s needs at least one operation in its bill; a style with no operations cannot be scanned against", style.Code)
	}
	seenCode := map[string]bool{}
	seenSeq := map[int]bool{}
	for i := range style.Operations {
		op := &style.Operations[i]
		op.Code = normaliseCode(op.Code)
		if err := validCode(op.Code, "operation code"); err != nil {
			return Style{}, err
		}
		if strings.TrimSpace(op.Name) == "" {
			return Style{}, fmt.Errorf("operation %s needs a name", op.Code)
		}
		if op.Seq <= 0 {
			return Style{}, fmt.Errorf("operation %s needs a sequence number above nought; the sequence is what makes a skipped step visible", op.Code)
		}
		if seenCode[op.Code] {
			return Style{}, fmt.Errorf("operation code %s appears twice in this bill; each coupon on a ticket has to be distinguishable from the others", op.Code)
		}
		if seenSeq[op.Seq] {
			return Style{}, fmt.Errorf("two operations in this bill are at sequence %d; the sequence numbers have to be distinct", op.Seq)
		}
		seenCode[op.Code] = true
		seenSeq[op.Seq] = true
		if err := op.Rate.Validate(); err != nil {
			return Style{}, fmt.Errorf("operation %s: %w", op.Code, err)
		}
	}
	sortOperations(style.Operations)

	if old, ok := r.Style(style.Code); ok {
		for _, op := range old.Operations {
			if seenCode[op.Code] {
				continue
			}
			if n := r.countEntriesForOperation(style.Code, op.Code); n > 0 {
				return Style{}, fmt.Errorf("operation %s cannot be taken out of style %s's bill: %d entries have already been recorded against it, and this register is append-only", op.Code, style.Code, n)
			}
		}
		for i := range r.Styles {
			if r.Styles[i].Code == style.Code {
				r.Styles[i] = style
				return style, nil
			}
		}
	}
	r.Styles = append(r.Styles, style)
	sort.SliceStable(r.Styles, func(i, j int) bool { return r.Styles[i].Code < r.Styles[j].Code })
	return style, nil
}

func (r *Register) countEntriesForOperation(styleCode, opCode string) int {
	count := 0
	for _, e := range r.Entries {
		if e.OpCode != opCode {
			continue
		}
		bundle, ok := r.Bundle(e.Ticket)
		if !ok {
			continue
		}
		lot, ok := r.Lot(bundle.Lot)
		if !ok || lot.Style != styleCode {
			continue
		}
		count++
	}
	return count
}

// PutOperator adds or replaces an operator.
func (r *Register) PutOperator(op Operator) (Operator, error) {
	op.Code = normaliseCode(op.Code)
	if err := validCode(op.Code, "operator code"); err != nil {
		return Operator{}, err
	}
	if strings.TrimSpace(op.Name) == "" {
		return Operator{}, fmt.Errorf("operator %s needs a name; an operator the payout sheet cannot name is an operator nobody can pay", op.Code)
	}
	op.Name = strings.TrimSpace(op.Name)
	op.Line = strings.TrimSpace(op.Line)
	for i := range r.Operators {
		if r.Operators[i].Code == op.Code {
			r.Operators[i] = op
			return op, nil
		}
	}
	r.Operators = append(r.Operators, op)
	sort.SliceStable(r.Operators, func(i, j int) bool { return r.Operators[i].Code < r.Operators[j].Code })
	return op, nil
}

// IssueRequest is one cutting, turned into bundles with tickets on them.
type IssueRequest struct {
	Lot             string         `json:"lot"`
	Style           string         `json:"style"`
	Colour          string         `json:"colour"`
	Order           string         `json:"order"`
	CutOn           Date           `json:"cutOn"`
	Line            string         `json:"line"`
	PiecesPerBundle int            `json:"piecesPerBundle"`
	Sizes           []SizeQuantity `json:"sizes"`
}

// SizeQuantity is how many garments were cut in one size.
type SizeQuantity struct {
	Size   string `json:"size"`
	Pieces int    `json:"pieces"`
}

// IssueResult reports what a cutting produced, including the remainder bundles
// that are smaller than the standard bundle size. A size of 250 pieces at 25 a
// bundle is ten bundles; 254 is ten bundles and one of four, and the four are
// not quietly dropped or quietly rounded up to a bundle of twenty-five.
type IssueResult struct {
	Lot     Lot      `json:"lot"`
	Bundles []Bundle `json:"bundles"`
	Pieces  int      `json:"pieces"`
}

// Issue creates a cut lot and its bundles. The ticket code is the lot number,
// the size and the bundle number within the size, which is what is printed
// under the barcode so a person can read a ticket a scanner cannot.
func (r *Register) Issue(req IssueRequest) (IssueResult, error) {
	req.Lot = normaliseCode(req.Lot)
	req.Style = normaliseCode(req.Style)
	if err := validCode(req.Lot, "cut lot number"); err != nil {
		return IssueResult{}, err
	}
	if _, exists := r.Lot(req.Lot); exists {
		return IssueResult{}, fmt.Errorf("cut lot %s is already in this register; use a different lot number rather than reissuing tickets that are already on the floor", req.Lot)
	}
	style, ok := r.Style(req.Style)
	if !ok {
		return IssueResult{}, fmt.Errorf("there is no style %q in this register; add the style and its operation bill before cutting against it", req.Style)
	}
	for _, op := range style.Operations {
		if !op.Rate.Set() {
			return IssueResult{}, fmt.Errorf("operation %s of style %s has no piece rate, so a ticket cut against it could not be paid; price the whole bill first", op.Code, style.Code)
		}
	}
	if req.PiecesPerBundle < 1 || req.PiecesPerBundle > 1000 {
		return IssueResult{}, fmt.Errorf("a bundle of %d pieces is not a bundle; this tool takes 1 to 1000", req.PiecesPerBundle)
	}
	if len(req.Sizes) == 0 {
		return IssueResult{}, fmt.Errorf("a cutting needs at least one size")
	}
	if req.CutOn.Zero() {
		return IssueResult{}, fmt.Errorf("a cut lot needs the date it was cut")
	}

	out := IssueResult{
		Lot: Lot{
			Number: req.Lot,
			Style:  style.Code,
			Colour: strings.TrimSpace(req.Colour),
			Order:  strings.TrimSpace(req.Order),
			CutOn:  req.CutOn,
		},
		Bundles: []Bundle{},
	}
	seenSize := map[string]bool{}
	for _, size := range req.Sizes {
		code := normaliseCode(size.Size)
		if err := validCode(code, "size"); err != nil {
			return IssueResult{}, err
		}
		if seenSize[code] {
			return IssueResult{}, fmt.Errorf("size %s is listed twice in this cutting", code)
		}
		seenSize[code] = true
		if size.Pieces < 1 || size.Pieces > 100000 {
			return IssueResult{}, fmt.Errorf("size %s has %d pieces, which this tool will not cut tickets for", code, size.Pieces)
		}
		number := 0
		for left := size.Pieces; left > 0; left -= req.PiecesPerBundle {
			number++
			pieces := req.PiecesPerBundle
			if left < pieces {
				pieces = left
			}
			ticket := fmt.Sprintf("%s-%s-%02d", req.Lot, code, number)
			if _, clash := r.Bundle(ticket); clash {
				return IssueResult{}, fmt.Errorf("ticket %s is already in this register", ticket)
			}
			out.Bundles = append(out.Bundles, Bundle{
				Ticket: ticket,
				Lot:    req.Lot,
				Size:   code,
				Number: number,
				Pieces: pieces,
				Line:   strings.TrimSpace(req.Line),
			})
			out.Pieces += pieces
		}
	}
	for _, b := range out.Bundles {
		if _, err := Code128Pattern(b.Ticket); err != nil {
			return IssueResult{}, fmt.Errorf("ticket %s cannot be put in a barcode: %w", b.Ticket, err)
		}
	}

	r.Lots = append(r.Lots, out.Lot)
	sort.SliceStable(r.Lots, func(i, j int) bool { return r.Lots[i].Number < r.Lots[j].Number })
	r.Bundles = append(r.Bundles, out.Bundles...)
	sort.SliceStable(r.Bundles, func(i, j int) bool { return r.Bundles[i].Ticket < r.Bundles[j].Ticket })
	return out, nil
}

// ---------- codes ----------

// normaliseCode upper-cases and trims. Ticket codes go into a barcode and get
// typed in by hand when a label is torn, so case is not information.
func normaliseCode(raw string) string {
	return strings.ToUpper(strings.TrimSpace(raw))
}

// validCode keeps codes to characters that survive a barcode, a filename and a
// CSV without quoting: letters, digits, hyphen, underscore and full stop.
func validCode(code, what string) error {
	if code == "" {
		return fmt.Errorf("a %s cannot be empty", what)
	}
	if len(code) > 40 {
		return fmt.Errorf("a %s of %d characters is too long; 40 is the limit", what, len(code))
	}
	for _, r := range code {
		switch {
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '-' || r == '_' || r == '.':
		default:
			return fmt.Errorf("a %s may hold letters, digits, hyphen, underscore and full stop only; %q is not one of those", what, string(r))
		}
	}
	return nil
}
