package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/artisan-payment-wage-ledger/internal/ledger"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large, and a payout file of a few thousand rows is well inside this.
const maxBodyBytes = 8 << 20 // 8 MiB

// Server wires the local web interface and the JSON API over one Store.
//
// Everything is same-origin: the interface is served out of the binary and
// talks to /api on the same loopback address. There is no other origin
// involved and no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux

	// The imported payout file lives here and not in the data file. It is
	// somebody's bank statement; this tool reads it, reconciles against it and
	// forgets it when the process stops. The register keeps only what the
	// treasurer confirmed by putting a reference on a payment line, which is
	// why reconciliation is recomputed from the file on every request rather
	// than cached: a reference typed in a moment ago has to count immediately.
	payoutMu       sync.RWMutex
	payouts        []ledger.Payout
	payoutWarnings []string
	payoutFile     string
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), payoutWarnings: []string{}}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page in another
	// tab from reading what a panel of artisans was paid.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/statement", s.handleStatement)
	s.mux.HandleFunc("GET /api/reconciliation", s.handleReconciliation)
	s.mux.HandleFunc("GET /api/classify-ref", s.handleClassifyRef)
	s.mux.HandleFunc("GET /api/extend", s.handleExtend)
	s.mux.HandleFunc("GET /api/ledger.csv", s.handleLedgerCSV)
	s.mux.HandleFunc("GET /api/panel.csv", s.handlePanelCSV)
	s.mux.HandleFunc("GET /api/statement.csv", s.handleStatementCSV)
	s.mux.HandleFunc("GET /api/reconciliation.csv", s.handleReconciliationCSV)

	s.mux.HandleFunc("PUT /api/artisan", s.handlePutArtisan)
	s.mux.HandleFunc("POST /api/artisan/panel", s.handleSetArtisanActive)
	s.mux.HandleFunc("POST /api/entry", s.handleAppendEntry)
	s.mux.HandleFunc("POST /api/reverse", s.handleReverse)
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
	s.mux.HandleFunc("POST /api/payouts.csv", s.handleImportPayouts)
	s.mux.HandleFunc("DELETE /api/payouts", s.handleForgetPayouts)
}

// ---------- reads ----------

type labelled struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

type stateResponse struct {
	Today      ledger.Date       `json:"today"`
	DataFile   string            `json:"dataFile"`
	Settings   ledger.Settings   `json:"settings"`
	Artisans   []ledger.Artisan  `json:"artisans"`
	Panel      []ledger.PanelRow `json:"panel"`
	Entries    int               `json:"entries"`
	Kinds      []labelled        `json:"kinds"`
	Units      []labelled        `json:"units"`
	Channels   []labelled        `json:"channels"`
	Currencies []labelled        `json:"currencies"`
	Symbol     string            `json:"symbol"`
	MinorName  string            `json:"minorName"`
	Payouts    payoutStatus      `json:"payouts"`
	Limits     limitsInfo        `json:"limits"`
	Notice     string            `json:"notice"`
	// LabelNotice is set when the saved withholding label names a replaced
	// section; NewLabel is the label the user can take instead.
	LabelNotice string `json:"labelNotice"`
	NewLabel    string `json:"newLabel"`
}

type payoutStatus struct {
	File     string   `json:"file"`
	Rows     int      `json:"rows"`
	Warnings []string `json:"warnings"`
}

type limitsInfo struct {
	WriteUpDays        int `json:"writeUpDays"`
	MaxWriteUpDays     int `json:"maxWriteUpDays"`
	MatchWindowDays    int `json:"matchWindowDays"`
	MaxMatchWindowDays int `json:"maxMatchWindowDays"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{
		Today:    ledger.Today(),
		DataFile: s.store.Path(),
		Artisans: []ledger.Artisan{},
		Panel:    []ledger.PanelRow{},
		Notice:   ledger.CheckTheNotification,
		Limits: limitsInfo{
			MaxWriteUpDays:     ledger.MaxWriteUpDays,
			MaxMatchWindowDays: ledger.MaxMatchWindowDays,
		},
	}
	for _, k := range ledger.AllKinds() {
		out.Kinds = append(out.Kinds, labelled{Code: string(k), Label: k.Label()})
	}
	for _, u := range ledger.AllUnits() {
		out.Units = append(out.Units, labelled{Code: string(u), Label: string(u)})
	}
	for _, c := range ledger.AllChannels() {
		out.Channels = append(out.Channels, labelled{Code: string(c), Label: c.Label()})
	}
	for _, c := range ledger.AllCurrencies() {
		out.Currencies = append(out.Currencies, labelled{Code: string(c), Label: c.Label()})
	}

	matched := s.matchedLines()
	var panelErr error
	s.store.Read(func(reg *ledger.Register) {
		out.Settings = reg.Settings
		out.LabelNotice, out.NewLabel = reg.Settings.Withholding.LabelNotice(ledger.Today()), ledger.ContractorLabel2025
		out.Artisans = append(out.Artisans, reg.Artisans...)
		out.Entries = len(reg.Entries)
		out.Symbol = reg.Settings.Currency.Symbol()
		out.MinorName = reg.Settings.Currency.MinorName()
		out.Limits.WriteUpDays = reg.Settings.WriteUpDays
		out.Limits.MatchWindowDays = reg.Settings.MatchWindowDays
		rows, err := reg.Panel(matched)
		if err != nil {
			panelErr = err
			return
		}
		out.Panel = append(out.Panel, rows...)
	})
	if panelErr != nil {
		writeError(w, http.StatusInternalServerError, panelErr)
		return
	}

	s.payoutMu.RLock()
	out.Payouts = payoutStatus{File: s.payoutFile, Rows: len(s.payouts), Warnings: s.payoutWarnings}
	s.payoutMu.RUnlock()
	if out.Payouts.Warnings == nil {
		out.Payouts.Warnings = []string{}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleStatement(w http.ResponseWriter, r *http.Request) {
	statement, err := s.statement(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, statement)
}

func (s *Server) statement(r *http.Request) (ledger.Statement, error) {
	query := r.URL.Query()
	code := strings.TrimSpace(query.Get("artisan"))
	if code == "" {
		return ledger.Statement{}, fmt.Errorf("say which artisan the statement is for")
	}
	from, err := ledger.ParseDate(query.Get("from"))
	if err != nil {
		return ledger.Statement{}, err
	}
	to, err := ledger.ParseDate(query.Get("to"))
	if err != nil {
		return ledger.Statement{}, err
	}
	if !from.Zero() && !to.Zero() && to.Before(from) {
		return ledger.Statement{}, fmt.Errorf("the window ends on %s, before it starts on %s", to, from)
	}
	matched := s.matchedRefs()

	var out ledger.Statement
	var buildErr error
	s.store.Read(func(reg *ledger.Register) {
		out, buildErr = reg.Statement(code, from, to, matched)
	})
	return out, buildErr
}

func (s *Server) handleReconciliation(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.reconcile())
}

// reconcile recomputes the reconciliation from the payout file that is loaded.
// It is cheap and it is always current, which matters because confirming a
// suggestion means typing a reference onto a payment line and expecting the
// screen to agree a second later.
func (s *Server) reconcile() ledger.Reconciliation {
	s.payoutMu.RLock()
	payouts := make([]ledger.Payout, len(s.payouts))
	copy(payouts, s.payouts)
	s.payoutMu.RUnlock()

	var out ledger.Reconciliation
	s.store.Read(func(reg *ledger.Register) { out = reg.Reconcile(payouts) })
	return out
}

func (s *Server) matchedLines() map[int]bool {
	out := map[int]bool{}
	for seq := range s.reconcile().MatchedSeqs {
		out[seq] = true
	}
	return out
}

func (s *Server) matchedRefs() map[int]string { return s.reconcile().MatchedSeqs }

func (s *Server) handleClassifyRef(w http.ResponseWriter, r *http.Request) {
	ref := r.URL.Query().Get("ref")
	shape := ledger.ClassifyRef(ref)
	writeJSON(w, http.StatusOK, map[string]any{
		"ref":        ledger.NormaliseRef(ref),
		"shape":      shape,
		"disclaimer": "this is an observation about the characters in the reference. The tool makes no network call and is connected to no payment system, so it cannot confirm that a reference exists or that money arrived.",
	})
}

// handleExtend prices a lot: rate times quantity, rounded in the one place
// that is tested. The interface asks for the figure rather than working it out,
// so there is no second copy of the rounding rule in JavaScript to drift out of
// step with the Go that the register actually posts — and no money arithmetic
// in a language whose only number is a binary float.
func (s *Server) handleExtend(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	rate, err := ledger.ParseMoney(query.Get("rate"))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("the rate: %w", err))
		return
	}
	qty, err := ledger.ParseQty(query.Get("qty"))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("the quantity: %w", err))
		return
	}
	amount, err := ledger.Extend(rate, qty)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rate": rate, "qty": qty, "amount": amount})
}

func (s *Server) handleLedgerCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="artisan-ledger.csv"`)
	// The status line goes out with the first byte, so a write that fails
	// part-way can only stop. Nothing is lost: an export does not touch the
	// data file and the treasurer downloads it again.
	s.store.Read(func(reg *ledger.Register) { _ = ledger.WriteLedgerCSV(w, reg) })
}

func (s *Server) handlePanelCSV(w http.ResponseWriter, r *http.Request) {
	matched := s.matchedLines()
	var rows []ledger.PanelRow
	var err error
	s.store.Read(func(reg *ledger.Register) { rows, err = reg.Panel(matched) })
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="artisan-panel.csv"`)
	_ = ledger.WritePanelCSV(w, rows)
}

func (s *Server) handleStatementCSV(w http.ResponseWriter, r *http.Request) {
	statement, err := s.statement(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition",
		fmt.Sprintf(`attachment; filename="statement-%s.csv"`, safeFilePart(statement.Artisan.Code)))
	_ = ledger.WriteStatementCSV(w, statement)
}

func (s *Server) handleReconciliationCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="reconciliation.csv"`)
	_ = ledger.WriteReconciliationCSV(w, s.reconcile())
}

// safeFilePart keeps a Content-Disposition filename to characters that cannot
// break out of the quoted string, whatever an artisan code holds.
func safeFilePart(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= '0' && r <= '9', r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r == '-', r == '_':
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "artisan"
	}
	return b.String()
}

// ---------- writes ----------

func (s *Server) handlePutArtisan(w http.ResponseWriter, r *http.Request) {
	var in ledger.Artisan
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved ledger.Artisan
	if err := s.store.Write(func(reg *ledger.Register) error {
		var err error
		saved, err = reg.PutArtisan(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleSetArtisanActive(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	code := strings.TrimSpace(query.Get("code"))
	active, err := strconv.ParseBool(strings.TrimSpace(query.Get("active")))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("say whether the artisan is on the panel: active=true or active=false"))
		return
	}
	if err := s.store.Write(func(reg *ledger.Register) error {
		return reg.SetArtisanActive(code, active)
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": ledger.NormaliseCode(code), "active": active})
}

// entryRequest takes every amount and quantity as a string.
//
// The browser never does arithmetic on money in this tool and never turns an
// amount into a JavaScript number, because a JavaScript number is a binary
// float and a wage that has been through one is no longer certain. The text
// the treasurer typed is sent as text and parsed once, here, into whole paise.
type entryRequest struct {
	Artisan string `json:"artisan"`
	Kind    string `json:"kind"`
	On      string `json:"on"`
	Note    string `json:"note"`
	Item    string `json:"item"`
	Unit    string `json:"unit"`
	Rate    string `json:"rate"`
	Qty     string `json:"qty"`
	Days    int    `json:"days"`
	Amount  string `json:"amount"`
	Ref     string `json:"ref"`
	Channel string `json:"channel"`
}

func (in entryRequest) entry() (ledger.Entry, error) {
	kind, err := ledger.ParseKind(in.Kind)
	if err != nil {
		return ledger.Entry{}, err
	}
	on, err := ledger.ParseDate(in.On)
	if err != nil {
		return ledger.Entry{}, err
	}
	rate, err := ledger.ParseMoney(in.Rate)
	if err != nil {
		return ledger.Entry{}, fmt.Errorf("the rate: %w", err)
	}
	qty, err := ledger.ParseQty(in.Qty)
	if err != nil {
		return ledger.Entry{}, fmt.Errorf("the quantity: %w", err)
	}
	amount, err := ledger.ParseMoney(in.Amount)
	if err != nil {
		return ledger.Entry{}, fmt.Errorf("the amount: %w", err)
	}
	unit, err := ledger.ParseUnit(in.Unit)
	if err != nil {
		return ledger.Entry{}, err
	}
	var channel ledger.Channel
	if kind == ledger.Payment {
		channel, err = ledger.ParseChannel(in.Channel)
		if err != nil {
			return ledger.Entry{}, err
		}
	}
	return ledger.Entry{
		Artisan: in.Artisan, Kind: kind, On: on, Note: in.Note, Item: in.Item,
		Unit: unit, Rate: rate, Qty: qty, Days: in.Days, Amount: amount,
		Ref: in.Ref, Channel: channel,
	}, nil
}

func (s *Server) handleAppendEntry(w http.ResponseWriter, r *http.Request) {
	var in entryRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	entry, err := in.entry()
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	today := ledger.Today()
	var saved ledger.Entry
	if err := s.store.Write(func(reg *ledger.Register) error {
		var err error
		saved, err = reg.Append(entry, today)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

type reverseRequest struct {
	Seq    int    `json:"seq"`
	Reason string `json:"reason"`
}

func (s *Server) handleReverse(w http.ResponseWriter, r *http.Request) {
	var in reverseRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	today := ledger.Today()
	var saved ledger.Entry
	if err := s.store.Write(func(reg *ledger.Register) error {
		var err error
		saved, err = reg.Reverse(in.Seq, in.Reason, today)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

type settingsRequest struct {
	Collective      string `json:"collective"`
	Currency        string `json:"currency"`
	WriteUpDays     int    `json:"writeUpDays"`
	MatchWindowDays int    `json:"matchWindowDays"`

	WithholdingActive bool   `json:"withholdingActive"`
	WithholdingLabel  string `json:"withholdingLabel"`
	WithholdingRate   string `json:"withholdingRate"`
	WithholdingPerPay string `json:"withholdingPerPayment"`
	WithholdingYear   string `json:"withholdingYearThreshold"`
	MinimumWageDaily  string `json:"minimumWageDaily"`
	MinimumWageSource string `json:"minimumWageSource"`
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in settingsRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	currency, err := ledger.ParseCurrency(in.Currency)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	// The withholding rate is typed as a percentage because that is how an
	// adviser quotes it, and held as basis points because 2.5% has to survive
	// the trip. "2.5" becomes 250.
	rate, err := ledger.ParseMoney(in.WithholdingRate)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("the withholding rate: %w", err))
		return
	}
	perPayment, err := ledger.ParseMoney(in.WithholdingPerPay)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("the per-payment threshold: %w", err))
		return
	}
	yearThreshold, err := ledger.ParseMoney(in.WithholdingYear)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("the year threshold: %w", err))
		return
	}
	dailyWage, err := ledger.ParseMoney(in.MinimumWageDaily)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("the daily minimum wage: %w", err))
		return
	}

	settings := ledger.Settings{
		Collective:      strings.TrimSpace(in.Collective),
		Currency:        currency,
		WriteUpDays:     in.WriteUpDays,
		MatchWindowDays: in.MatchWindowDays,
		Withholding: ledger.Withholding{
			Active:              in.WithholdingActive,
			Label:               strings.TrimSpace(in.WithholdingLabel),
			BasisPoints:         int64(rate),
			PerPaymentThreshold: perPayment,
			YearThreshold:       yearThreshold,
		},
		MinimumWage: ledger.MinimumWage{
			DailyRate: dailyWage,
			Source:    strings.TrimSpace(in.MinimumWageSource),
		},
	}
	if err := settings.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *ledger.Register) error {
		reg.Settings = settings
		reg.Normalise()
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.handleState(w, r)
}

type importResponse struct {
	Rows           int                   `json:"rows"`
	Warnings       []string              `json:"warnings"`
	Reconciliation ledger.Reconciliation `json:"reconciliation"`
}

func (s *Server) handleImportPayouts(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("that file is too large to import: %w", err))
		return
	}
	payouts, warnings, err := ledger.ReadPayoutCSV(strings.NewReader(string(body)))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if warnings == nil {
		warnings = []string{}
	}

	s.payoutMu.Lock()
	s.payouts = payouts
	s.payoutWarnings = warnings
	s.payoutFile = strings.TrimSpace(r.URL.Query().Get("name"))
	s.payoutMu.Unlock()

	writeJSON(w, http.StatusOK, importResponse{
		Rows: len(payouts), Warnings: warnings, Reconciliation: s.reconcile(),
	})
}

func (s *Server) handleForgetPayouts(w http.ResponseWriter, r *http.Request) {
	s.payoutMu.Lock()
	s.payouts, s.payoutWarnings, s.payoutFile = nil, []string{}, ""
	s.payoutMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"forgot": "the payout file"})
}

// ---------- plumbing ----------

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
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

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
