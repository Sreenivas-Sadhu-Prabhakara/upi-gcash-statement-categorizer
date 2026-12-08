package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/upi-gcash-statement-categorizer/internal/categorize"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "book.json"))
	if err != nil {
		t.Fatal(err)
	}
	var ui fs.FS = fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html><title>test</title>")}}
	return NewServer(store, ui)
}

func do(t *testing.T, s *Server, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func decode[T any](t *testing.T, w *httptest.ResponseRecorder, want int) T {
	t.Helper()
	if w.Code != want {
		t.Fatalf("status %d, want %d: %s", w.Code, want, w.Body.String())
	}
	var out T
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("response is not the expected JSON: %v\n%s", err, w.Body.String())
	}
	return out
}

// The example files that ship with the tool are the fixture for the
// end-to-end test, so a broken example cannot ship unnoticed.
func example(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("web", "examples", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestStateOnAFreshBook(t *testing.T) {
	s := newTestServer(t)
	state := decode[stateResponse](t, do(t, s, "GET", "/api/state", ""), http.StatusOK)
	if state.DataFile == "" {
		t.Error("the state does not say where the data file is")
	}
	if len(state.Categories) == 0 || len(state.Rules) == 0 || len(state.Kinds) != 4 {
		t.Errorf("fresh state looks wrong: %d categories, %d rules, %d kinds",
			len(state.Categories), len(state.Rules), len(state.Kinds))
	}
	if state.Transactions == nil || state.Review == nil || state.Summary.Heads == nil {
		t.Error("empty collections came back as null rather than as empty lists")
	}
	if state.Settings.FuzzyPercent != categorize.DefaultFuzzyPercent {
		t.Errorf("threshold = %d", state.Settings.FuzzyPercent)
	}
}

func TestIndexIsServed(t *testing.T) {
	w := do(t, newTestServer(t), "GET", "/", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "<title>") {
		t.Errorf("GET / = %d: %s", w.Code, w.Body.String())
	}
	if w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("the response headers are missing nosniff")
	}
}

// The whole working life of the tool, over HTTP: import a statement, see what
// wants review, correct one line, watch the rest follow, and export.
func TestImportCorrectExport(t *testing.T) {
	s := newTestServer(t)

	report := decode[categorize.ImportReport](t, do(t, s, "POST", "/api/import", example(t, "statement-in.csv")), http.StatusOK)
	if report.Added == 0 {
		t.Fatalf("the India example imported nothing: %+v", report)
	}
	if report.Mapping["date"] == "" {
		t.Errorf("no date column was recognised in the example: %+v", report.Mapping)
	}

	// Importing the same file again must change nothing.
	again := decode[categorize.ImportReport](t, do(t, s, "POST", "/api/import", example(t, "statement-in.csv")), http.StatusOK)
	if again.Added != 0 || again.Skipped != report.Added {
		t.Errorf("re-import added %d skipped %d, want 0 and %d", again.Added, again.Skipped, report.Added)
	}

	state := decode[stateResponse](t, do(t, s, "GET", "/api/state", ""), http.StatusOK)
	if state.Summary.Transactions != report.Added {
		t.Errorf("the summary counts %d rows, want %d", state.Summary.Transactions, report.Added)
	}
	if state.Summary.NeedsReview == 0 {
		t.Fatal("the example leaves nothing to review, so there is nothing to demonstrate a correction on")
	}
	if len(state.Review) != state.Summary.NeedsReview {
		t.Errorf("review has %d rows but the summary counts %d", len(state.Review), state.Summary.NeedsReview)
	}

	// Correct the biggest thing nobody categorised, and learn it.
	target := state.Review[0]
	body, err := json.Marshal(setCategoryRequest{ID: target.ID, Category: "Purchases", Learn: true})
	if err != nil {
		t.Fatal(err)
	}
	correction := decode[correctionResponse](t, do(t, s, "PUT", "/api/transaction", string(body)), http.StatusOK)
	if correction.Transaction.Source != categorize.SourceManual || correction.Transaction.Category != "Purchases" {
		t.Errorf("the correction did not take: %+v", correction.Transaction)
	}

	after := decode[stateResponse](t, do(t, s, "GET", "/api/state", ""), http.StatusOK)
	if after.Summary.NeedsReview >= state.Summary.NeedsReview {
		t.Errorf("review went from %d to %d", state.Summary.NeedsReview, after.Summary.NeedsReview)
	}
	if len(after.Learned) != 1 {
		t.Errorf("the tool learned %d payees from one correction, want 1", len(after.Learned))
	}

	// The exports.
	journal := do(t, s, "GET", "/api/journal.csv", "")
	if journal.Code != http.StatusOK {
		t.Fatalf("journal export = %d", journal.Code)
	}
	if got := journal.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/csv") {
		t.Errorf("journal content type = %q", got)
	}
	if !strings.Contains(journal.Header().Get("Content-Disposition"), "journal.csv") {
		t.Errorf("journal is not sent as a download: %q", journal.Header().Get("Content-Disposition"))
	}
	lines := strings.Count(strings.TrimSpace(journal.Body.String()), "\n")
	if lines != 2*report.Added {
		t.Errorf("the journal has %d lines after the header, want two per transaction (%d)", lines, 2*report.Added)
	}
	for _, path := range []string{"/api/transactions.csv", "/api/summary.csv"} {
		if w := do(t, s, "GET", path, ""); w.Code != http.StatusOK || w.Body.Len() == 0 {
			t.Errorf("GET %s = %d, %d bytes", path, w.Code, w.Body.Len())
		}
	}
}

// The Philippine example is month-first and in pesos, which is the other half
// of what the tool claims to read.
func TestPhilippineExample(t *testing.T) {
	s := newTestServer(t)
	report := decode[categorize.ImportReport](t, do(t, s, "POST", "/api/import", example(t, "statement-ph.csv")), http.StatusOK)
	if report.Added == 0 {
		t.Fatalf("the Philippines example imported nothing: %+v", report)
	}
	if report.Order != string(categorize.OrderMonthFirst) {
		t.Errorf("the example's dates were read as %q, want month-first", report.Order)
	}
	state := decode[stateResponse](t, do(t, s, "GET", "/api/state", ""), http.StatusOK)
	heads := map[string]bool{}
	for _, head := range state.Summary.Heads {
		heads[head.Category] = true
	}
	for _, want := range []string{"Electricity and Water", "Statutory Contributions"} {
		if !heads[want] {
			t.Errorf("nothing landed under %q; heads were %v", want, heads)
		}
	}
}

func TestRulesAndCategoriesOverHTTP(t *testing.T) {
	s := newTestServer(t)

	// A head of the owner's own, then a rule pointing at it.
	if w := do(t, s, "PUT", "/api/category", `{"oldName":"","name":"Tea and Snacks","kind":"expense"}`); w.Code != http.StatusOK {
		t.Fatalf("PUT category = %d: %s", w.Code, w.Body.String())
	}
	rule := decode[categorize.Rule](t, do(t, s, "PUT", "/api/rule",
		`{"id":0,"keyword":"chai point","direction":"out","category":"Tea and Snacks","starter":false}`), http.StatusOK)
	if rule.ID == 0 || rule.Keyword != "CHAI POINT" || rule.Starter {
		t.Errorf("saved rule = %+v", rule)
	}

	// It must actually categorise something.
	if w := do(t, s, "POST", "/api/import",
		"Date,Narration,Debit\n05-Jan-2026,UPI DR CHAI POINT BENGALURU,120.00\n"); w.Code != http.StatusOK {
		t.Fatalf("import = %d: %s", w.Code, w.Body.String())
	}
	state := decode[stateResponse](t, do(t, s, "GET", "/api/state", ""), http.StatusOK)
	if got := state.Transactions[0]; got.Category != "Tea and Snacks" || got.Source != categorize.SourceRule {
		t.Errorf("the owner's rule did not fire: %+v", got)
	}

	// Deleting the head takes the rule with it and frees the row.
	removal := decode[categorize.Removal](t, do(t, s, "DELETE", "/api/category?name=Tea%20and%20Snacks", ""), http.StatusOK)
	if removal.Rules != 1 || removal.Transactions != 1 {
		t.Errorf("removal = %+v, want one rule and one transaction", removal)
	}
	state = decode[stateResponse](t, do(t, s, "GET", "/api/state", ""), http.StatusOK)
	if state.Transactions[0].Category != "" {
		t.Errorf("the row kept a deleted head: %q", state.Transactions[0].Category)
	}

	// And a rule can be deleted on its own.
	rule = decode[categorize.Rule](t, do(t, s, "PUT", "/api/rule",
		`{"id":0,"keyword":"CHAI","direction":"out","category":"Miscellaneous Expenses","starter":false}`), http.StatusOK)
	if w := do(t, s, "DELETE", "/api/rule?id="+strconv.Itoa(rule.ID), ""); w.Code != http.StatusOK {
		t.Errorf("DELETE rule = %d: %s", w.Code, w.Body.String())
	}
}

func TestForgetAPayee(t *testing.T) {
	s := newTestServer(t)
	if w := do(t, s, "POST", "/api/import",
		"Date,Narration,Debit\n05-Jan-2026,NEFT ACME SUPPLIES INV 1,250.00\n19-Jan-2026,NEFT ACME SUPPLIES INV 2,150.00\n"); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	state := decode[stateResponse](t, do(t, s, "GET", "/api/state", ""), http.StatusOK)
	first := state.Transactions[0]
	if w := do(t, s, "PUT", "/api/transaction",
		`{"id":`+strconv.Itoa(first.ID)+`,"category":"Purchases","learn":true}`); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	state = decode[stateResponse](t, do(t, s, "GET", "/api/state", ""), http.StatusOK)
	if len(state.Learned) != 1 {
		t.Fatalf("learned %d payees", len(state.Learned))
	}
	learned := state.Learned[0]
	after := decode[stateResponse](t, do(t, s, "DELETE",
		"/api/learned?direction=out&vpa=&payee="+strings.ReplaceAll(learned.Payee, " ", "%20"), ""), http.StatusOK)
	if len(after.Learned) != 0 {
		t.Errorf("after forgetting, %d payees are still learned", len(after.Learned))
	}
	if w := do(t, s, "DELETE", "/api/learned?direction=sideways", ""); w.Code != http.StatusBadRequest {
		t.Errorf("a nonsense direction returned %d, want 400", w.Code)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	s := newTestServer(t)
	state := decode[stateResponse](t, do(t, s, "PUT", "/api/settings",
		`{"bankLedger":"Shop Current Account","company":"Sari-Sari Rosa","currency":"PHP","fuzzyPercent":80,"dayFirst":false}`), http.StatusOK)
	if state.Settings.BankLedger != "Shop Current Account" || state.Settings.Currency != "PHP" || state.Settings.FuzzyPercent != 80 {
		t.Errorf("settings did not round-trip: %+v", state.Settings)
	}
	if w := do(t, s, "PUT", "/api/settings",
		`{"bankLedger":"Bank","company":"","currency":"USD","fuzzyPercent":80,"dayFirst":true}`); w.Code != http.StatusBadRequest {
		t.Errorf("an unsupported currency returned %d, want 400", w.Code)
	}
}

func TestClearTransactionsKeepsWhatWasLearned(t *testing.T) {
	s := newTestServer(t)
	if w := do(t, s, "POST", "/api/import", example(t, "statement-in.csv")); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	state := decode[stateResponse](t, do(t, s, "GET", "/api/state", ""), http.StatusOK)
	if w := do(t, s, "PUT", "/api/transaction",
		`{"id":`+strconv.Itoa(state.Review[0].ID)+`,"category":"Purchases","learn":true}`); w.Code != http.StatusOK {
		t.Fatal(w.Body.String())
	}
	cleared := decode[map[string]int](t, do(t, s, "DELETE", "/api/transactions", ""), http.StatusOK)
	if cleared["removed"] == 0 {
		t.Error("nothing was cleared")
	}
	state = decode[stateResponse](t, do(t, s, "GET", "/api/state", ""), http.StatusOK)
	if len(state.Transactions) != 0 {
		t.Errorf("%d transactions survived the clear", len(state.Transactions))
	}
	if len(state.Learned) == 0 {
		t.Error("clearing the statement also forgot what had been learned, which it must not")
	}
}

func TestBadRequestsAreRefused(t *testing.T) {
	s := newTestServer(t)
	cases := []struct {
		name, method, target, body string
		want                       int
	}{
		{"an import that is not a statement", "POST", "/api/import", "hello\nthere\n", http.StatusBadRequest},
		{"an unknown field in the body", "PUT", "/api/settings", `{"bankLedger":"Bank","nonsense":1}`, http.StatusBadRequest},
		{"a correction to a row that is not there", "PUT", "/api/transaction", `{"id":999,"category":"Rent","learn":false}`, http.StatusBadRequest},
		{"a confirmation of a row that is not there", "POST", "/api/transaction/confirm", `{"id":999}`, http.StatusBadRequest},
		{"a rule id that is not a number", "DELETE", "/api/rule?id=abc", "", http.StatusBadRequest},
		{"a rule that does not exist", "DELETE", "/api/rule?id=99999", "", http.StatusNotFound},
		{"a head that does not exist", "DELETE", "/api/category?name=Nowhere", "", http.StatusBadRequest},
	}
	for _, c := range cases {
		if w := do(t, s, c.method, c.target, c.body); w.Code != c.want {
			t.Errorf("%s: %d, want %d (%s)", c.name, w.Code, c.want, strings.TrimSpace(w.Body.String()))
		}
	}
}

// A failed import still reports the column mapping, because that is what
// tells the owner why their file was not understood.
func TestFailedImportStillExplainsItself(t *testing.T) {
	s := newTestServer(t)
	w := do(t, s, "POST", "/api/import", "Date,Narration\n05-Jan-2026,no amount column here\n")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status %d", w.Code)
	}
	var out struct {
		Error  string                  `json:"error"`
		Report categorize.ImportReport `json:"report"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Error == "" || !strings.Contains(out.Error, "amount") {
		t.Errorf("the error does not say what was missing: %q", out.Error)
	}
	if out.Report.Warnings == nil {
		t.Error("the report came back without its warnings list")
	}
}
