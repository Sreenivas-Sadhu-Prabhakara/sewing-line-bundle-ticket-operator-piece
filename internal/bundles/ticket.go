package bundles

import (
	"fmt"
	"sort"
	"strings"
)

// Bundle tickets are drawn as SVG, which prints at whatever size the printer
// is set to and needs no font file, no image library and no dependency. The
// barcode is drawn as plain rectangles from the module pattern, so what is on
// the paper is exactly what Code128Pattern produced and nothing has had a
// chance to resample it.

const (
	ticketWidth    = 340.0
	ticketHeadroom = 86.0
	ticketBarcode  = 62.0
	ticketCoupon   = 19.0
	ticketFoot     = 20.0
	ticketGap      = 10.0
)

// TicketHeight is how tall one ticket is drawn, given its number of coupons.
func TicketHeight(coupons int) float64 {
	return ticketHeadroom + ticketBarcode + ticketCoupon*float64(coupons+1) + ticketFoot
}

// TicketSVG draws one bundle ticket: the bundle's identity, the Code 128
// barcode of its ticket code, the code in readable characters underneath for
// when a label is torn or a reader is flat, and one tear-off coupon per
// operation in the style's bill with the piece rate printed on it.
//
// The rate on the coupon is the rate on today's bill. It is NOT a promise: the
// rate that gets paid is the one snapshotted onto the scan at the moment it is
// recorded, and the payout sheet shows that one. A ticket printed in March and
// scanned in April pays April's rate for work done in April, and the ticket
// says so in its own footer.
func (r *Register) TicketSVG(ticket string) (string, error) {
	bundle, lot, style, err := r.StyleOfBundle(ticket)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	height := TicketHeight(len(style.Operations))
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.0f %.0f" role="img" aria-label="Bundle ticket %s">`,
		ticketWidth, height, ticketWidth, height, escapeXML(bundle.Ticket))
	b.WriteString(`<rect width="100%" height="100%" fill="#ffffff"/>`)
	r.drawTicket(&b, 0, 0, bundle, lot, style)
	b.WriteString(`</svg>`)
	return b.String(), nil
}

// TicketSheetSVG draws every ticket of a cut lot, optionally one size only,
// two to a row, as one printable sheet. This is how a cutting room actually
// uses it: cut the lot, print the sheet, tie one ticket to each bundle.
func (r *Register) TicketSheetSVG(lotNumber, size string) (string, error) {
	lotNumber, size = normaliseCode(lotNumber), normaliseCode(size)
	lot, ok := r.Lot(lotNumber)
	if !ok {
		return "", fmt.Errorf("there is no cut lot %q in this register", lotNumber)
	}
	style, ok := r.Style(lot.Style)
	if !ok {
		return "", fmt.Errorf("cut lot %s is style %q, which is not in this register", lot.Number, lot.Style)
	}
	chosen := []Bundle{}
	for _, bundle := range r.Bundles {
		if bundle.Lot != lot.Number {
			continue
		}
		if size != "" && bundle.Size != size {
			continue
		}
		chosen = append(chosen, bundle)
	}
	if len(chosen) == 0 {
		if size != "" {
			return "", fmt.Errorf("cut lot %s has no bundles in size %q", lot.Number, size)
		}
		return "", fmt.Errorf("cut lot %s has no bundles", lot.Number)
	}
	sort.SliceStable(chosen, func(i, j int) bool {
		if chosen[i].Size != chosen[j].Size {
			return chosen[i].Size < chosen[j].Size
		}
		return chosen[i].Number < chosen[j].Number
	})

	const columns = 2
	cell := TicketHeight(len(style.Operations)) + ticketGap
	rows := (len(chosen) + columns - 1) / columns
	width := ticketWidth*columns + ticketGap*(columns+1)
	height := cell*float64(rows) + ticketGap

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.0f %.0f" role="img" aria-label="Bundle tickets for cut lot %s">`,
		width, height, width, height, escapeXML(lot.Number))
	b.WriteString(`<rect width="100%" height="100%" fill="#ffffff"/>`)
	for i, bundle := range chosen {
		x := ticketGap + float64(i%columns)*(ticketWidth+ticketGap)
		y := ticketGap + float64(i/columns)*cell
		r.drawTicket(&b, x, y, bundle, lot, style)
	}
	b.WriteString(`</svg>`)
	return b.String(), nil
}

func (r *Register) drawTicket(b *strings.Builder, x, y float64, bundle Bundle, lot Lot, style Style) {
	height := TicketHeight(len(style.Operations))
	fmt.Fprintf(b, `<g transform="translate(%.1f,%.1f)">`, x, y)
	fmt.Fprintf(b, `<rect x="0.5" y="0.5" width="%.0f" height="%.0f" fill="none" stroke="#111111" stroke-width="1"/>`, ticketWidth-1, height-1)

	text := func(tx, ty, size float64, weight, fill, s string) {
		fmt.Fprintf(b, `<text x="%.1f" y="%.1f" font-family="monospace" font-size="%.1f" font-weight="%s" fill="%s">%s</text>`,
			tx, ty, size, weight, fill, escapeXML(s))
	}

	text(10, 20, 13, "bold", "#111111", fmt.Sprintf("SIZE %s   BUNDLE %02d   %d PCS", bundle.Size, bundle.Number, bundle.Pieces))
	text(10, 36, 10, "normal", "#333333", fmt.Sprintf("LOT %s  STYLE %s", lot.Number, style.Code))
	text(10, 50, 10, "normal", "#333333", trimTo(style.Name, 44))
	colour := lot.Colour
	if colour == "" {
		colour = "colour not recorded"
	}
	order := lot.Order
	if order == "" {
		order = "no order reference"
	}
	text(10, 64, 9, "normal", "#555555", trimTo(fmt.Sprintf("%s  ·  %s  ·  cut %s", colour, order, lot.CutOn), 52))
	line := bundle.Line
	if line == "" {
		line = "line not allocated"
	}
	text(10, 78, 9, "normal", "#555555", trimTo("LINE: "+line, 52))

	// The barcode.
	pattern, err := Code128Pattern(bundle.Ticket)
	if err != nil {
		text(10, ticketHeadroom+28, 11, "bold", "#b00020", "TICKET CODE CANNOT BE ENCODED")
		text(10, ticketHeadroom+44, 9, "normal", "#b00020", trimTo(err.Error(), 56))
	} else {
		totalModules := float64(len(pattern) + 2*Code128QuietModules)
		module := (ticketWidth - 20) / totalModules
		barTop := ticketHeadroom
		barHeight := ticketBarcode - 20
		start := 10 + float64(Code128QuietModules)*module
		run := 0
		for i := 0; i <= len(pattern); i++ {
			if i < len(pattern) && pattern[i] == '1' {
				run++
				continue
			}
			if run > 0 {
				fmt.Fprintf(b, `<rect x="%.3f" y="%.1f" width="%.3f" height="%.1f" fill="#000000"/>`,
					start+float64(i-run)*module, barTop, float64(run)*module, barHeight)
				run = 0
			}
		}
		fmt.Fprintf(b, `<text x="%.1f" y="%.1f" font-family="monospace" font-size="13" letter-spacing="1.5" text-anchor="middle" fill="#111111">%s</text>`,
			ticketWidth/2, barTop+barHeight+15, escapeXML(bundle.Ticket))
	}

	// The coupons.
	top := ticketHeadroom + ticketBarcode
	fmt.Fprintf(b, `<line x1="0" y1="%.1f" x2="%.0f" y2="%.1f" stroke="#111111" stroke-width="1"/>`, top, ticketWidth, top)
	text(8, top+13, 9, "bold", "#111111", "SEQ  OP      OPERATION")
	fmt.Fprintf(b, `<text x="%.1f" y="%.1f" font-family="monospace" font-size="9" font-weight="bold" text-anchor="end" fill="#111111">RATE/PC</text>`, ticketWidth-8, top+13)
	for i, op := range style.Operations {
		rowTop := top + ticketCoupon*float64(i+1)
		fmt.Fprintf(b, `<line x1="0" y1="%.1f" x2="%.0f" y2="%.1f" stroke="#999999" stroke-width="0.5" stroke-dasharray="3 3"/>`, rowTop, ticketWidth, rowTop)
		text(8, rowTop+13, 9, "normal", "#111111", fmt.Sprintf("%3d  %-7s %s", op.Seq, trimTo(op.Code, 7), trimTo(op.Name, 22)))
		fmt.Fprintf(b, `<text x="%.1f" y="%.1f" font-family="monospace" font-size="9" text-anchor="end" fill="#111111">%s</text>`,
			ticketWidth-8, rowTop+13, escapeXML(op.Rate.PaiseString()))
	}

	footTop := top + ticketCoupon*float64(len(style.Operations)+1)
	fmt.Fprintf(b, `<line x1="0" y1="%.1f" x2="%.0f" y2="%.1f" stroke="#111111" stroke-width="1"/>`, footTop, ticketWidth, footTop)
	text(8, footTop+13, 8, "normal", "#555555", fmt.Sprintf("Rates in %s/pc as at printing. Pay follows the scan.", r.Unit.Market.MinorName()))
	b.WriteString(`</g>`)
}

func trimTo(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	if n <= 1 {
		return string(runes[:n])
	}
	return string(runes[:n-1]) + "…"
}

// escapeXML is the only escaping in the SVG writer. Every string that reaches
// the drawing goes through it, because a style name or a colour is whatever
// somebody typed.
func escapeXML(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&#39;")
		default:
			if r < 0x20 && r != '\t' {
				continue
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}
