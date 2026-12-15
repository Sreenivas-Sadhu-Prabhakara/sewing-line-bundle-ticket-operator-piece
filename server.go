package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/sewing-line-bundle-ticket-operator-piece/internal/bundles"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large; a style bill of a hundred operations is well inside this.
const maxBodyBytes = 2 << 20 // 2 MiB

// Server wires the local web interface and the JSON API over one Store.
//
// Everything is same-origin: the interface is served out of the binary and
// talks to /api on the same loopback address. There is no other origin and no
// outbound request of any kind — no telemetry, no update check, nothing.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	// now is the clock. The domain never reads the clock itself and never
	// takes a recording time from a request body, which is what makes
	// back-dating impossible rather than merely discouraged. Tests replace it.
	now func() time.Time
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), now: time.Now}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/wip", s.handleWIP)
	s.mux.HandleFunc("GET /api/payout", s.handlePayout)
	s.mux.HandleFunc("GET /api/payout.csv", s.handlePayoutCSV)
	s.mux.HandleFunc("GET /api/reconcile", s.handleReconcile)
	s.mux.HandleFunc("GET /api/reconcile.csv", s.handleReconcileCSV)
	s.mux.HandleFunc("GET /api/bundle", s.handleBundle)
	s.mux.HandleFunc("GET /api/operator", s.handleOperatorEarnings)
	s.mux.HandleFunc("GET /api/ticket.svg", s.handleTicketSVG)
	s.mux.HandleFunc("GET /api/tickets.svg", s.handleTicketSheetSVG)

	s.mux.HandleFunc("POST /api/scan", s.handleScan)
	s.mux.HandleFunc("POST /api/correction", s.handleCorrection)
	s.mux.HandleFunc("POST /api/not-done", s.handleNotDone)
	s.mux.HandleFunc("POST /api/style", s.handlePutStyle)
	s.mux.HandleFunc("POST /api/operator", s.handlePutOperator)
	s.mux.HandleFunc("POST /api/lot", s.handleIssue)
	s.mux.HandleFunc("POST /api/unit", s.handlePutUnit)
	s.mux.HandleFunc("POST /api/example", s.handleExample)
}

// ---------- reads ----------

type stateResponse struct {
	Today     bundles.Date       `json:"today"`
	DataFile  string             `json:"dataFile"`
	Unit      bundles.Unit       `json:"unit"`
	Markets   []marketInfo       `json:"markets"`
	Styles    []bundles.Style    `json:"styles"`
	Lots      []bundles.Lot      `json:"lots"`
	Bundles   []bundles.Bundle   `json:"bundles"`
	Operators []bundles.Operator `json:"operators"`
	Lines     []string           `json:"lines"`
	Shifts    []bundles.Date     `json:"shifts"`
	Entries   int                `json:"entries"`
	Problems  []bundles.Problem  `json:"problems"`
	Rounding  string             `json:"rounding"`
	Symbol    string             `json:"symbol"`
	MinorName string             `json:"minorName"`
}

type marketInfo struct {
	Code   bundles.Market `json:"code"`
	Label  string         `json:"label"`
	Symbol string         `json:"symbol"`
	Minor  string         `json:"minorName"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{
		Today:     bundles.NewDate(s.now().Year(), s.now().Month(), s.now().Day()),
		DataFile:  s.store.Path(),
		Styles:    []bundles.Style{},
		Lots:      []bundles.Lot{},
		Bundles:   []bundles.Bundle{},
		Operators: []bundles.Operator{},
		Lines:     []string{},
		Shifts:    []bundles.Date{},
		Rounding:  bundles.RoundingRule,
	}
	for _, m := range bundles.AllMarkets() {
		out.Markets = append(out.Markets, marketInfo{Code: m, Label: m.Label(), Symbol: m.Symbol(), Minor: m.MinorName()})
	}
	s.store.Read(func(register *bundles.Register) {
		out.Unit = register.Unit
		out.Styles = append(out.Styles, register.Styles...)
		out.Lots = append(out.Lots, register.Lots...)
		out.Bundles = append(out.Bundles, register.Bundles...)
		out.Operators = append(out.Operators, register.Operators...)
		out.Lines = append(out.Lines, register.Lines()...)
		out.Shifts = append(out.Shifts, register.Shifts()...)
		out.Entries = len(register.Entries)
		out.Problems = register.Verify()
		out.Symbol = register.Unit.Market.Symbol()
		out.MinorName = register.Unit.Market.MinorName()
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleWIP(w http.ResponseWriter, r *http.Request) {
	filter := filterParam(r)
	var out bundles.WIP
	s.store.Read(func(register *bundles.Register) {
		out = register.WorkInProgress(filter, s.now())
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) payoutSheet(r *http.Request) (bundles.PayoutSheet, error) {
	shift, err := bundles.ParseDate(r.URL.Query().Get("shift"))
	if err != nil {
		return bundles.PayoutSheet{}, err
	}
	if shift.Zero() {
		return bundles.PayoutSheet{}, fmt.Errorf("a payout sheet needs a shift date; pass ?shift=YYYY-MM-DD")
	}
	filter := filterParam(r)
	var sheet bundles.PayoutSheet
	var buildErr error
	s.store.Read(func(register *bundles.Register) {
		sheet, buildErr = register.Payout(shift, filter, s.now())
	})
	return sheet, buildErr
}

func (s *Server) handlePayout(w http.ResponseWriter, r *http.Request) {
	sheet, err := s.payoutSheet(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, sheet)
}

func (s *Server) handlePayoutCSV(w http.ResponseWriter, r *http.Request) {
	sheet, err := s.payoutSheet(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	body, err := bundles.PayoutCSV(sheet)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	// The filename carries the shift date and nothing about any person: an
	// operator's name or card number must never end up in a filename that
	// gets mailed around.
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"payout-%s.csv\"", sheet.ShiftDate))
	_, _ = io.WriteString(w, body)
}

func (s *Server) reconciliation(r *http.Request) (bundles.Reconciliation, bundles.Unit) {
	filter := filterParam(r)
	var rec bundles.Reconciliation
	var unit bundles.Unit
	s.store.Read(func(register *bundles.Register) {
		rec = register.Reconcile(filter)
		unit = register.Unit
	})
	return rec, unit
}

func (s *Server) handleReconcile(w http.ResponseWriter, r *http.Request) {
	rec, _ := s.reconciliation(r)
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleReconcileCSV(w http.ResponseWriter, r *http.Request) {
	rec, unit := s.reconciliation(r)
	body, err := bundles.ReconciliationCSV(rec, unit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=\"missed-scans.csv\"")
	_, _ = io.WriteString(w, body)
}

type bundleResponse struct {
	Bundle     bundles.Bundle   `json:"bundle"`
	Lot        bundles.Lot      `json:"lot"`
	Style      bundles.Style    `json:"style"`
	Operations []operationState `json:"operations"`
	Entries    []bundles.Entry  `json:"entries"`
	Flags      []bundles.Flag   `json:"flags"`
}

type operationState struct {
	Seq      int            `json:"seq"`
	Code     string         `json:"code"`
	Name     string         `json:"name"`
	RateText string         `json:"rateText"`
	State    string         `json:"state"`
	Entry    *bundles.Entry `json:"entry,omitempty"`
	Meaning  string         `json:"meaning"`
}

func (s *Server) handleBundle(w http.ResponseWriter, r *http.Request) {
	ticket := strings.TrimSpace(r.URL.Query().Get("ticket"))
	if ticket == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("pass ?ticket=<the code under the barcode>"))
		return
	}
	var out bundleResponse
	var lookupErr error
	s.store.Read(func(register *bundles.Register) {
		bundle, lot, style, err := register.StyleOfBundle(ticket)
		if err != nil {
			lookupErr = err
			return
		}
		out.Bundle, out.Lot, out.Style = bundle, lot, style
		out.Entries = register.EntriesFor(bundle.Ticket)
		out.Flags = register.BundleFlags(bundle.Ticket)
		for _, op := range style.Operations {
			state, entry := register.OperationState(bundle.Ticket, op.Code)
			row := operationState{Seq: op.Seq, Code: op.Code, Name: op.Name, RateText: op.Rate.PaiseString(), State: state}
			switch state {
			case bundles.StateRecorded:
				copied := entry
				row.Entry = &copied
				row.Meaning = "a scan stands for this operation and it is being paid"
			case bundles.StateNotDone:
				copied := entry
				row.Entry = &copied
				row.Meaning = "somebody has declared, with a reason, that this operation was not performed on this bundle"
			default:
				row.Meaning = "nothing has been recorded. This does NOT mean the work was not done — it may be work nobody scanned. It is unknown until somebody records a scan or declares the operation not done."
			}
			out.Operations = append(out.Operations, row)
		}
	})
	if lookupErr != nil {
		writeError(w, http.StatusNotFound, lookupErr)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type operatorEarningsResponse struct {
	Operator   bundles.Operator `json:"operator"`
	From       bundles.Date     `json:"from"`
	To         bundles.Date     `json:"to"`
	TotalMinor int64            `json:"totalMinor"`
	Pieces     int              `json:"pieces"`
	Lines      int              `json:"lines"`
	Note       string           `json:"note"`
}

func (s *Server) handleOperatorEarnings(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	if code == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("pass ?code=<operator code>"))
		return
	}
	from, err := bundles.ParseDate(r.URL.Query().Get("from"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	to, err := bundles.ParseDate(r.URL.Query().Get("to"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := operatorEarningsResponse{From: from, To: to}
	var readErr error
	s.store.Read(func(register *bundles.Register) {
		operator, ok := register.Operator(code)
		if !ok {
			readErr = fmt.Errorf("there is no operator %q in this register", code)
			return
		}
		out.Operator = operator
		out.TotalMinor, out.Pieces, out.Lines, readErr = register.OperatorEarnings(code, from, to)
	})
	if readErr != nil {
		writeError(w, http.StatusNotFound, readErr)
		return
	}
	if out.Lines == 0 {
		out.Note = "No paid entry was found for this operator in this window. That is not a finding that they earned nothing: it may be work that was never scanned. Check the missed-scan reconciliation before concluding anything from it."
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleTicketSVG(w http.ResponseWriter, r *http.Request) {
	ticket := strings.TrimSpace(r.URL.Query().Get("ticket"))
	var svg string
	var err error
	s.store.Read(func(register *bundles.Register) {
		svg, err = register.TicketSVG(ticket)
	})
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeSVG(w, svg)
}

func (s *Server) handleTicketSheetSVG(w http.ResponseWriter, r *http.Request) {
	lot := strings.TrimSpace(r.URL.Query().Get("lot"))
	size := strings.TrimSpace(r.URL.Query().Get("size"))
	var svg string
	var err error
	s.store.Read(func(register *bundles.Register) {
		svg, err = register.TicketSheetSVG(lot, size)
	})
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeSVG(w, svg)
}

// ---------- writes ----------

func (s *Server) handleScan(w http.ResponseWriter, r *http.Request) {
	var in bundles.ScanRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out bundles.ScanResult
	if err := s.store.Write(func(register *bundles.Register) error {
		var err error
		out, err = register.Scan(in, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	// A double scan and a conflict are answered with 200 and an outcome, not
	// with an error: nothing went wrong, the tool simply refused to pay the
	// same coupon twice, and the scanner has to read the message either way.
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCorrection(w http.ResponseWriter, r *http.Request) {
	var in bundles.CorrectionRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved bundles.Entry
	if err := s.store.Write(func(register *bundles.Register) error {
		var err error
		saved, err = register.Correct(in, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleNotDone(w http.ResponseWriter, r *http.Request) {
	var in bundles.NotDoneRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved bundles.Entry
	if err := s.store.Write(func(register *bundles.Register) error {
		var err error
		saved, err = register.DeclareNotDone(in, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handlePutStyle(w http.ResponseWriter, r *http.Request) {
	var in bundles.Style
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved bundles.Style
	if err := s.store.Write(func(register *bundles.Register) error {
		var err error
		saved, err = register.PutStyle(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handlePutOperator(w http.ResponseWriter, r *http.Request) {
	var in bundles.Operator
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved bundles.Operator
	if err := s.store.Write(func(register *bundles.Register) error {
		var err error
		saved, err = register.PutOperator(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleIssue(w http.ResponseWriter, r *http.Request) {
	var in bundles.IssueRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out bundles.IssueResult
	if err := s.store.Write(func(register *bundles.Register) error {
		var err error
		out, err = register.Issue(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type unitRequest struct {
	Name       string `json:"name"`
	Market     string `json:"market"`
	ShiftHours string `json:"shiftHours"`
}

func (s *Server) handlePutUnit(w http.ResponseWriter, r *http.Request) {
	var in unitRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	// The market comes out of a <select>. An unknown value is refused here
	// rather than defaulting to India, because a select that submits its own
	// label text is a trap this catalog has already fallen into.
	market, err := bundles.ParseMarket(in.Market)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(register *bundles.Register) error {
		register.Unit = bundles.Unit{
			Name:       strings.TrimSpace(in.Name),
			Market:     market,
			ShiftHours: strings.TrimSpace(in.ShiftHours),
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.handleState(w, r)
}

func (s *Server) handleExample(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Write(func(register *bundles.Register) error {
		now := s.now()
		return register.LoadExample(bundles.NewDate(now.Year(), now.Month(), now.Day()), now)
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

// ---------- plumbing ----------

func filterParam(r *http.Request) bundles.Filter {
	q := r.URL.Query()
	return bundles.Filter{
		Line:  strings.TrimSpace(q.Get("line")),
		Lot:   strings.TrimSpace(q.Get("lot")),
		Style: strings.TrimSpace(q.Get("style")),
	}
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	// Unknown fields are refused rather than ignored. It is also what stops a
	// request from smuggling in a recordedAt or an id: neither is a field on
	// any request type, so sending one is an error rather than a back-dated
	// entry.
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeSVG(w http.ResponseWriter, svg string) {
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	_, _ = io.WriteString(w, svg)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
