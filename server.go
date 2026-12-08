package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/upi-gcash-statement-categorizer/internal/categorize"
)

// maxBodyBytes caps every request body. A year of a small shop's statement is
// well inside this; a file larger than it is almost certainly not a statement.
const maxBodyBytes = 8 << 20 // 8 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin: the interface is served from the binary and
// talks to /api on the same loopback address. There is no other origin
// involved and no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page in another
	// tab from reading somebody's bank statement.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/summary", s.handleSummary)
	s.mux.HandleFunc("GET /api/review", s.handleReview)
	s.mux.HandleFunc("GET /api/journal.csv", s.handleJournalCSV)
	s.mux.HandleFunc("GET /api/transactions.csv", s.handleTransactionsCSV)
	s.mux.HandleFunc("GET /api/summary.csv", s.handleSummaryCSV)

	s.mux.HandleFunc("POST /api/import", s.handleImport)
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
	s.mux.HandleFunc("PUT /api/category", s.handlePutCategory)
	s.mux.HandleFunc("DELETE /api/category", s.handleDeleteCategory)
	s.mux.HandleFunc("PUT /api/rule", s.handlePutRule)
	s.mux.HandleFunc("DELETE /api/rule", s.handleDeleteRule)
	s.mux.HandleFunc("PUT /api/transaction", s.handlePutTransactionCategory)
	s.mux.HandleFunc("POST /api/transaction/confirm", s.handleConfirm)
	s.mux.HandleFunc("DELETE /api/learned", s.handleForget)
	s.mux.HandleFunc("DELETE /api/transactions", s.handleClearTransactions)
}

// ---------- reads ----------

type kindInfo struct {
	Code  categorize.Kind `json:"code"`
	Label string          `json:"label"`
	Help  string          `json:"help"`
}

// kindHelp explains in the interface why a head's kind matters, because
// putting a cash withdrawal under "expense" is the mistake that makes a set
// of books wrong rather than merely untidy.
var kindHelp = []kindInfo{
	{categorize.Income, "Income", "money the business earned"},
	{categorize.Expense, "Expense", "money the business spent to earn it"},
	{categorize.BalanceSheet, "Balance sheet", "money that moved without being income or expense: drawings, capital, a loan, tax paid over"},
	{categorize.Contra, "Own money moved", "your own cash or another of your own accounts; not income, not expense"},
}

type stateResponse struct {
	DataFile     string                `json:"dataFile"`
	Settings     categorize.Settings   `json:"settings"`
	Categories   []categorize.Category `json:"categories"`
	Kinds        []kindInfo            `json:"kinds"`
	Rules        []categorize.Rule     `json:"rules"`
	Learned      []categorize.Learned  `json:"learned"`
	Transactions []categorize.Txn      `json:"transactions"`
	From         string                `json:"from"`
	To           string                `json:"to"`
	Summary      categorize.Summary    `json:"summary"`
	Review       []categorize.Txn      `json:"review"`
	Defaults     map[string]int        `json:"defaults"`
	Suspense     string                `json:"suspense"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	out := stateResponse{
		DataFile:     s.store.Path(),
		Kinds:        kindHelp,
		Categories:   []categorize.Category{},
		Rules:        []categorize.Rule{},
		Learned:      []categorize.Learned{},
		Transactions: []categorize.Txn{},
		Review:       []categorize.Txn{},
		Suspense:     categorize.SuspenseLedger,
		Defaults: map[string]int{
			"fuzzyPercent": categorize.DefaultFuzzyPercent,
			"fuzzyMin":     categorize.MinFuzzyPercent,
			"fuzzyMax":     categorize.MaxFuzzyPercent,
		},
	}
	s.store.Read(func(b *categorize.Book) {
		out.Settings = b.Settings
		out.Categories = append(out.Categories, b.Categories...)
		out.Rules = append(out.Rules, b.Rules...)
		out.Learned = append(out.Learned, b.Learned...)
		out.Transactions = append(out.Transactions, b.Transactions...)
		bookFrom, bookTo := b.Period()
		if from == "" {
			from = bookFrom
		}
		if to == "" {
			to = bookTo
		}
		out.From, out.To = from, to
		out.Summary = b.Summarise(from, to)
		out.Review = append(out.Review, b.Review(from, to)...)
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSummary(w http.ResponseWriter, r *http.Request) {
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	var out categorize.Summary
	s.store.Read(func(b *categorize.Book) { out = b.Summarise(from, to) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleReview(w http.ResponseWriter, r *http.Request) {
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	out := []categorize.Txn{}
	s.store.Read(func(b *categorize.Book) { out = append(out, b.Review(from, to)...) })
	writeJSON(w, http.StatusOK, out)
}

// csvDownload sends one of the exports. The status line goes out with the
// first byte, so a write that fails part-way can only stop; nothing is lost,
// because an export does not touch the data file.
func (s *Server) csvDownload(w http.ResponseWriter, r *http.Request, filename string,
	write func(*categorize.Book, io.Writer, string, string) error) {
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	s.store.Read(func(b *categorize.Book) { _ = write(b, w, from, to) })
}

func (s *Server) handleJournalCSV(w http.ResponseWriter, r *http.Request) {
	s.csvDownload(w, r, "journal.csv", func(b *categorize.Book, out io.Writer, from, to string) error {
		return b.WriteJournalCSV(out, from, to)
	})
}

func (s *Server) handleTransactionsCSV(w http.ResponseWriter, r *http.Request) {
	s.csvDownload(w, r, "categorised-transactions.csv", func(b *categorize.Book, out io.Writer, from, to string) error {
		return b.WriteTransactionsCSV(out, from, to)
	})
}

func (s *Server) handleSummaryCSV(w http.ResponseWriter, r *http.Request) {
	s.csvDownload(w, r, "heads-summary.csv", func(b *categorize.Book, out io.Writer, from, to string) error {
		return b.WriteSummaryCSV(out, from, to)
	})
}

// ---------- writes ----------

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("that file is too large to import: %w", err))
		return
	}
	var dayFirst bool
	s.store.Read(func(b *categorize.Book) { dayFirst = b.Settings.DayFirst })

	rows, report, err := categorize.ReadStatement(strings.NewReader(string(body)), dayFirst)
	if err != nil {
		// The report still carries the column mapping and the date order it
		// managed to work out, which is what tells the owner why it failed.
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error(), "report": report})
		return
	}
	if err := s.store.Write(func(b *categorize.Book) error {
		report = b.Merge(rows, report)
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in categorize.Settings
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(b *categorize.Book) error { return b.SetSettings(in) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

type putCategoryRequest struct {
	OldName string          `json:"oldName"`
	Name    string          `json:"name"`
	Kind    categorize.Kind `json:"kind"`
}

func (s *Server) handlePutCategory(w http.ResponseWriter, r *http.Request) {
	var in putCategoryRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(b *categorize.Book) error {
		return b.PutCategory(in.OldName, categorize.Category{Name: in.Name, Kind: in.Kind})
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

func (s *Server) handleDeleteCategory(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	var removal categorize.Removal
	if err := s.store.Write(func(b *categorize.Book) error {
		var err error
		removal, err = b.RemoveCategory(name)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, removal)
}

func (s *Server) handlePutRule(w http.ResponseWriter, r *http.Request) {
	var in categorize.Rule
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved categorize.Rule
	if err := s.store.Write(func(b *categorize.Book) error {
		var err error
		saved, err = b.PutRule(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteRule(w http.ResponseWriter, r *http.Request) {
	id, err := intParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(b *categorize.Book) error { return b.RemoveRule(id) }); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"removed": id})
}

type setCategoryRequest struct {
	ID       int    `json:"id"`
	Category string `json:"category"`
	Learn    bool   `json:"learn"`
}

type correctionResponse struct {
	Transaction categorize.Txn `json:"transaction"`
	AlsoSettled int            `json:"alsoSettled"`
}

func (s *Server) handlePutTransactionCategory(w http.ResponseWriter, r *http.Request) {
	var in setCategoryRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out correctionResponse
	if err := s.store.Write(func(b *categorize.Book) error {
		var err error
		out.Transaction, out.AlsoSettled, err = b.SetCategory(in.ID, in.Category, in.Learn)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleConfirm(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID int `json:"id"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out correctionResponse
	if err := s.store.Write(func(b *categorize.Book) error {
		var err error
		out.Transaction, out.AlsoSettled, err = b.Confirm(in.ID)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleForget(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	direction := categorize.Direction(query.Get("direction"))
	if direction != categorize.In && direction != categorize.Out {
		writeError(w, http.StatusBadRequest, fmt.Errorf("direction %q is not in or out", query.Get("direction")))
		return
	}
	if err := s.store.Write(func(b *categorize.Book) error {
		return b.Forget(direction, query.Get("vpa"), query.Get("payee"))
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	s.handleState(w, r)
}

// handleClearTransactions empties the statement rows and keeps the chart of
// accounts, the rules and everything learned, which is what starting the next
// period means. It cannot be undone: the data file is the only copy.
func (s *Server) handleClearTransactions(w http.ResponseWriter, r *http.Request) {
	removed := 0
	if err := s.store.Write(func(b *categorize.Book) error {
		removed = b.ClearTransactions()
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"removed": removed})
}

// ---------- plumbing ----------

func intParam(r *http.Request, name string) (int, error) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s=%q is not a number", name, raw)
	}
	return value, nil
}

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
