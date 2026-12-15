package bundles

import (
	"fmt"
	"time"
)

// A small worked example, so the tool can be looked at before anybody types
// their own style bill into it.
//
// Every figure in it is made up for the demonstration and is labelled as such
// in the interface. The operation bill is a plausible short-sleeve T-shirt
// sequence and the rates are round numbers chosen to make the arithmetic easy
// to follow by hand; they are NOT a rate recommendation, and no minimum wage,
// no piece-rate notification and no collective agreement has been consulted.
// Price your own bill off your own rate sheet.

// ExampleStyleCode is the style the worked example cuts.
const ExampleStyleCode = "TS-402"

// LoadExample puts the worked example into an empty register. It refuses to
// run against a register that already holds anything, so it can never be the
// reason somebody's real register grew a made-up cut lot.
func (r *Register) LoadExample(today Date, now time.Time) error {
	if len(r.Styles) > 0 || len(r.Lots) > 0 || len(r.Bundles) > 0 || len(r.Operators) > 0 || len(r.Entries) > 0 {
		return fmt.Errorf("the worked example only loads into an empty register, and this one already holds %d styles, %d cut lots, %d bundles, %d operators and %d entries", len(r.Styles), len(r.Lots), len(r.Bundles), len(r.Operators), len(r.Entries))
	}
	if today.Zero() {
		today = NewDate(now.Year(), now.Month(), now.Day())
	}
	rateFrom := today
	note := "worked example only — not a rate recommendation"

	if _, err := r.PutStyle(Style{
		Code: ExampleStyleCode,
		Name: "Short-sleeve crew-neck T-shirt (worked example)",
		Operations: []Operation{
			{Seq: 10, Code: "SHJ", Name: "Shoulder join", Rate: Rate{MilliMinor: 37500, From: rateFrom, Note: note}},
			{Seq: 20, Code: "NKR", Name: "Neck rib attach", Rate: Rate{MilliMinor: 90000, From: rateFrom, Note: note}},
			{Seq: 30, Code: "NTS", Name: "Neck top-stitch", Rate: Rate{MilliMinor: 55000, From: rateFrom, Note: note}},
			{Seq: 40, Code: "SLA", Name: "Sleeve attach", Rate: Rate{MilliMinor: 120000, From: rateFrom, Note: note}},
			{Seq: 50, Code: "SSC", Name: "Side seam close", Rate: Rate{MilliMinor: 110000, From: rateFrom, Note: note}},
			{Seq: 60, Code: "BTH", Name: "Bottom hem", Rate: Rate{MilliMinor: 65000, From: rateFrom, Note: note}},
			{Seq: 70, Code: "SLH", Name: "Sleeve hem", Rate: Rate{MilliMinor: 60000, From: rateFrom, Note: note}},
			{Seq: 80, Code: "LBL", Name: "Label tack and trim", Rate: Rate{MilliMinor: 25000, From: rateFrom, Note: note}},
		},
	}); err != nil {
		return err
	}

	for _, operator := range []Operator{
		{Code: "OP-01", Name: "Operator 01 (example)", Line: "LINE-A", Active: true},
		{Code: "OP-02", Name: "Operator 02 (example)", Line: "LINE-A", Active: true},
		{Code: "OP-03", Name: "Operator 03 (example)", Line: "LINE-A", Active: true},
		{Code: "OP-04", Name: "Operator 04 (example)", Line: "LINE-B", Active: true},
	} {
		if _, err := r.PutOperator(operator); err != nil {
			return err
		}
	}

	if _, err := r.Issue(IssueRequest{
		Lot:             "LOT-1001",
		Style:           ExampleStyleCode,
		Colour:          "Navy",
		Order:           "PO-77421 (example)",
		CutOn:           today,
		Line:            "LINE-A",
		PiecesPerBundle: 24,
		Sizes: []SizeQuantity{
			{Size: "S", Pieces: 72},
			{Size: "M", Pieces: 100},
			{Size: "L", Pieces: 48},
		},
	}); err != nil {
		return err
	}

	r.Unit.Name = "Example sewing unit"
	r.Unit.ShiftHours = "8"
	return nil
}
