package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/sewing-line-bundle-ticket-operator-piece/internal/bundles"
)

var serverNow = time.Date(2026, time.December, 1, 9, 0, 0, 0, time.UTC)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "data.json"))
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	ui := fs.FS(fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html><title>t</title>")}})
	s := NewServer(store, ui)
	tick := 0
	s.now = func() time.Time {
		tick++
		return serverNow.Add(time.Duration(tick) * time.Second)
	}
	return s
}

func do(t *testing.T, s *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		reader = strings.NewReader(string(raw))
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, target, reader)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decoding %s: %v", rec.Body.String(), err)
	}
	return out
}

func seed(t *testing.T, s *Server) {
	t.Helper()
	if rec := do(t, s, "POST", "/api/example", nil); rec.Code != http.StatusOK {
		t.Fatalf("example: %d %s", rec.Code, rec.Body.String())
	}
}

func TestStateAndExample(t *testing.T) {
	s := newTestServer(t)
	rec := do(t, s, "GET", "/api/state", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("state: %d", rec.Code)
	}
	empty := decode[map[string]any](t, rec)
	if len(empty["styles"].([]any)) != 0 {
		t.Error("a fresh register is not empty")
	}

	seed(t, s)
	state := decode[map[string]any](t, do(t, s, "GET", "/api/state", nil))
	if len(state["styles"].([]any)) != 1 {
		t.Error("the worked example did not load")
	}
	if len(state["bundles"].([]any)) != 10 {
		t.Errorf("%d bundles, want 10 (72+100+48 pieces at 24 a bundle)", len(state["bundles"].([]any)))
	}
	if state["rounding"] == "" {
		t.Error("the interface is not told the rounding rule")
	}
	// Loading it twice must not scribble over a register that now has data.
	if rec := do(t, s, "POST", "/api/example", nil); rec.Code == http.StatusOK {
		t.Error("the worked example loaded over an existing register")
	}
}

// A double scan answers 200 with an outcome, not an error: nothing went wrong,
// the tool simply refused to pay twice, and the scanner has to read the
// message in both cases.
func TestScanOverHTTPIsIdempotentAndSaysWhy(t *testing.T) {
	s := newTestServer(t)
	seed(t, s)
	body := map[string]any{"ticket": "LOT-1001-M-01", "opCode": "SHJ", "operator": "OP-01", "shiftDate": "2026-12-01"}

	first := decode[bundles.ScanResult](t, do(t, s, "POST", "/api/scan", body))
	if first.Outcome != bundles.OutcomeRecorded {
		t.Fatalf("first outcome = %q", first.Outcome)
	}
	rec := do(t, s, "POST", "/api/scan", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("a double scan returned %d; it is not an error, it is an outcome", rec.Code)
	}
	second := decode[bundles.ScanResult](t, rec)
	if second.Outcome != bundles.OutcomeAlreadyRecorded {
		t.Errorf("second outcome = %q, want %q", second.Outcome, bundles.OutcomeAlreadyRecorded)
	}
	if second.Pays.ID != first.Pays.ID {
		t.Errorf("the second scan pays entry #%d, want #%d", second.Pays.ID, first.Pays.ID)
	}

	other := map[string]any{"ticket": "LOT-1001-M-01", "opCode": "SHJ", "operator": "OP-02", "shiftDate": "2026-12-01"}
	third := decode[bundles.ScanResult](t, do(t, s, "POST", "/api/scan", other))
	if third.Outcome != bundles.OutcomeClaimedByAnother {
		t.Errorf("third outcome = %q, want %q", third.Outcome, bundles.OutcomeClaimedByAnother)
	}
	if !strings.Contains(third.Message, "OP-01") {
		t.Errorf("the loser is not told who holds it: %q", third.Message)
	}
}

// A request cannot carry a recording time or an entry id, because neither is a
// field on any request type and unknown fields are refused. That is what makes
// back-dating impossible rather than merely discouraged.
func TestARequestCannotSmuggleInARecordingTimeOrAnID(t *testing.T) {
	s := newTestServer(t)
	seed(t, s)
	for _, body := range []map[string]any{
		{"ticket": "LOT-1001-M-01", "opCode": "SHJ", "operator": "OP-01", "shiftDate": "2026-12-01", "recordedAt": "2001-01-01T00:00:00Z"},
		{"ticket": "LOT-1001-M-01", "opCode": "SHJ", "operator": "OP-01", "shiftDate": "2026-12-01", "id": 99},
		{"ticket": "LOT-1001-M-01", "opCode": "SHJ", "operator": "OP-01", "shiftDate": "2026-12-01", "kind": "correction"},
	} {
		rec := do(t, s, "POST", "/api/scan", body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("a request carrying %v returned %d, want 400", body, rec.Code)
		}
	}
	// And a future shift date is refused too.
	rec := do(t, s, "POST", "/api/scan", map[string]any{"ticket": "LOT-1001-M-01", "opCode": "SHJ", "operator": "OP-01", "shiftDate": "2030-01-01"})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("a future shift returned %d, want 400", rec.Code)
	}
}

func TestCorrectionAndPayoutOverHTTP(t *testing.T) {
	s := newTestServer(t)
	seed(t, s)
	first := decode[bundles.ScanResult](t, do(t, s, "POST", "/api/scan",
		map[string]any{"ticket": "LOT-1001-M-01", "opCode": "SHJ", "operator": "OP-01", "shiftDate": "2026-12-01"}))

	rec := do(t, s, "POST", "/api/correction", map[string]any{"supersedes": first.Pays.ID, "pieces": 20, "reason": "four pieces short in the bundle"})
	if rec.Code != http.StatusOK {
		t.Fatalf("correction: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(t, s, "POST", "/api/correction", map[string]any{"supersedes": first.Pays.ID, "pieces": 10, "reason": "a second bite at it"}); rec.Code != http.StatusBadRequest {
		t.Errorf("a forked correction returned %d, want 400", rec.Code)
	}

	sheet := decode[bundles.PayoutSheet](t, do(t, s, "GET", "/api/payout?shift=2026-12-01", nil))
	// 20 pieces at 37.5 paise = 750.
	if sheet.TotalMinor != 750 {
		t.Errorf("sheet total = %d paise, want 750", sheet.TotalMinor)
	}
	if !sheet.Reconciles {
		t.Error("the sheet does not reconcile")
	}
	if rec := do(t, s, "GET", "/api/payout", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("a payout with no shift date returned %d, want 400", rec.Code)
	}
}

// Trap 9: an operator's name or card number must never reach a filename that
// gets mailed around.
func TestPayoutCSVFilenameCarriesNoPersonalIdentifier(t *testing.T) {
	s := newTestServer(t)
	seed(t, s)
	do(t, s, "POST", "/api/scan", map[string]any{"ticket": "LOT-1001-M-01", "opCode": "SHJ", "operator": "OP-01", "shiftDate": "2026-12-01"})
	rec := do(t, s, "GET", "/api/payout.csv?shift=2026-12-01", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("csv: %d %s", rec.Code, rec.Body.String())
	}
	disposition := rec.Header().Get("Content-Disposition")
	if disposition != `attachment; filename="payout-2026-12-01.csv"` {
		t.Errorf("Content-Disposition = %q", disposition)
	}
	for _, identifier := range []string{"OP-01", "Operator"} {
		if strings.Contains(disposition, identifier) {
			t.Errorf("the filename carries %q", identifier)
		}
	}
	if !strings.Contains(rec.Body.String(), "OP-01") {
		t.Error("the sheet itself should name the operator; it is the file that must not")
	}
}

func TestBundleViewSeparatesUnknownFromNotDone(t *testing.T) {
	s := newTestServer(t)
	seed(t, s)
	do(t, s, "POST", "/api/scan", map[string]any{"ticket": "LOT-1001-M-01", "opCode": "SHJ", "operator": "OP-01", "shiftDate": "2026-12-01"})
	if rec := do(t, s, "POST", "/api/not-done", map[string]any{
		"ticket": "LOT-1001-M-01", "opCode": "NKR", "by": "OP-03",
		"reason": "no rib on this size", "shiftDate": "2026-12-01",
	}); rec.Code != http.StatusOK {
		t.Fatalf("not-done: %d %s", rec.Code, rec.Body.String())
	}

	out := decode[struct {
		Operations []struct {
			Code    string `json:"code"`
			State   string `json:"state"`
			Meaning string `json:"meaning"`
		} `json:"operations"`
	}](t, do(t, s, "GET", "/api/bundle?ticket=LOT-1001-M-01", nil))

	states := map[string]string{}
	meanings := map[string]string{}
	for _, op := range out.Operations {
		states[op.Code] = op.State
		meanings[op.Code] = op.Meaning
	}
	if states["SHJ"] != bundles.StateRecorded {
		t.Errorf("SHJ = %q", states["SHJ"])
	}
	if states["NKR"] != bundles.StateNotDone {
		t.Errorf("NKR = %q", states["NKR"])
	}
	if states["NTS"] != bundles.StateUnknown {
		t.Errorf("NTS = %q", states["NTS"])
	}
	if !strings.Contains(meanings["NTS"], "does NOT mean the work was not done") {
		t.Errorf("the unknown state is not explained: %q", meanings["NTS"])
	}
	if rec := do(t, s, "GET", "/api/bundle?ticket=NOPE", nil); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown ticket returned %d, want 404", rec.Code)
	}
}

func TestTicketSVGIsServedAsAnImage(t *testing.T) {
	s := newTestServer(t)
	seed(t, s)
	rec := do(t, s, "GET", "/api/ticket.svg?ticket=LOT-1001-M-01", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("ticket: %d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "image/svg+xml") {
		t.Errorf("Content-Type = %q", got)
	}
	if !strings.Contains(rec.Body.String(), "LOT-1001-M-01") {
		t.Error("the ticket does not carry its own code")
	}
	if rec := do(t, s, "GET", "/api/tickets.svg?lot=LOT-1001&size=M", nil); rec.Code != http.StatusOK {
		t.Errorf("ticket sheet: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(t, s, "GET", "/api/ticket.svg?ticket=NOPE", nil); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown ticket returned %d, want 404", rec.Code)
	}
}

// Trap 12: the market comes out of a <select>, and a select that submits its
// own label text must be refused rather than defaulting to one of the two.
func TestAnUnknownMarketIsRefusedRatherThanDefaulted(t *testing.T) {
	s := newTestServer(t)
	for _, market := range []string{"", "— choose —", "India", "US"} {
		rec := do(t, s, "POST", "/api/unit", map[string]any{"name": "Unit", "market": market, "shiftHours": "8"})
		if rec.Code != http.StatusBadRequest {
			t.Errorf("market %q returned %d, want 400", market, rec.Code)
		}
	}
	if rec := do(t, s, "POST", "/api/unit", map[string]any{"name": "Unit", "market": "PH", "shiftHours": "8"}); rec.Code != http.StatusOK {
		t.Errorf("a good market returned %d", rec.Code)
	}
	state := decode[map[string]any](t, do(t, s, "GET", "/api/state", nil))
	if state["minorName"] != "centavos" {
		t.Errorf("minorName = %v, want centavos", state["minorName"])
	}
}

func TestReconcileAndWIPOverHTTP(t *testing.T) {
	s := newTestServer(t)
	seed(t, s)
	for _, op := range []string{"SHJ", "NKR", "SLA"} { // NTS skipped
		do(t, s, "POST", "/api/scan", map[string]any{"ticket": "LOT-1001-M-01", "opCode": op, "operator": "OP-01", "shiftDate": "2026-12-01"})
	}
	rec := decode[bundles.Reconciliation](t, do(t, s, "GET", "/api/reconcile", nil))
	if len(rec.Rows) != 1 || rec.Rows[0].OpCode != "NTS" {
		t.Errorf("reconciliation = %+v, want one NTS row", rec.Rows)
	}
	csv := do(t, s, "GET", "/api/reconcile.csv", nil)
	if csv.Code != http.StatusOK || !strings.Contains(csv.Body.String(), "NTS") {
		t.Errorf("reconcile.csv: %d", csv.Code)
	}

	wip := decode[bundles.WIP](t, do(t, s, "GET", "/api/wip?line=LINE-A", nil))
	if len(wip.Styles) != 1 {
		t.Fatalf("%d styles in WIP, want 1", len(wip.Styles))
	}
	for _, op := range wip.Styles[0].Operations {
		if op.Code == "NTS" && op.BundlesNotRecorded != 10 {
			t.Errorf("NTS not recorded on %d bundles, want 10", op.BundlesNotRecorded)
		}
	}
}

func TestOperatorEarningsSaysNothingRecordedRatherThanNought(t *testing.T) {
	s := newTestServer(t)
	seed(t, s)
	out := decode[map[string]any](t, do(t, s, "GET", "/api/operator?code=OP-04", nil))
	if fmt.Sprint(out["totalMinor"]) != "0" {
		t.Fatalf("totalMinor = %v", out["totalMinor"])
	}
	note, _ := out["note"].(string)
	if !strings.Contains(note, "not a finding that they earned nothing") {
		t.Errorf("the note reads as nought earned: %q", note)
	}
	if rec := do(t, s, "GET", "/api/operator?code=NOBODY", nil); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown operator returned %d, want 404", rec.Code)
	}
}

func TestTheInterfaceIsServedAndHeadersAreSet(t *testing.T) {
	s := newTestServer(t)
	rec := do(t, s, "GET", "/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("index: %d", rec.Code)
	}
	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "no-referrer",
		"Cache-Control":          "no-store",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
}
