package bundles

import (
	"encoding/csv"
	"strconv"
	"strings"
	"testing"
)

func readCSV(t *testing.T, body string) [][]string {
	t.Helper()
	reader := csv.NewReader(strings.NewReader(body))
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil {
		t.Fatalf("the export is not valid CSV: %v", err)
	}
	return rows
}

func TestPayoutCSVReconcilesAndNamesTheRateOnEveryLine(t *testing.T) {
	r := fixture(t)
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	scan(t, r, "LOT-1-M-01", "NKR", "OP-01", later(1))
	scan(t, r, "LOT-1-M-02", "SHJ", "OP-02", later(2))
	scan(t, r, "LOT-1-M-02", "SHJ", "OP-03", later(3)) // conflict, pays nothing

	sheet, err := r.Payout(testShift, Filter{}, later(60))
	if err != nil {
		t.Fatalf("payout: %v", err)
	}
	body, err := PayoutCSV(sheet)
	if err != nil {
		t.Fatalf("csv: %v", err)
	}
	rows := readCSV(t, body)

	// Every paid line is a row and the amounts add to the sheet total.
	sum := 0
	paid := 0
	for _, row := range rows {
		if len(row) < 21 || row[4] != string(KindScan) {
			continue
		}
		paid++
		amount := row[16]
		if strings.Contains(amount, "not paid") {
			t.Errorf("a scan row reads %q", amount)
		}
		major, minor, _ := strings.Cut(amount, ".")
		m, err1 := strconv.Atoi(major)
		n, err2 := strconv.Atoi(minor)
		if err1 != nil || err2 != nil {
			t.Fatalf("amount %q is not a figure", amount)
		}
		sum += m*100 + n
		if row[14] == "" {
			t.Errorf("row for entry %s has no rate effective date", row[3])
		}
		if row[13] == "" {
			t.Errorf("row for entry %s has no rate", row[3])
		}
	}
	if paid != 3 {
		t.Fatalf("%d paid rows, want 3", paid)
	}
	if int64(sum) != sheet.TotalMinor {
		t.Errorf("the CSV rows add to %d minor units and the sheet says %d", sum, sheet.TotalMinor)
	}
	if !strings.Contains(body, "half up") {
		t.Error("the CSV does not state the rounding rule")
	}
	if !strings.Contains(body, "sheet total") {
		t.Error("the CSV has no total row")
	}
	// The refused scan is on the sheet, at nought, saying so.
	if !strings.Contains(body, "conflict") || !strings.Contains(body, "0.00 (not paid)") {
		t.Error("the refused scan is missing from the CSV, or does not say it was not paid")
	}
}

// Trap 11 again, in the export: an operator with nothing recorded must not
// appear with 0.00 in the money column.
func TestPayoutCSVNeverWritesNoughtForAnOperatorWithNothingRecorded(t *testing.T) {
	r := fixture(t)
	scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	sheet, err := r.Payout(testShift, Filter{}, later(60))
	if err != nil {
		t.Fatalf("payout: %v", err)
	}
	body, err := PayoutCSV(sheet)
	if err != nil {
		t.Fatalf("csv: %v", err)
	}
	for _, row := range readCSV(t, body) {
		if len(row) < 21 || row[4] != "no scans recorded" {
			continue
		}
		if row[16] != "not recorded" {
			t.Errorf("operator %s has %q in the amount column, want \"not recorded\"", row[0], row[16])
		}
		if row[12] != "not recorded" {
			t.Errorf("operator %s has %q in the pieces column, want \"not recorded\"", row[0], row[12])
		}
		if !strings.Contains(row[20], "not a finding that they did no work") {
			t.Errorf("operator %s has no explanation on the row: %q", row[0], row[20])
		}
	}
	if !strings.Contains(body, "OP-02") || !strings.Contains(body, "OP-03") {
		t.Error("operators with nothing recorded were simply left off the sheet")
	}
}

func TestPayoutCSVShoutsAboutRegisterProblems(t *testing.T) {
	r := fixture(t)
	first := scan(t, r, "LOT-1-M-01", "SHJ", "OP-01", later(0))
	if _, err := r.Correct(CorrectionRequest{Supersedes: first.Pays.ID, Pieces: 20, Reason: "a genuine recount"}, later(5)); err != nil {
		t.Fatalf("correct: %v", err)
	}
	r.Entries = r.Entries[1:] // remove the superseded entry, as a text editor would
	sheet, err := r.Payout(testShift, Filter{}, later(60))
	if err != nil {
		t.Fatalf("payout: %v", err)
	}
	if len(sheet.Problems) == 0 {
		t.Fatal("the sheet reports no problem with a damaged register")
	}
	body, err := PayoutCSV(sheet)
	if err != nil {
		t.Fatalf("csv: %v", err)
	}
	if !strings.Contains(body, "DO NOT PAY THIS SHEET") {
		t.Error("a damaged register exported a sheet that reads as payable")
	}
}

func TestReconciliationCSVListsTheGapsAndTheUnreadable(t *testing.T) {
	r := fixture(t)
	for _, op := range []string{"SHJ", "NKR", "SLA"} {
		scan(t, r, "LOT-1-M-01", op, "OP-01", later(0))
	}
	rec := r.Reconcile(Filter{})
	body, err := ReconciliationCSV(rec, r.Unit)
	if err != nil {
		t.Fatalf("csv: %v", err)
	}
	rows := readCSV(t, body)
	found := false
	for _, row := range rows {
		if len(row) > 8 && row[0] == "LOT-1-M-01" && row[7] == "NTS" {
			found = true
			if row[10] != "13.75" {
				t.Errorf("value at risk = %q, want \"13.75\"", row[10])
			}
		}
	}
	if !found {
		t.Errorf("the NTS gap is not in the export:\n%s", body)
	}
	if !strings.Contains(body, "NOT a finding that the work was not done") {
		t.Error("the export does not say what a gap means")
	}
}
