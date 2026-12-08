package categorize

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Direction is which way the money went, seen from the account the statement
// is for.
type Direction string

const (
	In  Direction = "in"
	Out Direction = "out"
)

// Kind says where a head sits in the books. Income and expense heads make up
// the profit figure. A balance-sheet head (drawings, capital, a loan, a tax
// paid over) moves money without being income or expense. A contra head is the
// owner's own cash or another of their own accounts.
type Kind string

const (
	Income       Kind = "income"
	Expense      Kind = "expense"
	BalanceSheet Kind = "balance"
	Contra       Kind = "contra"
)

// Kinds lists every kind in the order the interface shows them.
func Kinds() []Kind { return []Kind{Income, Expense, BalanceSheet, Contra} }

func validKind(k Kind) bool {
	return k == Income || k == Expense || k == BalanceSheet || k == Contra
}

// Source is how a transaction came by its category.
type Source string

const (
	SourceNone    Source = ""        // nothing matched: uncategorised
	SourceManual  Source = "manual"  // the owner set it; never overwritten
	SourceLearned Source = "learned" // same payee as an earlier correction
	SourceRule    Source = "rule"    // a keyword rule matched
	SourceFuzzy   Source = "fuzzy"   // a similar payee to an earlier correction; wants confirming
)

// Category is one income or expense head. Its name doubles as the ledger name
// in every export.
type Category struct {
	Name string `json:"name"`
	Kind Kind   `json:"kind"`
}

// Rule assigns a category to every transaction whose description contains a
// keyword as whole words, or whose UPI ID equals it when the keyword is one.
type Rule struct {
	ID        int       `json:"id"`
	Keyword   string    `json:"keyword"`
	Direction Direction `json:"direction"` // "" matches both ways
	Category  string    `json:"category"`
	Starter   bool      `json:"starter"` // shipped with the tool rather than written by the owner
}

// Learned is what one or more corrections taught the tool about a payee.
type Learned struct {
	Payee     string    `json:"payee"`
	VPA       string    `json:"vpa"`
	Direction Direction `json:"direction"`
	Category  string    `json:"category"`
	Count     int       `json:"count"` // corrections and confirmations behind it
}

// Txn is one line of a statement.
type Txn struct {
	ID          int       `json:"id"`
	Date        string    `json:"date"`
	Description string    `json:"description"`
	Reference   string    `json:"reference"`
	Direction   Direction `json:"direction"`
	Amount      Money     `json:"amount"` // always positive; Direction carries the sign
	Balance     *Money    `json:"balance,omitempty"`
	Payee       string    `json:"payee"`
	VPA         string    `json:"vpa"`

	Category   string `json:"category"`
	Source     Source `json:"source"`
	Confidence int    `json:"confidence"` // 0 to 100
	Why        string `json:"why"`        // one line on how the category was reached

	line int // line of the CSV it came from, for warnings; not stored
}

// NeedsReview reports whether a person should look at this one: nothing
// matched, or only an approximate match did.
func (t Txn) NeedsReview() bool { return t.Source == SourceNone || t.Source == SourceFuzzy }

// Signed is the amount as the bank balance sees it.
func (t Txn) Signed() Money {
	if t.Direction == Out {
		return -t.Amount
	}
	return t.Amount
}

// Settings are the owner's own choices.
type Settings struct {
	BankLedger   string `json:"bankLedger"`   // ledger name for the statement's own account in exports
	Company      string `json:"company"`      // company name for the Tally export; optional
	Currency     string `json:"currency"`     // "INR" or "PHP"; display only
	FuzzyPercent int    `json:"fuzzyPercent"` // similarity a payee needs to borrow a learned category
	DayFirst     bool   `json:"dayFirst"`     // how to read 05/04/2024 when the file does not settle it
}

// Fuzzy threshold bounds. The default is this tool's own convention: below
// about 60 unrelated short names start to match, above about 85 a plural stops
// matching.
const (
	DefaultFuzzyPercent = 70
	MinFuzzyPercent     = 40
	MaxFuzzyPercent     = 100
)

// SuspenseLedger is where a transaction with no category goes in an export,
// so that the export still balances against the bank.
const SuspenseLedger = "Suspense"

// Book is everything the tool keeps: one data file's worth.
type Book struct {
	Settings     Settings   `json:"settings"`
	Categories   []Category `json:"categories"`
	Rules        []Rule     `json:"rules"`
	Learned      []Learned  `json:"learned"`
	Transactions []Txn      `json:"transactions"`
	NextTxnID    int        `json:"nextTxnId"`
	NextRuleID   int        `json:"nextRuleId"`
}

// New returns an empty book with the starting heads and starter rules.
func New() *Book {
	b := &Book{
		Settings: Settings{
			BankLedger:   "Bank Account",
			Currency:     "INR",
			FuzzyPercent: DefaultFuzzyPercent,
			DayFirst:     true,
		},
		Categories: DefaultCategories(),
		NextTxnID:  1,
		NextRuleID: 1,
	}
	for _, starter := range starterRules {
		b.Rules = append(b.Rules, Rule{
			ID: b.NextRuleID, Keyword: starter.keyword, Direction: starter.direction,
			Category: starter.category, Starter: true,
		})
		b.NextRuleID++
	}
	return b
}

// Normalise repairs a book read from disk so that the rest of the package can
// rely on it: settings in range, ids ahead of every row, slices non-nil, and
// every row's payee derived from its description.
func (b *Book) Normalise() {
	if strings.TrimSpace(b.Settings.BankLedger) == "" {
		b.Settings.BankLedger = "Bank Account"
	}
	if b.Settings.Currency != "PHP" {
		b.Settings.Currency = "INR"
	}
	if b.Settings.FuzzyPercent < MinFuzzyPercent || b.Settings.FuzzyPercent > MaxFuzzyPercent {
		b.Settings.FuzzyPercent = DefaultFuzzyPercent
	}
	if b.Categories == nil {
		b.Categories = []Category{}
	}
	if b.Rules == nil {
		b.Rules = []Rule{}
	}
	if b.Learned == nil {
		b.Learned = []Learned{}
	}
	if b.Transactions == nil {
		b.Transactions = []Txn{}
	}
	for i := range b.Transactions {
		t := &b.Transactions[i]
		t.Payee, t.VPA = Identify(t.Description)
		if t.ID >= b.NextTxnID {
			b.NextTxnID = t.ID + 1
		}
	}
	for _, rule := range b.Rules {
		if rule.ID >= b.NextRuleID {
			b.NextRuleID = rule.ID + 1
		}
	}
	if b.NextTxnID < 1 {
		b.NextTxnID = 1
	}
	if b.NextRuleID < 1 {
		b.NextRuleID = 1
	}
	b.sortTransactions()
}

func (b *Book) sortTransactions() {
	sort.SliceStable(b.Transactions, func(i, j int) bool {
		if b.Transactions[i].Date != b.Transactions[j].Date {
			return b.Transactions[i].Date < b.Transactions[j].Date
		}
		return b.Transactions[i].ID < b.Transactions[j].ID
	})
}

// ---------- settings ----------

// SetSettings validates and stores the owner's settings, then re-runs the
// categoriser because the fuzzy threshold may have moved.
func (b *Book) SetSettings(s Settings) error {
	s.BankLedger = strings.TrimSpace(s.BankLedger)
	s.Company = strings.TrimSpace(s.Company)
	if s.BankLedger == "" {
		return errors.New("the bank ledger needs a name")
	}
	if s.Currency != "INR" && s.Currency != "PHP" {
		return fmt.Errorf("currency %q is not INR or PHP", s.Currency)
	}
	if s.FuzzyPercent < MinFuzzyPercent || s.FuzzyPercent > MaxFuzzyPercent {
		return fmt.Errorf("the similarity threshold must be between %d and %d per cent", MinFuzzyPercent, MaxFuzzyPercent)
	}
	b.Settings = s
	b.Categorise()
	return nil
}

// ---------- categories ----------

func (b *Book) categoryIndex(name string) int {
	for i, c := range b.Categories {
		if strings.EqualFold(c.Name, name) {
			return i
		}
	}
	return -1
}

// KindOf returns the kind of a category, and false if there is no such head.
func (b *Book) KindOf(name string) (Kind, bool) {
	if i := b.categoryIndex(name); i >= 0 {
		return b.Categories[i].Kind, true
	}
	return "", false
}

// PutCategory adds a head when oldName is empty, and otherwise renames it or
// changes its kind. A rename follows through to every rule, learned payee and
// transaction that uses the head.
func (b *Book) PutCategory(oldName string, c Category) error {
	c.Name = strings.Join(strings.Fields(c.Name), " ")
	if c.Name == "" {
		return errors.New("a category needs a name")
	}
	if len(c.Name) > 60 {
		return errors.New("a category name is at most 60 characters")
	}
	if !validKind(c.Kind) {
		return fmt.Errorf("%q is not a kind: use income, expense, balance or contra", c.Kind)
	}
	if strings.EqualFold(c.Name, SuspenseLedger) {
		return fmt.Errorf("%q is the name the exports use for uncategorised transactions", SuspenseLedger)
	}
	existing := b.categoryIndex(c.Name)
	if oldName == "" {
		if existing >= 0 {
			return fmt.Errorf("there is already a category called %q", b.Categories[existing].Name)
		}
		b.Categories = append(b.Categories, c)
		return nil
	}
	at := b.categoryIndex(oldName)
	if at < 0 {
		return fmt.Errorf("there is no category called %q", oldName)
	}
	if existing >= 0 && existing != at {
		return fmt.Errorf("there is already a category called %q", b.Categories[existing].Name)
	}
	previous := b.Categories[at].Name
	b.Categories[at] = c
	if previous == c.Name {
		return nil
	}
	for i := range b.Rules {
		if b.Rules[i].Category == previous {
			b.Rules[i].Category = c.Name
		}
	}
	for i := range b.Learned {
		if b.Learned[i].Category == previous {
			b.Learned[i].Category = c.Name
		}
	}
	for i := range b.Transactions {
		if b.Transactions[i].Category == previous {
			b.Transactions[i].Category = c.Name
		}
	}
	return nil
}

// Removal says what went with a deleted category.
type Removal struct {
	Rules        int `json:"rules"`
	Learned      int `json:"learned"`
	Transactions int `json:"transactions"`
}

// RemoveCategory deletes a head, the rules and learned payees that pointed at
// it, and sends its transactions back through the categoriser.
func (b *Book) RemoveCategory(name string) (Removal, error) {
	at := b.categoryIndex(name)
	if at < 0 {
		return Removal{}, fmt.Errorf("there is no category called %q", name)
	}
	name = b.Categories[at].Name
	b.Categories = append(b.Categories[:at], b.Categories[at+1:]...)

	var out Removal
	rules := b.Rules[:0]
	for _, rule := range b.Rules {
		if rule.Category == name {
			out.Rules++
			continue
		}
		rules = append(rules, rule)
	}
	b.Rules = rules
	learned := b.Learned[:0]
	for _, l := range b.Learned {
		if l.Category == name {
			out.Learned++
			continue
		}
		learned = append(learned, l)
	}
	b.Learned = learned
	for i := range b.Transactions {
		if t := &b.Transactions[i]; t.Category == name {
			out.Transactions++
			*t = cleared(*t)
		}
	}
	b.Categorise()
	return out, nil
}

// cleared returns a transaction with its category taken away.
func cleared(t Txn) Txn {
	t.Category, t.Source, t.Confidence, t.Why = "", SourceNone, 0, ""
	return t
}

// ---------- rules ----------

// PutRule adds a rule when its ID is zero and otherwise replaces the rule with
// that ID. Every transaction the owner has not set by hand is then
// re-categorised.
func (b *Book) PutRule(rule Rule) (Rule, error) {
	rule.Keyword = strings.Join(strings.Fields(rule.Keyword), " ")
	if strings.Contains(rule.Keyword, "@") {
		rule.Keyword = strings.ToLower(rule.Keyword)
	} else {
		rule.Keyword = strings.ToUpper(rule.Keyword)
		if len(words(rule.Keyword)) == 0 {
			return Rule{}, errors.New("a rule needs a keyword with at least one letter or digit in it")
		}
	}
	if len(rule.Keyword) > 80 {
		return Rule{}, errors.New("a keyword is at most 80 characters")
	}
	if rule.Direction != "" && rule.Direction != In && rule.Direction != Out {
		return Rule{}, fmt.Errorf("direction %q is not in, out or empty", rule.Direction)
	}
	at := b.categoryIndex(rule.Category)
	if at < 0 {
		return Rule{}, fmt.Errorf("there is no category called %q", rule.Category)
	}
	rule.Category = b.Categories[at].Name

	if rule.ID == 0 {
		rule.ID = b.NextRuleID
		rule.Starter = false
		b.NextRuleID++
		b.Rules = append(b.Rules, rule)
	} else {
		found := false
		for i := range b.Rules {
			if b.Rules[i].ID == rule.ID {
				rule.Starter = false // an edited starter rule is the owner's now
				b.Rules[i] = rule
				found = true
			}
		}
		if !found {
			return Rule{}, fmt.Errorf("there is no rule %d", rule.ID)
		}
	}
	b.Categorise()
	return rule, nil
}

// RemoveRule deletes a rule and re-categorises.
func (b *Book) RemoveRule(id int) error {
	for i, rule := range b.Rules {
		if rule.ID == id {
			b.Rules = append(b.Rules[:i], b.Rules[i+1:]...)
			b.Categorise()
			return nil
		}
	}
	return fmt.Errorf("there is no rule %d", id)
}

// Forget drops what was learned about one payee and re-categorises. The
// transactions the owner set by hand keep their category.
func (b *Book) Forget(direction Direction, vpa, payee string) error {
	for i, l := range b.Learned {
		if l.Direction == direction && l.VPA == vpa && l.Payee == payee {
			b.Learned = append(b.Learned[:i], b.Learned[i+1:]...)
			b.Categorise()
			return nil
		}
	}
	return errors.New("nothing is learned for that payee")
}

// ClearTransactions removes every transaction and keeps the categories, the
// rules and everything learned, ready for the next statement.
func (b *Book) ClearTransactions() int {
	n := len(b.Transactions)
	b.Transactions = []Txn{}
	return n
}
