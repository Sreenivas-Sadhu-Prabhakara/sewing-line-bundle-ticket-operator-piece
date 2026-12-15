package bundles

import (
	"encoding/xml"
	"strings"
	"testing"
)

func TestTicketSVGIsWellFormedAndCarriesTheBundle(t *testing.T) {
	r := fixture(t)
	svg, err := r.TicketSVG("LOT-1-M-01")
	if err != nil {
		t.Fatalf("ticket: %v", err)
	}
	if err := xml.Unmarshal([]byte(svg), new(struct {
		XMLName xml.Name
	})); err != nil {
		t.Fatalf("the ticket is not well-formed XML: %v", err)
	}
	for _, want := range []string{"LOT-1-M-01", "SIZE M", "25 PCS", "TS-402", "Navy", "PO-1", "LINE-A"} {
		if !strings.Contains(svg, want) {
			t.Errorf("the ticket does not show %q", want)
		}
	}
	// A coupon per operation, each with its rate.
	for _, op := range []string{"SHJ", "NKR", "NTS", "SLA", "SSC"} {
		if !strings.Contains(svg, op) {
			t.Errorf("the ticket has no coupon for operation %s", op)
		}
	}
	if !strings.Contains(svg, "37.5") {
		t.Error("the ticket does not print the piece rate")
	}
	// The barcode is drawn as bars, one rect per run of bar modules.
	if bars := strings.Count(svg, `fill="#000000"`); bars < 20 {
		t.Errorf("only %d bars drawn; the barcode is missing or truncated", bars)
	}
	// The ticket says what the printed rate is and is not.
	if !strings.Contains(svg, "Pay follows the scan") {
		t.Error("the ticket does not say that the printed rate is not a promise")
	}
}

// Anything typed by a person reaches the drawing, so it all goes through the
// escaper. A style named with an ampersand must not produce broken XML.
func TestTicketEscapesWhateverWasTyped(t *testing.T) {
	r := fixture(t)
	style, _ := r.Style("TS-402")
	style.Name = `Tee <"R&D"> 'sample'`
	if _, err := r.PutStyle(style); err != nil {
		t.Fatalf("style: %v", err)
	}
	r.Lots[0].Colour = `Navy & <grey>`
	svg, err := r.TicketSVG("LOT-1-M-01")
	if err != nil {
		t.Fatalf("ticket: %v", err)
	}
	if strings.Contains(svg, "R&D") || strings.Contains(svg, "<grey>") {
		t.Error("a typed value reached the SVG unescaped")
	}
	if err := xml.Unmarshal([]byte(svg), new(struct{ XMLName xml.Name })); err != nil {
		t.Fatalf("the ticket is not well-formed XML after escaping: %v", err)
	}
}

func TestTicketSheetDrawsEveryBundleOfTheLot(t *testing.T) {
	r := fixture(t)
	sheet, err := r.TicketSheetSVG("LOT-1", "")
	if err != nil {
		t.Fatalf("sheet: %v", err)
	}
	for _, ticket := range []string{"LOT-1-M-01", "LOT-1-M-02"} {
		if !strings.Contains(sheet, ticket) {
			t.Errorf("the sheet is missing %s", ticket)
		}
	}
	if err := xml.Unmarshal([]byte(sheet), new(struct{ XMLName xml.Name })); err != nil {
		t.Fatalf("the sheet is not well-formed XML: %v", err)
	}
	one, err := r.TicketSheetSVG("LOT-1", "M")
	if err != nil {
		t.Fatalf("sheet for one size: %v", err)
	}
	if !strings.Contains(one, "LOT-1-M-01") {
		t.Error("the size sheet is missing its bundles")
	}
	// A request for something that is not there is an error, never an empty
	// sheet that looks like a lot with no bundles.
	if _, err := r.TicketSheetSVG("LOT-1", "XXL"); err == nil {
		t.Error("a size with no bundles produced a sheet instead of an error")
	}
	if _, err := r.TicketSheetSVG("NOPE", ""); err == nil {
		t.Error("a lot that is not in the register produced a sheet")
	}
	if _, err := r.TicketSVG("NOPE"); err == nil {
		t.Error("a ticket that is not in the register produced an SVG")
	}
}
