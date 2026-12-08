package categorize

import (
	"encoding/csv"
	"fmt"
	"io"
	"strings"
)

// Exports. Two sheets come out of the tool, both plain CSV with a header row,
// because that is what every accounting program and every accountant can read
// without a plug-in:
//
//   - the journal: two lines per transaction, a debit and a credit, which is
//     the shape a day book or voucher import expects;
//   - the transaction list: one line per statement row with the head the tool
//     gave it, how it got there and how sure it is, which is what somebody
//     reviews.
//
// shortcut: no Tally XML or QuickBooks IIF writer. The journal CSV is what
// those importers map from, and inventing a dialect of either format without
// testing against the real program would be a guess. Add one here if an
// accountant asks for it.

// Decimal prints an amount as a plain decimal with no sign, grouping or
// currency, for a spreadsheet to read back exactly. Amounts are held in whole
// paise or centavos, so this is exact: there is no rounding to do.
func Decimal(m Money) string {
	if m < 0 {
		m = -m
	}
	return fmt.Sprintf("%d.%02d", int64(m)/100, int64(m)%100)
}

// LedgerFor is the ledger name a transaction posts against: its head, or the
// suspense ledger when it has none, so that the journal still balances
// against the bank.
func LedgerFor(t Txn) string {
	if t.Category == "" {
		return SuspenseLedger
	}
	return t.Category
}

// WriteJournalCSV writes the period as double-entry lines. Money in is a
// debit to the bank and a credit to its head; money out is the reverse. Two
// lines always carry the same voucher number, so an importer groups them back
// into one voucher.
func (b *Book) WriteJournalCSV(w io.Writer, from, to string) error {
	out := csv.NewWriter(w)
	rows := [][]string{{"date", "voucher_no", "voucher_type", "ledger", "debit", "credit", "narration"}}
	for _, t := range b.Transactions {
		if !InPeriod(t.Date, from, to) {
			continue
		}
		voucher := fmt.Sprintf("%d", t.ID)
		narration := journalNarration(t)
		amount := Decimal(t.Amount)
		if t.Direction == In {
			rows = append(rows,
				[]string{t.Date, voucher, "Receipt", b.Settings.BankLedger, amount, "", narration},
				[]string{t.Date, voucher, "Receipt", LedgerFor(t), "", amount, narration})
			continue
		}
		rows = append(rows,
			[]string{t.Date, voucher, "Payment", LedgerFor(t), amount, "", narration},
			[]string{t.Date, voucher, "Payment", b.Settings.BankLedger, "", amount, narration})
	}
	return writeRows(out, rows)
}

// journalNarration is what goes in the voucher's narration: the statement's
// own words, with the reference appended when the bank gave one separately.
func journalNarration(t Txn) string {
	narration := strings.Join(strings.Fields(t.Description), " ")
	if t.Reference != "" && !strings.Contains(narration, t.Reference) {
		narration = strings.TrimSpace(narration + " [ref " + t.Reference + "]")
	}
	return narration
}

// WriteTransactionsCSV writes one line per statement row with what the tool
// made of it, for review and for the record of how a head was reached.
func (b *Book) WriteTransactionsCSV(w io.Writer, from, to string) error {
	out := csv.NewWriter(w)
	rows := [][]string{{"date", "id", "direction", "amount", "payee", "upi_id", "reference", "description", "category", "kind", "assigned_by", "confidence", "needs_review", "why"}}
	for _, t := range b.Transactions {
		if !InPeriod(t.Date, from, to) {
			continue
		}
		kind, _ := b.KindOf(t.Category)
		review := "no"
		if t.NeedsReview() {
			review = "yes"
		}
		rows = append(rows, []string{
			t.Date, fmt.Sprintf("%d", t.ID), string(t.Direction), Decimal(t.Amount),
			t.Payee, t.VPA, t.Reference, strings.Join(strings.Fields(t.Description), " "),
			t.Category, string(kind), string(t.Source), fmt.Sprintf("%d", t.Confidence),
			review, t.Why,
		})
	}
	return writeRows(out, rows)
}

// WriteSummaryCSV writes the period's heads with their totals, which is the
// sheet an owner hands over at the end of a quarter.
func (b *Book) WriteSummaryCSV(w io.Writer, from, to string) error {
	summary := b.Summarise(from, to)
	out := csv.NewWriter(w)
	rows := [][]string{{"kind", "category", "money_in", "money_out", "net", "transactions"}}
	for _, head := range summary.Heads {
		rows = append(rows, []string{
			string(head.Kind), head.Category, Decimal(head.In), Decimal(head.Out),
			signedDecimal(head.Net), fmt.Sprintf("%d", head.Count),
		})
	}
	if summary.UnassignedIn != 0 || summary.UnassignedOut != 0 {
		rows = append(rows, []string{"", SuspenseLedger, Decimal(summary.UnassignedIn),
			Decimal(summary.UnassignedOut), signedDecimal(summary.UnassignedIn - summary.UnassignedOut), ""})
	}
	rows = append(rows,
		[]string{"", "", "", "", "", ""},
		[]string{"total", "Income", Decimal(summary.Income), "", signedDecimal(summary.Income), ""},
		[]string{"total", "Expense", "", Decimal(summary.Expense), signedDecimal(-summary.Expense), ""},
		[]string{"total", "Profit before anything uncategorised", "", "", signedDecimal(summary.Profit), ""},
		[]string{"total", "Still to review", "", "", "", fmt.Sprintf("%d", summary.NeedsReview)},
	)
	return writeRows(out, rows)
}

func signedDecimal(m Money) string {
	if m < 0 {
		return "-" + Decimal(m)
	}
	return Decimal(m)
}

func writeRows(out *csv.Writer, rows [][]string) error {
	for _, row := range rows {
		for i := range row {
			row[i] = safeCell(row[i])
		}
	}
	if err := out.WriteAll(rows); err != nil {
		return err
	}
	return out.Error()
}

// safeCell stops a payee name such as "=HYPERLINK(...)" — which a narration
// can genuinely contain — from running as a formula when the export is opened
// in a spreadsheet.
func safeCell(s string) string {
	if s == "" || !strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return s
	}
	if cell, err := parseAmount(s); err == nil && !cell.empty && s[0] == '-' {
		return s // a negative number is a number
	}
	return "'" + s
}
