package bundles

import (
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
)

// The payout sheet and the missed-scan reconciliation both export as CSV, so a
// unit can hand an operator a printed sheet and keep the same figures in
// whatever it already does its accounts in.
//
// The export is THIS TOOL'S OWN layout. It is not a prescribed form, no
// statutory register is claimed, and nothing here should be filed anywhere as
// one. Operator names are personal data and they are in this file, so where
// the file is put is a decision, not an afterthought — see the README.

// PayoutCSV renders a payout sheet.
//
// Every paid line is a row, in the operator's own order, followed by that
// operator's subtotal; refused lines are rows too, at nought, with the reason,
// because a coupon that was torn and not paid is the thing an operator most
// needs to see. Operators with nothing recorded appear as rows whose amount
// column reads "not recorded" and never "0.00".
func PayoutCSV(sheet PayoutSheet) (string, error) {
	var out strings.Builder
	w := csv.NewWriter(&out)

	write := func(fields ...string) {
		_ = w.Write(fields)
	}

	write("Sewing-line piece-rate payout sheet")
	write("unit", sheet.Unit.Name)
	write("market", sheet.Unit.Market.Label())
	write("shift date (asserted)", sheet.ShiftDate.String())
	write("line filter", orAll(sheet.Filter.Line))
	write("cut lot filter", orAll(sheet.Filter.Lot))
	write("style filter", orAll(sheet.Filter.Style))
	write("generated at (this machine's clock)", sheet.GeneratedAt.Format("2006-01-02T15:04:05Z07:00"))
	write("money", fmt.Sprintf("amounts in %s; rates in %s per piece", majorName(sheet.Unit.Market), sheet.MinorName))
	write("rounding", sheet.Rounding)
	write("sheet reconciles", yesNo(sheet.Reconciles))
	write("open sequence gaps at generation", strconv.Itoa(sheet.OpenGaps))
	write()

	write("operator", "name", "line", "entry", "kind", "ticket", "lot", "size", "style",
		"op seq", "op", "operation", "pieces", "rate per piece", "rate effective from",
		"rate source", "amount", "shift date", "recorded at", "days after shift", "note")

	for _, operator := range sheet.Operators {
		for _, line := range operator.Lines {
			write(payoutRow(operator, line)...)
		}
		for _, line := range operator.Refused {
			write(payoutRow(operator, line)...)
		}
		amount := MinorString(operator.TotalMinor)
		note := operator.Note
		if operator.Status == PayoutNoScansRecorded {
			amount = "not recorded"
		}
		write(operator.Code, operator.Name, operator.Line, "", "subtotal", "", "", "", "",
			"", "", "", strconv.Itoa(operator.Pieces), "", "", "", amount, sheet.ShiftDate.String(), "", "", note)
	}

	for _, operator := range sheet.NoScansRecorded {
		write(operator.Code, operator.Name, operator.Line, "", "no scans recorded", "", "", "", "",
			"", "", "", "not recorded", "", "", "", "not recorded", sheet.ShiftDate.String(), "", "", operator.Note)
	}

	write()
	write("", "", "", "", "sheet total", "", "", "", "", "", "", "",
		strconv.Itoa(sheet.Pieces), "", "", "", MinorString(sheet.TotalMinor), sheet.ShiftDate.String(), "", "",
		fmt.Sprintf("sum of %d paid lines; refused lines and operators with nothing recorded contribute nothing to this figure", sheet.Lines))

	if len(sheet.Problems) > 0 {
		write()
		write("PROBLEMS IN THE REGISTER — DO NOT PAY THIS SHEET UNTIL THEY ARE SETTLED")
		for _, problem := range sheet.Problems {
			write(fmt.Sprintf("entry #%d", problem.EntryID), problem.What, problem.Detail)
		}
	}

	w.Flush()
	if err := w.Error(); err != nil {
		return "", fmt.Errorf("could not write the payout sheet: %w", err)
	}
	return out.String(), nil
}

func payoutRow(operator OperatorPayout, line PayoutLine) []string {
	note := line.Reason
	if !line.Kind.Pays() {
		note = line.KindLabel + ": " + note
	}
	// A line that pays nothing says so in words. A bare 0.00 in a money
	// column reads as "earned nothing", which is not what happened.
	amount := MinorString(line.AmountMinor)
	if line.AmountMinor == 0 {
		amount = "0.00 (not paid)"
	}
	return []string{
		operator.Code, operator.Name, line.Line,
		fmt.Sprintf("#%d", line.EntryID), string(line.Kind),
		line.Ticket, line.Lot, line.Size, line.Style,
		strconv.Itoa(line.OpSeq), line.OpCode, line.OpName,
		strconv.Itoa(line.Pieces), line.RateText, line.RateFrom.String(), line.RateNote,
		amount, line.ShiftDate.String(), line.RecordedAt.Format("2006-01-02T15:04:05Z07:00"),
		strconv.Itoa(line.LateDays), note,
	}
}

// ReconciliationCSV renders the missed-scan reconciliation.
func ReconciliationCSV(rec Reconciliation, unit Unit) (string, error) {
	var out strings.Builder
	w := csv.NewWriter(&out)
	write := func(fields ...string) { _ = w.Write(fields) }

	write("Bundles that skipped an operation")
	write("unit", unit.Name)
	write("bundles examined", strconv.Itoa(rec.Bundles))
	write("bundles with a gap", strconv.Itoa(rec.BundlesWithGaps))
	write("rows", strconv.Itoa(len(rec.Rows)))
	write("value at risk if these are missed scans", MinorString(rec.AtRiskMinor))
	write("what this is", rec.Note)
	write()
	write("ticket", "lot", "size", "style", "line", "pieces", "op seq", "op", "operation",
		"rate per piece", "would pay", "bundle finished", "rule")
	for _, row := range rec.Rows {
		write(row.Ticket, row.Lot, row.Size, row.Style, row.Line, strconv.Itoa(row.Pieces),
			strconv.Itoa(row.OpSeq), row.OpCode, row.OpName, row.RateText,
			MinorString(row.WouldPayMinor), yesNo(row.Finished), row.Rule)
	}
	if len(rec.Unreadable) > 0 {
		write()
		write("BUNDLES THAT COULD NOT BE CHECKED AT ALL")
		for _, flag := range rec.Unreadable {
			write(flag.Ticket, flag.Detail)
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", fmt.Errorf("could not write the reconciliation: %w", err)
	}
	return out.String(), nil
}

func orAll(value string) string {
	if strings.TrimSpace(value) == "" {
		return "all"
	}
	return value
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func majorName(m Market) string {
	switch m {
	case India:
		return "rupees"
	case Philippines:
		return "pesos"
	}
	return "major units"
}
