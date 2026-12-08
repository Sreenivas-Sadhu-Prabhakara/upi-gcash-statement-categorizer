package categorize

import (
	"strings"
	"testing"
)

// An Indian bank statement as one actually comes out: a preamble above the
// header, separate withdrawal and deposit columns, lakh grouping, a running
// balance, UPI and NEFT narrations, and a totals footer at the end.
const bankStatement = `Statement of account
Account Number: XXXXXXXX4321
Period: 01-Jan-2026 to 31-Jan-2026

Txn Date,Value Date,Narration,Chq/Ref No,Withdrawal Amt,Deposit Amt,Closing Balance
05-Jan-2026,05-Jan-2026,UPI/CR/403215678901/COUNTER SALE/ybl/customer@ybl/,403215678901,,"1,500.00","42,500.00"
06-Jan-2026,06-Jan-2026,NEFT CR-ICIC0000011-SWIGGY PAYOUT JAN W1,N012026001122,,"8,450.50","50,950.50"
10-Jan-2026,10-Jan-2026,UPI/DR/409915678222/SHREE PACKAGING/sbi/shreepack@sbi/Payment,409915678222,"4,500.00",,"46,450.50"
12-Jan-2026,12-Jan-2026,NEFT DR-HDFC0000099-RENT JANUARY 2026,N012026003344,"15,000.00",,"31,450.50"
15-Jan-2026,15-Jan-2026,ACH DR BESCOM ELECTRICITY BILL 0912345,ACH0099123,"2,340.00",,"29,110.50"
18-Jan-2026,18-Jan-2026,GST ON SMS CHARGES,,5.40,,"29,105.10"
20-Jan-2026,20-Jan-2026,ATM WDL 1234 MG ROAD BENGALURU,ATM778812,"5,000.00",,"24,105.10"
25-Jan-2026,25-Jan-2026,UPI/DR/411115678999/SHREE PACKAGING/sbi/shreepack@sbi/,411115678999,"3,200.00",,"20,905.10"
,,Total,,"30,045.40","9,950.50",
`

func TestReadBankStatement(t *testing.T) {
	rows, rep, err := ReadStatement(strings.NewReader(bankStatement), true)
	if err != nil {
		t.Fatalf("ReadStatement: %v", err)
	}
	if len(rows) != 8 {
		t.Fatalf("read %d rows, want 8 (the footer is skipped)", len(rows))
	}
	if rep.Mapping["narration"] != "Narration" || rep.Mapping["ref"] != "Chq/Ref No" {
		t.Errorf("mapping = %v, want Narration and Chq/Ref No recognised", rep.Mapping)
	}
	if rep.Mapping["debit"] != "Withdrawal Amt" || rep.Mapping["credit"] != "Deposit Amt" {
		t.Errorf("mapping = %v, want the withdrawal and deposit columns recognised", rep.Mapping)
	}
	if rep.Mapping["date"] != "Txn Date" {
		t.Errorf("date column = %q, want the transaction date, not the value date", rep.Mapping["date"])
	}
	if rep.Order != string(OrderClear) {
		t.Errorf("order = %q, want clear for named months", rep.Order)
	}

	first := rows[0]
	if first.Date != "2026-01-05" || first.Direction != In || first.Amount != 150000 {
		t.Errorf("first row = %+v, want 2026-01-05 in 1500.00", first)
	}
	if first.Balance == nil || *first.Balance != 4250000 {
		t.Errorf("first row balance = %v, want 42500.00", first.Balance)
	}
	if first.Reference != "403215678901" {
		t.Errorf("reference = %q", first.Reference)
	}

	packing := rows[2]
	if packing.Direction != Out || packing.Amount != 450000 {
		t.Errorf("packing row = %+v, want out 4500.00", packing)
	}
	if packing.VPA != "shreepack@sbi" {
		t.Errorf("packing row UPI ID = %q", packing.VPA)
	}

	charges := rows[5]
	if charges.Amount != 540 {
		t.Errorf("GST on SMS charges = %s, want 5.40", charges.Amount)
	}
}

// A one-column wallet export: GCash-style, month-first dates, a type column
// that says which way the money went, and a peso sign in the amount.
const walletStatement = `Date,Description,Reference No.,Type,Amount
01/15/2026,Received from JUAN DELA CRUZ 09171234567,2026011512345678,Cash In,"₱ 1,250.00"
01/16/2026,Pay Bills MERALCO 0912345678,2026011612345679,Payment,"₱ 2,500.00"
01/17/2026,Send Money to MARIA SANTOS 09181234567,2026011712345680,Transfer,₱ 800.00
01/18/2026,Pay QR LBC EXPRESS BRANCH 12,2026011812345681,Payment,₱ 160.00
01/20/2026,GCash Padala from TITA ROSA,2026012012345682,Cash In,"₱ 3,000.00"
`

func TestReadWalletStatement(t *testing.T) {
	rows, rep, err := ReadStatement(strings.NewReader(walletStatement), true)
	if err != nil {
		t.Fatalf("ReadStatement: %v", err)
	}
	if len(rows) != 5 {
		t.Fatalf("read %d rows, want 5", len(rows))
	}
	// "01/15/2026" can only be month-first, so the column overrides the
	// day-first setting that was passed in.
	if rep.Order != string(OrderMonthFirst) || rep.DayFirst {
		t.Errorf("order = %q dayFirst = %v, want month-first", rep.Order, rep.DayFirst)
	}
	if rows[0].Date != "2026-01-15" || rows[0].Direction != In || rows[0].Amount != 125000 {
		t.Errorf("first row = %+v, want 2026-01-15 in 1250.00", rows[0])
	}
	if rows[1].Direction != Out || rows[1].Amount != 250000 {
		t.Errorf("second row = %+v, want out 2500.00", rows[1])
	}
	if rows[2].Direction != Out {
		t.Errorf("Send Money read as %q, want out", rows[2].Direction)
	}
}

func TestReadStatementRefusesRubbish(t *testing.T) {
	cases := map[string]string{
		"an empty file":                  "",
		"no header":                      "some notes\nand more notes\n",
		"a header with no amount column": "Date,Narration\n05-Jan-2026,something\n",
	}
	for name, text := range cases {
		if _, _, err := ReadStatement(strings.NewReader(text), true); err == nil {
			t.Errorf("%s: ReadStatement accepted it", name)
		}
	}
}

// A date column that holds both 25/04 and 04/25 is not one format, and
// guessing either way would date half the file wrongly.
func TestReadStatementRefusesContradictoryDates(t *testing.T) {
	text := "Date,Narration,Amount\n25/04/2026,one,-100.00\n04/25/2026,two,-200.00\n"
	_, rep, err := ReadStatement(strings.NewReader(text), true)
	if err == nil {
		t.Fatal("a contradictory date column was accepted")
	}
	if rep.Order != string(OrderConflict) {
		t.Errorf("order = %q, want conflict", rep.Order)
	}
}

// A one-amount-column file with no sign, no Dr/Cr and no type column has to
// be read as money out, and the owner has to be told so.
func TestOneColumnWarnsAboutDirection(t *testing.T) {
	text := "Date,Particulars,Amount\n05-Jan-2026,CASH PURCHASE,500.00\n"
	rows, rep, err := ReadStatement(strings.NewReader(text), true)
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Direction != Out {
		t.Errorf("direction = %q, want out", rows[0].Direction)
	}
	if len(rep.Warnings) == 0 || !strings.Contains(rep.Warnings[0], "read as money out") {
		t.Errorf("warnings = %v, want one about the direction being assumed", rep.Warnings)
	}
}

func TestSkippedRowsAreWarnedAboutByLine(t *testing.T) {
	text := "Date,Narration,Debit,Credit\n05-Jan-2026,fine,100.00,\nnot a date,broken,100.00,\n07-Jan-2026,no amount,,\n"
	rows, rep, err := ReadStatement(strings.NewReader(text), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("read %d rows, want 1", len(rows))
	}
	if len(rep.Warnings) != 2 {
		t.Fatalf("warnings = %v, want 2", rep.Warnings)
	}
	if !strings.Contains(rep.Warnings[0], "line 3") {
		t.Errorf("warning does not name the line the owner would look at: %q", rep.Warnings[0])
	}
}

// Semicolon-separated files are common from European-style bank exports.
func TestSemicolonSeparated(t *testing.T) {
	text := "Date;Narration;Amount\n05-Jan-2026;RENT JANUARY;-15.000,00\n"
	// A decimal comma is not read as a decimal point: a comma is a thousands
	// separator everywhere in this tool, so this row is refused, not guessed.
	if _, _, err := ReadStatement(strings.NewReader(text), true); err == nil {
		t.Error("a decimal comma was silently accepted")
	}
	text = "Date;Narration;Amount\n05-Jan-2026;RENT JANUARY;-15000.00\n"
	rows, _, err := ReadStatement(strings.NewReader(text), true)
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Amount != 1500000 || rows[0].Direction != Out {
		t.Errorf("row = %+v, want out 15000.00", rows[0])
	}
}

// Re-importing an overlapping statement must not double the books.
func TestMergeIsIdempotent(t *testing.T) {
	b := New()
	rows, rep, err := ReadStatement(strings.NewReader(bankStatement), true)
	if err != nil {
		t.Fatal(err)
	}
	rep = b.Merge(rows, rep)
	if rep.Added != 8 || rep.Skipped != 0 {
		t.Fatalf("first import added %d skipped %d, want 8 and 0", rep.Added, rep.Skipped)
	}

	rows, rep2, err := ReadStatement(strings.NewReader(bankStatement), true)
	if err != nil {
		t.Fatal(err)
	}
	rep2 = b.Merge(rows, rep2)
	if rep2.Added != 0 || rep2.Skipped != 8 {
		t.Errorf("second import added %d skipped %d, want 0 and 8", rep2.Added, rep2.Skipped)
	}
	if len(b.Transactions) != 8 {
		t.Errorf("the book holds %d rows after two imports of the same file", len(b.Transactions))
	}
}

// Two genuinely different transactions of the same amount on the same day,
// with no reference, must both survive the de-duplication.
func TestMergeKeepsDistinctRows(t *testing.T) {
	b := New()
	text := "Date,Narration,Debit\n05-Jan-2026,UPI RAMESH KIRANA,250.00\n05-Jan-2026,UPI SURESH BAKERY,250.00\n"
	rows, rep, err := ReadStatement(strings.NewReader(text), true)
	if err != nil {
		t.Fatal(err)
	}
	if rep = b.Merge(rows, rep); rep.Added != 2 {
		t.Errorf("added %d rows, want 2", rep.Added)
	}
}

// Import and categorise end to end: the statement above should come out of a
// fresh book mostly assigned by the starter rules, with the counter sale and
// the packaging supplier left for a person.
func TestImportAndCategoriseEndToEnd(t *testing.T) {
	b := New()
	rows, rep, err := ReadStatement(strings.NewReader(bankStatement), true)
	if err != nil {
		t.Fatal(err)
	}
	b.Merge(rows, rep)

	want := map[string]string{
		"2026-01-06": "Sales",
		"2026-01-12": "Rent",
		"2026-01-15": "Electricity and Water",
		"2026-01-18": "Bank Charges",
		"2026-01-20": "Cash Withdrawn",
	}
	for _, txn := range b.Transactions {
		if expected, ok := want[txn.Date]; ok && txn.Category != expected {
			t.Errorf("%s %q went to %q, want %q (%s)", txn.Date, txn.Description, txn.Category, expected, txn.Why)
		}
	}
	summary := b.Summarise("", "")
	if summary.NeedsReview != 3 {
		t.Errorf("%d rows want review, want 3 (the counter sale and the two to the packaging supplier)", summary.NeedsReview)
	}

	// One correction on the packaging supplier settles the other.
	for _, txn := range b.Transactions {
		if txn.VPA == "shreepack@sbi" {
			if _, settled, err := b.SetCategory(txn.ID, "Packing Material", true); err != nil {
				t.Fatal(err)
			} else if settled != 1 {
				t.Errorf("the correction settled %d other rows, want 1", settled)
			}
			break
		}
	}
	if got := b.Summarise("", "").NeedsReview; got != 1 {
		t.Errorf("%d rows still want review, want 1", got)
	}
}
