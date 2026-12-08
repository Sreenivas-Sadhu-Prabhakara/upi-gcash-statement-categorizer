package categorize

import (
	"encoding/csv"
	"strings"
	"testing"
)

func exported(t *testing.T, write func(*strings.Builder) error) [][]string {
	t.Helper()
	var buf strings.Builder
	if err := write(&buf); err != nil {
		t.Fatalf("export: %v", err)
	}
	rows, err := csv.NewReader(strings.NewReader(buf.String())).ReadAll()
	if err != nil {
		t.Fatalf("the export is not readable as CSV: %v", err)
	}
	return rows
}

func importedBook(t *testing.T) *Book {
	t.Helper()
	b := New()
	rows, rep, err := ReadStatement(strings.NewReader(bankStatement), true)
	if err != nil {
		t.Fatal(err)
	}
	b.Merge(rows, rep)
	return b
}

// The journal is the export an accounting program reads, so the one thing it
// must never do is fail to balance.
func TestJournalBalances(t *testing.T) {
	b := importedBook(t)
	rows := exported(t, func(buf *strings.Builder) error { return b.WriteJournalCSV(buf, "", "") })
	if len(rows) != 1+2*len(b.Transactions) {
		t.Fatalf("the journal has %d lines, want a header and two per transaction", len(rows))
	}

	var debits, credits Money
	vouchers := map[string]int{}
	for _, row := range rows[1:] {
		for _, pair := range []struct {
			text  string
			total *Money
		}{{row[4], &debits}, {row[5], &credits}} {
			if pair.text == "" {
				continue
			}
			cell, err := parseAmount(pair.text)
			if err != nil {
				t.Fatalf("the journal wrote %q, which is not an amount: %v", pair.text, err)
			}
			*pair.total += cell.value
		}
		vouchers[row[1]]++
	}
	if debits != credits {
		t.Errorf("debits %s do not equal credits %s", debits, credits)
	}
	if debits == 0 {
		t.Error("the journal is empty")
	}
	for voucher, lines := range vouchers {
		if lines != 2 {
			t.Errorf("voucher %s has %d lines, want 2", voucher, lines)
		}
	}
}

// An uncategorised row still has to post somewhere, or the journal would not
// balance against the bank. It goes to Suspense, by that name.
func TestUncategorisedPostsToSuspense(t *testing.T) {
	b := importedBook(t)
	rows := exported(t, func(buf *strings.Builder) error { return b.WriteJournalCSV(buf, "", "") })
	found := false
	for _, row := range rows[1:] {
		if row[3] == SuspenseLedger {
			found = true
		}
	}
	if !found {
		t.Error("nothing posted to Suspense, though three rows are uncategorised")
	}
}

func TestJournalSidesAreTheRightWayRound(t *testing.T) {
	b := New()
	seed(b,
		Txn{Date: "2026-01-06", Description: "NEFT CR SWIGGY PAYOUT", Direction: In, Amount: 845050},
		Txn{Date: "2026-01-12", Description: "NEFT RENT JANUARY", Direction: Out, Amount: 1500000},
	)
	rows := exported(t, func(buf *strings.Builder) error { return b.WriteJournalCSV(buf, "", "") })
	// money in: the bank is debited, the income head credited
	if rows[1][2] != "Receipt" || rows[1][3] != b.Settings.BankLedger || rows[1][4] != "8450.50" {
		t.Errorf("receipt line 1 = %v", rows[1])
	}
	if rows[2][3] != "Sales" || rows[2][5] != "8450.50" {
		t.Errorf("receipt line 2 = %v", rows[2])
	}
	// money out: the expense head is debited, the bank credited
	if rows[3][2] != "Payment" || rows[3][3] != "Rent" || rows[3][4] != "15000.00" {
		t.Errorf("payment line 1 = %v", rows[3])
	}
	if rows[4][3] != b.Settings.BankLedger || rows[4][5] != "15000.00" {
		t.Errorf("payment line 2 = %v", rows[4])
	}
}

func TestExportsRespectThePeriod(t *testing.T) {
	b := New()
	seed(b,
		Txn{Date: "2026-01-12", Description: "NEFT RENT JANUARY", Direction: Out, Amount: 1500000},
		Txn{Date: "2026-02-12", Description: "NEFT RENT FEBRUARY", Direction: Out, Amount: 1500000},
	)
	rows := exported(t, func(buf *strings.Builder) error {
		return b.WriteTransactionsCSV(buf, "2026-01-01", "2026-01-31")
	})
	if len(rows) != 2 {
		t.Fatalf("the list has %d lines, want a header and January only", len(rows))
	}
	if !strings.HasPrefix(rows[1][0], "2026-01") {
		t.Errorf("the one line exported is dated %q", rows[1][0])
	}
}

func TestTransactionsExportCarriesTheReasoning(t *testing.T) {
	b := importedBook(t)
	rows := exported(t, func(buf *strings.Builder) error { return b.WriteTransactionsCSV(buf, "", "") })
	header := strings.Join(rows[0], ",")
	for _, column := range []string{"category", "kind", "assigned_by", "confidence", "needs_review", "why"} {
		if !strings.Contains(header, column) {
			t.Errorf("the export has no %q column: %s", column, header)
		}
	}
	reviewed := 0
	for _, row := range rows[1:] {
		if row[12] == "yes" {
			reviewed++
		}
	}
	if reviewed != 3 {
		t.Errorf("%d rows are marked as wanting review, want 3", reviewed)
	}
}

func TestSummaryExport(t *testing.T) {
	b := importedBook(t)
	rows := exported(t, func(buf *strings.Builder) error { return b.WriteSummaryCSV(buf, "", "") })
	text := ""
	for _, row := range rows {
		text += strings.Join(row, ",") + "\n"
	}
	for _, want := range []string{"Rent", "Electricity and Water", SuspenseLedger, "Profit before anything uncategorised"} {
		if !strings.Contains(text, want) {
			t.Errorf("the summary does not mention %q:\n%s", want, text)
		}
	}
}

// A narration can contain anything, including something a spreadsheet would
// run as a formula.
func TestFormulaInjectionIsNeutralised(t *testing.T) {
	b := New()
	seed(b, Txn{Date: "2026-01-05", Description: `=HYPERLINK("http://evil.example","CLICK")`, Direction: Out, Amount: 50000})
	rows := exported(t, func(buf *strings.Builder) error { return b.WriteTransactionsCSV(buf, "", "") })
	narration := rows[1][7]
	if !strings.HasPrefix(narration, "'") {
		t.Errorf("the description went out as %q, which a spreadsheet would run", narration)
	}
	if got := safeCell("-500.00"); got != "-500.00" {
		t.Errorf("safeCell quoted a negative number: %q", got)
	}
}
