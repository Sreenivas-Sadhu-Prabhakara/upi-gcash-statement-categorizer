package categorize

import (
	"fmt"
	"sort"
	"strings"
)

// Categorise assigns a head to every transaction the owner has not set by
// hand, in this order:
//
//  1. what was learned from a correction about this exact payee (same UPI ID,
//     or the same cleaned-up name, going the same way);
//  2. a keyword rule;
//  3. a learned payee whose name is similar enough — reported as needing
//     confirmation, never as settled.
//
// A transaction the owner set by hand is never touched. Nothing else is
// remembered between runs, so the whole file can be re-categorised from the
// rules and the learned payees at any time: that is what every edit does.
func (b *Book) Categorise() {
	for i := range b.Transactions {
		t := &b.Transactions[i]
		if t.Source == SourceManual {
			if _, ok := b.KindOf(t.Category); ok {
				continue
			}
			// The head was deleted under it; fall through and re-decide.
		}
		*t = b.decide(*t)
	}
}

func (b *Book) decide(t Txn) Txn {
	t = cleared(t)
	if learned, ok := b.exactLearned(t); ok {
		t.Category, t.Source, t.Confidence = learned.Category, SourceLearned, 100
		t.Why = fmt.Sprintf("you put %s under %q before (%d time(s))", learnedSubject(learned), learned.Category, learned.Count)
		return t
	}
	if rule, ok := b.matchRule(t); ok {
		t.Category, t.Source, t.Confidence = rule.Category, SourceRule, 85
		origin := "your rule"
		if rule.Starter {
			origin = "a starter rule"
		}
		t.Why = fmt.Sprintf("%s: %q in the description", origin, rule.Keyword)
		return t
	}
	if learned, score, ok := b.nearestLearned(t); ok {
		t.Category, t.Source, t.Confidence = learned.Category, SourceFuzzy, score
		t.Why = fmt.Sprintf("%d%% like %q, which you put under %q — confirm it", score, learned.Payee, learned.Category)
		return t
	}
	t.Why = "nothing matched: pick a head and the tool will remember this payee"
	return t
}

func learnedSubject(l Learned) string {
	if l.VPA != "" {
		return l.VPA
	}
	return fmt.Sprintf("%q", l.Payee)
}

// exactLearned finds what was learned about this very payee. A UPI ID is the
// stronger key — a person's name on a narration varies, their UPI ID does not
// — so it is tried first.
func (b *Book) exactLearned(t Txn) (Learned, bool) {
	if t.VPA != "" {
		for _, l := range b.Learned {
			if l.VPA == t.VPA && l.Direction == t.Direction {
				return l, true
			}
		}
	}
	if t.Payee == "" {
		return Learned{}, false
	}
	for _, l := range b.Learned {
		if l.Payee == t.Payee && l.Direction == t.Direction {
			return l, true
		}
	}
	return Learned{}, false
}

// matchRule returns the rule that fits best: a rule the owner wrote beats a
// starter rule, and among equals the longer keyword wins, so "BANK CHARGES"
// is preferred to "CHARGE" and "GST ON" to "GST".
func (b *Book) matchRule(t Txn) (Rule, bool) {
	var best Rule
	found := false
	for _, rule := range b.Rules {
		if rule.Direction != "" && rule.Direction != t.Direction {
			continue
		}
		if !ruleMatches(rule, t) {
			continue
		}
		switch {
		case !found,
			!rule.Starter && best.Starter,
			rule.Starter == best.Starter && len(rule.Keyword) > len(best.Keyword):
			best, found = rule, true
		}
	}
	return best, found
}

// ruleMatches is true when the keyword is a UPI ID equal to the row's, or
// when its words appear next to each other and in order in the description.
// Whole words only: a rule for "OLA" does not fire on "SOLAR".
func ruleMatches(rule Rule, t Txn) bool {
	if strings.Contains(rule.Keyword, "@") {
		return t.VPA != "" && t.VPA == rule.Keyword
	}
	needle := words(rule.Keyword)
	if len(needle) == 0 {
		return false
	}
	haystack := words(t.Description)
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if equalWords(haystack[i:i+len(needle)], needle) {
			return true
		}
	}
	return false
}

func equalWords(a, b []string) bool {
	for i := range b {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// nearestLearned finds the learned payee whose name is most like this one,
// above the owner's threshold. The score is returned as whole per cent.
func (b *Book) nearestLearned(t Txn) (Learned, int, bool) {
	if t.Payee == "" {
		return Learned{}, 0, false
	}
	threshold := float64(b.Settings.FuzzyPercent) / 100
	best, bestScore := Learned{}, 0.0
	for _, l := range b.Learned {
		if l.Direction != t.Direction || l.Payee == "" {
			continue
		}
		score := Similarity(t.Payee, l.Payee)
		if score >= threshold && score > bestScore {
			best, bestScore = l, score
		}
	}
	if bestScore == 0 {
		return Learned{}, 0, false
	}
	return best, int(bestScore*100 + 0.5), true
}

// ---------- corrections ----------

// SetCategory is the correction the whole tool turns on: the owner puts one
// transaction under a head, and with learn set the tool remembers that payee
// so every other row from them — in this file and in next month's — lands
// there by itself. An empty category clears the row back to uncategorised and
// forgets nothing.
//
// The count returned is how many OTHER rows stopped needing review because of
// this one correction, which is what the interface reports back.
func (b *Book) SetCategory(id int, category string, learn bool) (Txn, int, error) {
	at := -1
	for i := range b.Transactions {
		if b.Transactions[i].ID == id {
			at = i
			break
		}
	}
	if at < 0 {
		return Txn{}, 0, fmt.Errorf("there is no transaction %d", id)
	}
	if strings.TrimSpace(category) == "" {
		b.Transactions[at] = b.decide(cleared(b.Transactions[at]))
		return b.Transactions[at], 0, nil
	}
	index := b.categoryIndex(category)
	if index < 0 {
		return Txn{}, 0, fmt.Errorf("there is no category called %q", category)
	}
	category = b.Categories[index].Name

	t := &b.Transactions[at]
	t.Category, t.Source, t.Confidence = category, SourceManual, 100
	t.Why = "you set this one"
	if learn {
		b.learn(*t, category)
	}

	// Everything else that is not set by hand is re-decided, so one
	// correction flows through the rest of the statement at once.
	before := b.needsReview()
	b.Categorise()
	return b.Transactions[at], before - b.needsReview(), nil
}

// Confirm accepts a fuzzy match as correct, which both settles that row and
// learns the payee's own spelling so the next one is exact.
func (b *Book) Confirm(id int) (Txn, int, error) {
	for _, t := range b.Transactions {
		if t.ID == id {
			if t.Category == "" {
				return Txn{}, 0, fmt.Errorf("transaction %d has no category to confirm", id)
			}
			return b.SetCategory(id, t.Category, true)
		}
	}
	return Txn{}, 0, fmt.Errorf("there is no transaction %d", id)
}

// learn records or reinforces what a correction says about a payee. A row
// that names nobody — "UPI/403215678901/Payment" — teaches nothing, because
// there would be no key to find it by next time.
func (b *Book) learn(t Txn, category string) {
	if t.Payee == "" && t.VPA == "" {
		return
	}
	for i := range b.Learned {
		l := &b.Learned[i]
		if l.Direction != t.Direction {
			continue
		}
		if (t.VPA != "" && l.VPA == t.VPA) || (l.VPA == "" && t.VPA == "" && l.Payee == t.Payee) {
			l.Payee, l.Category, l.Count = t.Payee, category, l.Count+1
			return
		}
	}
	b.Learned = append(b.Learned, Learned{
		Payee: t.Payee, VPA: t.VPA, Direction: t.Direction, Category: category, Count: 1,
	})
}

func (b *Book) needsReview() int {
	n := 0
	for _, t := range b.Transactions {
		if t.NeedsReview() {
			n++
		}
	}
	return n
}

// ---------- the books ----------

// Head is one line of the summary: what went through a category in the
// period, both ways.
type Head struct {
	Category string `json:"category"`
	Kind     Kind   `json:"kind"`
	In       Money  `json:"in"`
	Out      Money  `json:"out"`
	Net      Money  `json:"net"`
	Count    int    `json:"count"`
}

// Summary is the period's books: every head with its totals, the income and
// expense that make up the profit figure, and how much still wants a person's
// eye on it. What is uncategorised is reported on its own rather than folded
// in anywhere, so it cannot be mistaken for a result.
type Summary struct {
	From          string `json:"from"`
	To            string `json:"to"`
	Transactions  int    `json:"transactions"`
	TotalIn       Money  `json:"totalIn"`
	TotalOut      Money  `json:"totalOut"`
	Income        Money  `json:"income"`
	Expense       Money  `json:"expense"`
	Profit        Money  `json:"profit"`
	NeedsReview   int    `json:"needsReview"`
	UnassignedIn  Money  `json:"unassignedIn"`
	UnassignedOut Money  `json:"unassignedOut"`
	Heads         []Head `json:"heads"`
}

// InPeriod reports whether a date falls in a closed range. An empty bound is
// open: Summarise("", "") covers the whole book.
func InPeriod(date, from, to string) bool {
	if from != "" && date < from {
		return false
	}
	if to != "" && date > to {
		return false
	}
	return true
}

// Summarise adds the period up. Income less expense is the profit figure;
// balance-sheet and contra heads move money without touching it, which is the
// whole reason they are told apart. Anything uncategorised is reported on its
// own and left out of the profit, because guessing it either way would
// misstate the result.
func (b *Book) Summarise(from, to string) Summary {
	out := Summary{From: from, To: to, Heads: []Head{}}
	byHead := map[string]*Head{}
	for _, t := range b.Transactions {
		if !InPeriod(t.Date, from, to) {
			continue
		}
		out.Transactions++
		if t.Direction == In {
			out.TotalIn += t.Amount
		} else {
			out.TotalOut += t.Amount
		}
		if t.NeedsReview() {
			out.NeedsReview++
		}
		if t.Category == "" {
			if t.Direction == In {
				out.UnassignedIn += t.Amount
			} else {
				out.UnassignedOut += t.Amount
			}
			continue
		}
		head := byHead[t.Category]
		if head == nil {
			kind, _ := b.KindOf(t.Category)
			head = &Head{Category: t.Category, Kind: kind}
			byHead[t.Category] = head
		}
		head.Count++
		if t.Direction == In {
			head.In += t.Amount
		} else {
			head.Out += t.Amount
		}
		head.Net = head.In - head.Out
		switch head.Kind {
		case Income:
			out.Income += t.Signed()
		case Expense:
			out.Expense -= t.Signed() // an expense is money out, counted positive
		}
	}
	out.Profit = out.Income - out.Expense
	for _, head := range byHead {
		out.Heads = append(out.Heads, *head)
	}
	kindOrder := map[Kind]int{Income: 0, Expense: 1, BalanceSheet: 2, Contra: 3}
	sort.Slice(out.Heads, func(i, j int) bool {
		a, c := out.Heads[i], out.Heads[j]
		if kindOrder[a.Kind] != kindOrder[c.Kind] {
			return kindOrder[a.Kind] < kindOrder[c.Kind]
		}
		if a.Net != c.Net {
			return absMoney(a.Net) > absMoney(c.Net)
		}
		return a.Category < c.Category
	})
	return out
}

func absMoney(m Money) Money {
	if m < 0 {
		return -m
	}
	return m
}

// Review lists the transactions in the period that want a person's eye,
// worst first: the ones nothing matched, then the approximate matches.
func (b *Book) Review(from, to string) []Txn {
	var out []Txn
	for _, t := range b.Transactions {
		if InPeriod(t.Date, from, to) && t.NeedsReview() {
			out = append(out, t)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i].Source == SourceNone) != (out[j].Source == SourceNone) {
			return out[i].Source == SourceNone
		}
		return out[i].Amount > out[j].Amount
	})
	return out
}

// Period is the span of dates the book holds, for the interface to open on.
func (b *Book) Period() (from, to string) {
	for _, t := range b.Transactions {
		if from == "" || t.Date < from {
			from = t.Date
		}
		if to == "" || t.Date > to {
			to = t.Date
		}
	}
	return from, to
}
