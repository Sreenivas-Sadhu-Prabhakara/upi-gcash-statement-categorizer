package categorize

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
)

// Statement import. The approach here is the one used by PayMatch, the
// reconciliation tool in the same collection: find the header row under
// whatever preamble the bank printed, recognise columns by their names, and
// skip an unreadable row with a warning naming its line rather than refusing
// the whole file.

// role is what a statement column holds.
type role string

const (
	rDate    role = "date"
	rCredit  role = "credit"
	rDebit   role = "debit"
	rAmount  role = "amount"
	rType    role = "type"
	rRef     role = "ref"
	rNarr    role = "narration"
	rParty   role = "counterparty"
	rBalance role = "balance"
)

// synonyms are header names seen on Indian bank, UPI app, GCash, Maya and
// Philippine bank exports, compared with case, spaces and punctuation
// removed. Earlier roles and earlier names win, so "Transaction Date" is
// preferred to "Value Date".
var synonyms = []struct {
	role  role
	names []string
}{
	{rDate, []string{"date", "transactiondate", "txndate", "trandate", "datetime", "dateandtime", "timestamp", "paymentdate", "postingdate", "postdate", "bookingdate", "valuedate"}},
	{rCredit, []string{"credit", "creditamount", "creditamt", "credits", "deposit", "deposits", "depositamt", "depositamount", "moneyin", "cr", "amountin", "cashin", "received"}},
	{rDebit, []string{"debit", "debitamount", "debitamt", "debits", "withdrawal", "withdrawals", "withdrawalamt", "withdrawalamount", "moneyout", "dr", "amountout", "cashout", "sent", "paidout"}},
	{rAmount, []string{"amount", "amt", "transactionamount", "txnamount", "tranamount", "amountinr", "amountrs", "amountphp", "amountpeso", "value", "total"}},
	{rType, []string{"type", "transactiontype", "txntype", "trantype", "drcr", "crdr", "direction", "creditdebit", "debitcredit", "indicator"}},
	{rRef, []string{"utr", "utrno", "utrnumber", "rrn", "upirefno", "upireference", "upirefid", "upitransactionid", "upitxnid", "referenceno", "refno", "reference", "referencenumber", "refnumber", "referenceid", "transactionid", "txnid", "chqrefno", "chequerefno", "chqno", "chequeno", "instrumentno", "receiptno"}},
	{rNarr, []string{"narration", "description", "particulars", "details", "remarks", "remark", "note", "notes", "message", "transactionremarks", "transactiondetails", "purpose"}},
	{rParty, []string{"payee", "payer", "counterparty", "beneficiary", "merchant", "merchantname", "name", "customername", "vpa", "upiid", "tofrom", "accountname", "sender", "recipient"}},
	{rBalance, []string{"balance", "closingbalance", "runningbalance", "availablebalance", "balanceamount", "balanceinr", "balancephp", "runningbal", "bal"}},
}

func normHeader(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Mapping is which column was read as what, reported back so the owner can
// see that "Narration" went to the description and "UTR No" to the reference.
type Mapping map[string]string

func mapColumns(header []string) (map[role]int, Mapping) {
	cols := map[role]int{}
	taken := map[int]bool{}
	mapping := Mapping{}
	for _, syn := range synonyms {
		for _, name := range syn.names {
			if _, done := cols[syn.role]; done {
				break
			}
			for i, h := range header {
				if !taken[i] && normHeader(h) == name {
					cols[syn.role], taken[i] = i, true
					mapping[string(syn.role)] = strings.TrimSpace(h)
					break
				}
			}
		}
	}
	return cols, mapping
}

// record is one row of the file and the line it started on, so a warning can
// name the line the owner will find in their spreadsheet.
type record struct {
	line   int
	fields []string
}

func sniffDelimiter(text string) rune {
	best, bestCount := ',', 0
	lines := strings.SplitN(text, "\n", 41)
	for _, d := range []rune{',', ';', '\t', '|'} {
		count := 0
		for _, line := range lines {
			count += strings.Count(line, string(d))
		}
		if count > bestCount {
			best, bestCount = d, count
		}
	}
	return best
}

// readTable reads CSV, or semicolon- or tab-separated text, finds the header
// row — banks print the account holder and the period above it — and returns
// the column roles and the rows below it.
func readTable(r io.Reader) (map[role]int, Mapping, []record, error) {
	raw, err := io.ReadAll(bufio.NewReader(r))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("could not read the file: %w", err)
	}
	text := strings.TrimPrefix(string(raw), "\ufeff")
	if strings.TrimSpace(text) == "" {
		return nil, nil, nil, errors.New("the file is empty")
	}
	reader := csv.NewReader(strings.NewReader(text))
	reader.Comma = sniffDelimiter(text)
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	var records []record
	for {
		fields, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, nil, fmt.Errorf("the file is not readable as CSV: %w", err)
		}
		line, _ := reader.FieldPos(0)
		records = append(records, record{line: line, fields: fields})
	}
	for i, rec := range records {
		if i >= 40 {
			break
		}
		cols, mapping := mapColumns(rec.fields)
		_, hasDate := cols[rDate]
		_, hasAmount := cols[rAmount]
		_, hasCredit := cols[rCredit]
		_, hasDebit := cols[rDebit]
		if hasDate && (hasAmount || hasCredit || hasDebit) {
			return cols, mapping, records[i+1:], nil
		}
	}
	return nil, nil, nil, errors.New("no header row found: the file needs a date column and an amount column (or credit and debit columns) in its first 40 lines")
}

func cell(rec []string, cols map[role]int, r role) string {
	i, ok := cols[r]
	if !ok || i >= len(rec) {
		return ""
	}
	return strings.TrimSpace(rec[i])
}

// maxWarnings keeps a statement full of footer lines from burying the useful
// warnings.
const maxWarnings = 25

// ImportReport is what an import found.
type ImportReport struct {
	Read     int      `json:"read"`     // rows read from the file
	Added    int      `json:"added"`    // rows new to the book
	Skipped  int      `json:"skipped"`  // rows already in the book
	Order    string   `json:"order"`    // what the date column said about itself
	DayFirst bool     `json:"dayFirst"` // how slashed dates were read in the end
	Mapping  Mapping  `json:"mapping"`
	Warnings []string `json:"warnings"`
}

func (rep *ImportReport) warn(line int, format string, args ...any) {
	if len(rep.Warnings) == maxWarnings {
		rep.Warnings = append(rep.Warnings, "further warnings not shown")
	}
	if len(rep.Warnings) > maxWarnings {
		return
	}
	rep.Warnings = append(rep.Warnings, fmt.Sprintf("line %d: %s", line, fmt.Sprintf(format, args...)))
}

// ReadStatement reads a bank, UPI or wallet statement export into
// transactions. dayFirst settles slashed dates the file does not settle
// itself: when some date in the column reads only one way — 25/04/2026 — the
// column decides and the setting is ignored, and the report says which
// happened.
func ReadStatement(r io.Reader, dayFirst bool) ([]Txn, ImportReport, error) {
	cols, mapping, rows, err := readTable(r)
	rep := ImportReport{Mapping: mapping, Warnings: []string{}, DayFirst: dayFirst}
	if err != nil {
		return nil, rep, err
	}

	var dateCells []string
	for _, row := range rows {
		dateCells = append(dateCells, cell(row.fields, cols, rDate))
	}
	order := detectDateOrder(dateCells)
	rep.Order = string(order)
	switch order {
	case OrderDayFirst:
		dayFirst = true
	case OrderMonthFirst:
		dayFirst = false
	case OrderConflict:
		return nil, rep, errors.New("the date column contradicts itself: it holds both a day above 12 in the first position and one in the second, so it is not one date format. Split the file or fix the dates")
	}
	rep.DayFirst = dayFirst

	_, hasCredit := cols[rCredit]
	_, hasDebit := cols[rDebit]
	_, hasType := cols[rType]
	if !hasCredit && !hasDebit && !hasType {
		rep.Warnings = append(rep.Warnings, "this file has one amount column and no credit/debit or type column, so a row with no sign and no Dr/Cr marker is read as money out. Check the direction of anything that looks wrong")
	}

	var out []Txn
	for _, row := range rows {
		line, rec := row.line, row.fields
		if blank(rec) {
			continue
		}
		raw := cell(rec, cols, rDate)
		date, err := parseDate(raw, dayFirst)
		if err != nil {
			if raw == "" {
				// A totals or carried-forward line: no date, nothing to read.
				rep.warn(line, "skipped, no date on the row")
			} else {
				rep.warn(line, "skipped, %v", err)
			}
			continue
		}
		amount, direction, err := rowAmount(rec, cols)
		if err != nil {
			rep.warn(line, "skipped, %v", err)
			continue
		}
		t := Txn{
			Date:        date,
			Description: description(rec, cols),
			Reference:   cell(rec, cols, rRef),
			Direction:   direction,
			Amount:      amount,
			line:        line,
		}
		if balance, err := parseAmount(cell(rec, cols, rBalance)); err == nil && !balance.empty {
			value := balance.value
			if balance.negative || balance.marker == "DR" {
				value = -value
			}
			t.Balance = &value
		}
		t.Payee, t.VPA = Identify(t.Description)
		out = append(out, t)
	}
	rep.Read = len(out)
	if len(out) == 0 {
		return nil, rep, errors.New("no transaction rows could be read below the header")
	}
	return out, rep, nil
}

// description is what the row says about the transaction. A statement may
// carry a narration, a separate payee column, or both, and the payee column
// is often the only place a name appears — so both are kept, the payee first
// because that is what the categoriser is looking for.
func description(rec []string, cols map[role]int) string {
	party := cell(rec, cols, rParty)
	narration := cell(rec, cols, rNarr)
	if party == "" {
		return narration
	}
	if narration == "" {
		return party
	}
	if strings.Contains(strings.ToUpper(narration), strings.ToUpper(party)) {
		return narration
	}
	return party + " " + narration
}

func blank(rec []string) bool {
	for _, c := range rec {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

// rowAmount works out the amount and which way the money went. Separate
// credit and debit columns settle it; otherwise a type column, then a Cr/Dr
// marker on the amount itself, then its sign. An amount with none of those is
// read as money out, because a plain one-column statement is nearly always a
// list of what was spent — but that is a guess, so the caller warns.
func rowAmount(rec []string, cols map[role]int) (Money, Direction, error) {
	_, hasCredit := cols[rCredit]
	_, hasDebit := cols[rDebit]
	if hasCredit || hasDebit {
		credit, errC := parseAmount(cell(rec, cols, rCredit))
		debit, errD := parseAmount(cell(rec, cols, rDebit))
		switch {
		case errC == nil && !credit.empty && credit.value != 0:
			return credit.value, In, nil
		case errD == nil && !debit.empty && debit.value != 0:
			return debit.value, Out, nil
		case errC != nil:
			return 0, "", errC
		case errD != nil:
			return 0, "", errD
		}
		if _, ok := cols[rAmount]; !ok {
			return 0, "", errors.New("no credit or debit amount on the row")
		}
	}

	amount, err := parseAmount(cell(rec, cols, rAmount))
	if err != nil {
		return 0, "", err
	}
	if amount.empty {
		return 0, "", errors.New("no amount on the row")
	}
	if amount.value == 0 {
		return 0, "", errors.New("the amount is zero")
	}
	if direction, ok := parseDirection(cell(rec, cols, rType)); ok {
		return amount.value, direction, nil
	}
	switch {
	case amount.marker == "CR":
		return amount.value, In, nil
	case amount.marker == "DR", amount.negative:
		return amount.value, Out, nil
	}
	return amount.value, Out, nil
}

// parseDirection reads a type or Dr/Cr column.
func parseDirection(raw string) (Direction, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "":
		return "", false
	case "cr", "c", "in", "+":
		return In, true
	case "dr", "d", "out", "-":
		return Out, true
	}
	for _, w := range []string{"credit", "receiv", "deposit", "incoming", "cash in", "cash-in", "money in", "collect", "refund", "inflow"} {
		if strings.Contains(s, w) {
			return In, true
		}
	}
	for _, w := range []string{"debit", "sent", "send", "withdraw", "outgoing", "cash out", "cash-out", "money out", "transfer to", "paid", "purchase", "payment to", "bills", "outflow"} {
		if strings.Contains(s, w) {
			return Out, true
		}
	}
	return "", false
}

// ---------- merging into the book ----------

// fingerprint identifies a statement row so that importing an overlapping
// file again does not double the books. The reference is the strongest key
// when the bank gave one; otherwise the day, the direction, the amount and
// the description together are what the row is.
func fingerprint(t Txn) string {
	if t.Reference != "" {
		return "ref\x00" + strings.ToUpper(t.Reference) + "\x00" + string(t.Direction) + "\x00" + t.Amount.String()
	}
	return "row\x00" + t.Date + "\x00" + string(t.Direction) + "\x00" + t.Amount.String() + "\x00" + strings.ToUpper(strings.Join(words(t.Description), " "))
}

// Merge adds the rows that are not in the book already, categorises
// everything and reports what happened. Re-importing a statement that
// overlaps one already imported is therefore safe.
func (b *Book) Merge(rows []Txn, rep ImportReport) ImportReport {
	seen := make(map[string]bool, len(b.Transactions))
	for _, t := range b.Transactions {
		seen[fingerprint(t)] = true
	}
	for _, t := range rows {
		key := fingerprint(t)
		if seen[key] {
			rep.Skipped++
			continue
		}
		seen[key] = true
		t.ID = b.NextTxnID
		b.NextTxnID++
		b.Transactions = append(b.Transactions, t)
		rep.Added++
	}
	b.sortTransactions()
	b.Categorise()
	return rep
}
