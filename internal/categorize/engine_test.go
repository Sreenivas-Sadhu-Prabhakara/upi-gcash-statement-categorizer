package categorize

import "testing"

// seed puts rows straight into a book the way an import would, so the
// categoriser can be tested without a CSV.
func seed(b *Book, rows ...Txn) {
	for _, row := range rows {
		row.ID = b.NextTxnID
		b.NextTxnID++
		row.Payee, row.VPA = Identify(row.Description)
		if row.Date == "" {
			row.Date = "2026-01-15"
		}
		b.Transactions = append(b.Transactions, row)
	}
	b.sortTransactions()
	b.Categorise()
}

func find(t *testing.T, b *Book, id int) Txn {
	t.Helper()
	for _, txn := range b.Transactions {
		if txn.ID == id {
			return txn
		}
	}
	t.Fatalf("no transaction %d in the book", id)
	return Txn{}
}

func TestStarterRulesCategorise(t *testing.T) {
	b := New()
	seed(b,
		Txn{Description: "ACH DR MERALCO ELECTRIC BILL 0912345", Direction: Out, Amount: 250000},
		Txn{Description: "UPI/DR/403215678901/SALARY JAN/rani@okicici", Direction: Out, Amount: 1200000},
		Txn{Description: "ATM WDL 1234 MG ROAD", Direction: Out, Amount: 500000},
		Txn{Description: "NEFT CR SWIGGY PAYOUT 2026", Direction: In, Amount: 845050},
		Txn{Description: "GST ON SMS CHARGES", Direction: Out, Amount: 540},
		Txn{Description: "GST PAYMENT CPIN 24010100012345", Direction: Out, Amount: 1800000},
	)
	want := []string{"Electricity and Water", "Salaries and Wages", "Cash Withdrawn", "Sales", "Bank Charges", "Taxes Paid"}
	for i, category := range want {
		got := b.Transactions[i]
		if got.Category != category {
			t.Errorf("%q went to %q, want %q (%s)", got.Description, got.Category, category, got.Why)
		}
		if got.Source != SourceRule {
			t.Errorf("%q was assigned by %q, want a rule", got.Description, got.Source)
		}
	}
}

// "GST ON SMS CHARGES" must not be read as a GST payment: among rules that
// match, the longer keyword wins.
func TestLongerKeywordWins(t *testing.T) {
	b := New()
	seed(b, Txn{Description: "GST ON SMS CHARGES", Direction: Out, Amount: 540})
	if got := b.Transactions[0].Category; got != "Bank Charges" {
		t.Errorf("GST ON SMS CHARGES went to %q, want Bank Charges", got)
	}
}

// A rule written by the owner beats a starter rule even when it is shorter.
func TestOwnersRuleBeatsStarter(t *testing.T) {
	b := New()
	if err := b.PutCategory("", Category{"Shop Electricity", Expense}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.PutRule(Rule{Keyword: "MERALCO", Direction: Out, Category: "Shop Electricity"}); err != nil {
		t.Fatal(err)
	}
	seed(b, Txn{Description: "ACH DR MERALCO ELECTRIC BILL", Direction: Out, Amount: 250000})
	got := b.Transactions[0]
	if got.Category != "Shop Electricity" {
		t.Errorf("category = %q, want Shop Electricity (%s)", got.Category, got.Why)
	}
}

// A rule only fires on whole words: "OLA" must not match "SOLAR".
func TestRuleMatchesWholeWordsOnly(t *testing.T) {
	b := New()
	seed(b, Txn{Description: "UPI/DR/40321567/SOLAR PANEL CLEANERS", Direction: Out, Amount: 150000})
	if got := b.Transactions[0]; got.Category == "Fuel and Travel" {
		t.Errorf("SOLAR was matched by the OLA rule: %s", got.Why)
	}
}

// A rule with a direction stays on its side of the statement.
func TestRuleRespectsDirection(t *testing.T) {
	b := New()
	seed(b, Txn{Description: "NEFT INTEREST ON LOAN", Direction: Out, Amount: 100000})
	if got := b.Transactions[0].Category; got == "Interest Income" {
		t.Error("an outflow was put under Interest Income, which is an inflow-only rule")
	}
}

// The core promise: one correction teaches the tool a payee, and every other
// row from that payee follows at once — this file and next month's.
func TestOneCorrectionTeachesThePayee(t *testing.T) {
	b := New()
	seed(b,
		Txn{Date: "2026-01-05", Description: "UPI/DR/403215678901/SHREE PACKAGING/sbi/shreepack@sbi/Payment", Direction: Out, Amount: 450000},
		Txn{Date: "2026-01-19", Description: "UPI/DR/409915678222/SHREE PACKAGING/sbi/shreepack@sbi/Payment", Direction: Out, Amount: 320000},
		Txn{Date: "2026-01-26", Description: "UPI/DR/411115678999/SHREE PACKAGING/sbi/shreepack@sbi/", Direction: Out, Amount: 115000},
	)
	for _, txn := range b.Transactions {
		if txn.Category != "" {
			t.Fatalf("expected these to start uncategorised, got %q", txn.Category)
		}
	}
	saved, settled, err := b.SetCategory(b.Transactions[0].ID, "Packing Material", true)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Source != SourceManual {
		t.Errorf("the corrected row is %q, want manual", saved.Source)
	}
	if settled != 2 {
		t.Errorf("one correction settled %d other rows, want 2", settled)
	}
	for _, txn := range b.Transactions[1:] {
		if txn.Category != "Packing Material" || txn.Source != SourceLearned {
			t.Errorf("row %d = %q by %q, want Packing Material by learned (%s)", txn.ID, txn.Category, txn.Source, txn.Why)
		}
		if txn.NeedsReview() {
			t.Errorf("row %d still wants review", txn.ID)
		}
	}

	// Next month's statement: the same payee, a reference the tool has never
	// seen, and no further correction.
	seed(b, Txn{Date: "2026-02-03", Description: "UPI/DR/420015678111/SHREE PACKAGING/sbi/shreepack@sbi/Payment", Direction: Out, Amount: 500000})
	next := b.Transactions[len(b.Transactions)-1]
	if next.Category != "Packing Material" || next.Source != SourceLearned {
		t.Errorf("next month = %q by %q, want Packing Material by learned", next.Category, next.Source)
	}
}

// What was learned is keyed on the UPI ID when there is one, so a payee whose
// name is spelt differently next month still lands in the right head.
func TestLearnedByUPIIDSurvivesANameChange(t *testing.T) {
	b := New()
	seed(b, Txn{Description: "UPI/DR/403215678901/RAMESH KIRANA/rameshkirana@ybl/Goods", Direction: Out, Amount: 250000})
	if _, _, err := b.SetCategory(b.Transactions[0].ID, "Purchases", true); err != nil {
		t.Fatal(err)
	}
	seed(b, Txn{Description: "UPI/DR/409915678222/R KIRANA STORES BLR/rameshkirana@ybl/Goods", Direction: Out, Amount: 180000})
	got := b.Transactions[len(b.Transactions)-1]
	if got.Category != "Purchases" || got.Source != SourceLearned {
		t.Errorf("= %q by %q, want Purchases by learned (%s)", got.Category, got.Source, got.Why)
	}
}

// A near-miss name borrows the head but is reported as wanting confirmation,
// never as settled.
func TestFuzzyMatchAsksForConfirmation(t *testing.T) {
	b := New()
	seed(b, Txn{Description: "NEFT RAMESH KIRANA STORE", Direction: Out, Amount: 250000})
	if _, _, err := b.SetCategory(b.Transactions[0].ID, "Purchases", true); err != nil {
		t.Fatal(err)
	}
	seed(b, Txn{Description: "NEFT RAMESH KIRANA STORES", Direction: Out, Amount: 190000})
	got := b.Transactions[len(b.Transactions)-1]
	if got.Source != SourceFuzzy {
		t.Fatalf("= %q by %q, want a fuzzy match (%s)", got.Category, got.Source, got.Why)
	}
	if got.Category != "Purchases" {
		t.Errorf("fuzzy match borrowed %q, want Purchases", got.Category)
	}
	if !got.NeedsReview() {
		t.Error("a fuzzy match should want review")
	}
	if got.Confidence < 70 || got.Confidence >= 100 {
		t.Errorf("confidence = %d, want the similarity score, under 100", got.Confidence)
	}

	// Confirming it learns that spelling too, so next time it is exact.
	confirmed, _, err := b.Confirm(got.ID)
	if err != nil {
		t.Fatal(err)
	}
	if confirmed.Source != SourceManual {
		t.Errorf("confirmed row is %q, want manual", confirmed.Source)
	}
	seed(b, Txn{Description: "NEFT RAMESH KIRANA STORES", Direction: Out, Amount: 90000})
	again := b.Transactions[len(b.Transactions)-1]
	if again.Source != SourceLearned {
		t.Errorf("after confirming, the same name is %q, want learned", again.Source)
	}
}

// Raising the threshold must stop a borderline match, and it must do so
// without a re-import.
func TestFuzzyThresholdIsRespected(t *testing.T) {
	b := New()
	seed(b, Txn{Description: "NEFT RAMESH KIRANA STORE", Direction: Out, Amount: 250000})
	if _, _, err := b.SetCategory(b.Transactions[0].ID, "Purchases", true); err != nil {
		t.Fatal(err)
	}
	seed(b, Txn{Description: "NEFT RAMESH TRADERS", Direction: Out, Amount: 190000})
	id := b.Transactions[len(b.Transactions)-1].ID
	settings := b.Settings
	settings.FuzzyPercent = 100
	if err := b.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	if got := find(t, b, id); got.Source == SourceFuzzy {
		t.Errorf("at 100%% the tool still matched %q (%d%%)", got.Payee, got.Confidence)
	}
}

// Learning never crosses the statement: money out to a name teaches nothing
// about money in from the same name.
func TestLearningDoesNotCrossDirections(t *testing.T) {
	b := New()
	seed(b, Txn{Description: "NEFT ACME SUPPLIES", Direction: Out, Amount: 250000})
	if _, _, err := b.SetCategory(b.Transactions[0].ID, "Purchases", true); err != nil {
		t.Fatal(err)
	}
	seed(b, Txn{Description: "NEFT ACME SUPPLIES REFUND", Direction: In, Amount: 50000})
	if got := b.Transactions[len(b.Transactions)-1]; got.Category == "Purchases" {
		t.Errorf("an inflow borrowed the outflow's head: %s", got.Why)
	}
}

// A row that names nobody teaches nothing, because there would be no key to
// find it by next month.
func TestAnonymousRowTeachesNothing(t *testing.T) {
	b := New()
	seed(b, Txn{Description: "UPI/403215678901/Payment", Direction: Out, Amount: 50000})
	if _, _, err := b.SetCategory(b.Transactions[0].ID, "Miscellaneous Expenses", true); err != nil {
		t.Fatal(err)
	}
	if len(b.Learned) != 0 {
		t.Errorf("learned %d payees from a row that names nobody", len(b.Learned))
	}
}

// A correction outranks everything, including a rule that disagrees with it.
func TestManualIsNeverOverwritten(t *testing.T) {
	b := New()
	seed(b, Txn{Description: "ACH DR MERALCO ELECTRIC BILL", Direction: Out, Amount: 250000})
	id := b.Transactions[0].ID
	if _, _, err := b.SetCategory(id, "Drawings", false); err != nil {
		t.Fatal(err)
	}
	b.Categorise()
	if got := find(t, b, id); got.Category != "Drawings" || got.Source != SourceManual {
		t.Errorf("= %q by %q, want Drawings set by hand", got.Category, got.Source)
	}
}

func TestForgetReturnsRowsToTheRules(t *testing.T) {
	b := New()
	seed(b,
		Txn{Description: "NEFT ACME SUPPLIES INVOICE 11", Direction: Out, Amount: 250000},
		Txn{Description: "NEFT ACME SUPPLIES INVOICE 12", Direction: Out, Amount: 150000},
	)
	if _, _, err := b.SetCategory(b.Transactions[0].ID, "Purchases", true); err != nil {
		t.Fatal(err)
	}
	second := b.Transactions[1]
	if second.Source != SourceLearned {
		t.Fatalf("second row is %q, want learned", second.Source)
	}
	if err := b.Forget(Out, "", second.Payee); err != nil {
		t.Fatal(err)
	}
	if got := find(t, b, second.ID); got.Category != "" {
		t.Errorf("after forgetting, the second row is still %q", got.Category)
	}
	if got := find(t, b, b.Transactions[0].ID); got.Category != "Purchases" {
		t.Error("forgetting a payee must not undo a correction made by hand")
	}
	if err := b.Forget(Out, "", "NOBODY AT ALL"); err == nil {
		t.Error("forgetting a payee that was never learned should fail")
	}
}

// Renaming a head follows through everywhere it was used; deleting one sends
// its rows back through the categoriser rather than leaving a dangling name.
func TestRenameAndDeleteFollowThrough(t *testing.T) {
	b := New()
	seed(b, Txn{Description: "NEFT ACME SUPPLIES", Direction: Out, Amount: 250000})
	if _, _, err := b.SetCategory(b.Transactions[0].ID, "Purchases", true); err != nil {
		t.Fatal(err)
	}
	if err := b.PutCategory("Purchases", Category{"Stock Purchases", Expense}); err != nil {
		t.Fatal(err)
	}
	if got := b.Transactions[0].Category; got != "Stock Purchases" {
		t.Errorf("after the rename the row says %q", got)
	}
	if b.Learned[0].Category != "Stock Purchases" {
		t.Errorf("after the rename the learned payee says %q", b.Learned[0].Category)
	}

	removal, err := b.RemoveCategory("Stock Purchases")
	if err != nil {
		t.Fatal(err)
	}
	if removal.Transactions != 1 || removal.Learned != 1 {
		t.Errorf("removal = %+v, want one transaction and one learned payee", removal)
	}
	if got := b.Transactions[0]; got.Category != "" {
		t.Errorf("after the delete the row says %q", got.Category)
	}
}

func TestPutCategoryRefuses(t *testing.T) {
	b := New()
	cases := []struct {
		name string
		old  string
		c    Category
	}{
		{"no name", "", Category{"   ", Expense}},
		{"not a kind", "", Category{"Something", Kind("asset")}},
		{"the suspense name", "", Category{"suspense", Expense}},
		{"a duplicate", "", Category{"rent", Expense}},
		{"renaming what is not there", "No Such Head", Category{"Other", Expense}},
	}
	for _, c := range cases {
		if err := b.PutCategory(c.old, c.c); err == nil {
			t.Errorf("%s: PutCategory accepted it", c.name)
		}
	}
}

func TestPutRuleRefuses(t *testing.T) {
	b := New()
	cases := []struct {
		name string
		rule Rule
	}{
		{"no keyword", Rule{Keyword: "  ", Category: "Rent"}},
		{"no such category", Rule{Keyword: "FOO", Category: "Nowhere"}},
		{"not a direction", Rule{Keyword: "FOO", Direction: Direction("sideways"), Category: "Rent"}},
		{"no such rule to edit", Rule{ID: 9999, Keyword: "FOO", Category: "Rent"}},
	}
	for _, c := range cases {
		if _, err := b.PutRule(c.rule); err == nil {
			t.Errorf("%s: PutRule accepted it", c.name)
		}
	}
}

// A UPI ID can be a rule of its own, which is the exact way to catch a
// supplier who always pays from the same handle.
func TestRuleOnAUPIID(t *testing.T) {
	b := New()
	if _, err := b.PutRule(Rule{Keyword: "ShreePack@SBI", Direction: Out, Category: "Packing Material"}); err != nil {
		t.Fatal(err)
	}
	seed(b, Txn{Description: "UPI/DR/403215678901/S P/sbi/shreepack@sbi/Payment", Direction: Out, Amount: 450000})
	if got := b.Transactions[0]; got.Category != "Packing Material" || got.Source != SourceRule {
		t.Errorf("= %q by %q, want Packing Material by rule (%s)", got.Category, got.Source, got.Why)
	}
}

func TestSummarise(t *testing.T) {
	b := New()
	seed(b,
		Txn{Date: "2026-01-05", Description: "NEFT CR SWIGGY PAYOUT", Direction: In, Amount: 845050},
		Txn{Date: "2026-01-06", Description: "UPI/CR/4032156/COUNTER SALE", Direction: In, Amount: 150000},
		Txn{Date: "2026-01-10", Description: "ACH DR MERALCO ELECTRIC BILL", Direction: Out, Amount: 250000},
		Txn{Date: "2026-01-12", Description: "NEFT RENT JANUARY", Direction: Out, Amount: 1500000},
		Txn{Date: "2026-01-20", Description: "ATM WDL 1234", Direction: Out, Amount: 500000},
		Txn{Date: "2026-02-02", Description: "NEFT RENT FEBRUARY", Direction: Out, Amount: 1500000},
	)
	// The counter sale names nobody the rules know, so it stays unassigned.
	got := b.Summarise("2026-01-01", "2026-01-31")
	if got.Transactions != 5 {
		t.Errorf("transactions = %d, want 5 (February is outside the period)", got.Transactions)
	}
	if got.TotalIn != 995050 {
		t.Errorf("total in = %s, want 9950.50", got.TotalIn)
	}
	if got.TotalOut != 2250000 {
		t.Errorf("total out = %s, want 22500.00", got.TotalOut)
	}
	if got.Income != 845050 {
		t.Errorf("income = %s, want 8450.50 (only the payout is under an income head)", got.Income)
	}
	if got.Expense != 1750000 {
		t.Errorf("expense = %s, want 17500.00 (rent plus electricity; the cash withdrawal is contra)", got.Expense)
	}
	if got.Profit != 845050-1750000 {
		t.Errorf("profit = %s, want %s", got.Profit, Money(845050-1750000))
	}
	if got.UnassignedIn != 150000 {
		t.Errorf("unassigned in = %s, want 1500.00", got.UnassignedIn)
	}
	if got.NeedsReview != 1 {
		t.Errorf("needs review = %d, want 1", got.NeedsReview)
	}
	// Every head's net must be its own in less its own out.
	for _, head := range got.Heads {
		if head.Net != head.In-head.Out {
			t.Errorf("%s: net %s is not in %s less out %s", head.Category, head.Net, head.In, head.Out)
		}
	}
	if len(got.Heads) == 0 || got.Heads[0].Kind != Income {
		t.Errorf("heads are not ordered with income first: %+v", got.Heads)
	}
}

// A refund credited against an expense head reduces the expense rather than
// counting as income.
func TestRefundAgainstAnExpenseReducesIt(t *testing.T) {
	b := New()
	seed(b,
		Txn{Description: "NEFT RENT JANUARY", Direction: Out, Amount: 1500000},
		Txn{Description: "NEFT RENT REFUND", Direction: In, Amount: 500000},
	)
	if _, _, err := b.SetCategory(b.Transactions[1].ID, "Rent", false); err != nil {
		t.Fatal(err)
	}
	got := b.Summarise("", "")
	if got.Expense != 1000000 {
		t.Errorf("expense = %s, want 10000.00", got.Expense)
	}
	if got.Income != 0 {
		t.Errorf("income = %s, want 0.00", got.Income)
	}
}

func TestReviewWorstFirst(t *testing.T) {
	b := New()
	seed(b, Txn{Description: "NEFT RAMESH KIRANA STORE", Direction: Out, Amount: 100000})
	if _, _, err := b.SetCategory(b.Transactions[0].ID, "Purchases", true); err != nil {
		t.Fatal(err)
	}
	seed(b,
		Txn{Description: "NEFT RAMESH KIRANA STORES", Direction: Out, Amount: 200000},  // fuzzy
		Txn{Description: "NEFT SOMEBODY ELSE ENTIRELY", Direction: Out, Amount: 50000}, // nothing
	)
	review := b.Review("", "")
	if len(review) != 2 {
		t.Fatalf("review has %d rows, want 2", len(review))
	}
	if review[0].Source != SourceNone {
		t.Errorf("the first row to review is %q, want the one nothing matched", review[0].Source)
	}
}

func TestNormaliseRepairsABadFile(t *testing.T) {
	b := &Book{
		Settings:     Settings{FuzzyPercent: 500, Currency: "XXX"},
		Transactions: []Txn{{ID: 42, Date: "2026-01-01", Description: "NEFT ACME SUPPLIES", Direction: Out, Amount: 100}},
		Rules:        []Rule{{ID: 7, Keyword: "FOO", Category: "Rent"}},
	}
	b.Normalise()
	if b.Settings.FuzzyPercent != DefaultFuzzyPercent {
		t.Errorf("threshold = %d, want the default", b.Settings.FuzzyPercent)
	}
	if b.Settings.Currency != "INR" || b.Settings.BankLedger == "" {
		t.Errorf("settings not repaired: %+v", b.Settings)
	}
	if b.NextTxnID != 43 || b.NextRuleID != 8 {
		t.Errorf("next ids = %d/%d, want 43/8", b.NextTxnID, b.NextRuleID)
	}
	if b.Transactions[0].Payee != "ACME SUPPLIES" {
		t.Errorf("payee = %q, want it derived from the description", b.Transactions[0].Payee)
	}
	if b.Categories == nil || b.Learned == nil {
		t.Error("nil slices were not replaced with empty ones")
	}
}

func TestSetSettingsRefuses(t *testing.T) {
	b := New()
	cases := map[string]Settings{
		"no bank ledger":       {BankLedger: "  ", Currency: "INR", FuzzyPercent: 70},
		"an unknown currency":  {BankLedger: "Bank", Currency: "USD", FuzzyPercent: 70},
		"an absurd threshold":  {BankLedger: "Bank", Currency: "INR", FuzzyPercent: 5},
		"a threshold over 100": {BankLedger: "Bank", Currency: "INR", FuzzyPercent: 140},
	}
	for name, settings := range cases {
		if err := b.SetSettings(settings); err == nil {
			t.Errorf("%s: SetSettings accepted it", name)
		}
	}
}
