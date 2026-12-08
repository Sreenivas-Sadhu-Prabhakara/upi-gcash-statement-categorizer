package categorize

import (
	"regexp"
	"strings"
	"unicode"
)

// A statement line names the other party somewhere inside a string the bank
// assembled for its own purposes:
//
//	UPI/DR/403215678901/RAMESH KIRANA/YESB/rameshkirana@ybl/Payment
//	NEFT-HDFCN52024040112345-ACME SUPPLIES PVT LTD-INV 223
//	Send Money to JUAN DELA CRUZ 09171234567
//
// Two things in there identify the payee from one month to the next: a UPI ID
// when there is one, and the name once the reference numbers, bank codes and
// payment-rail words are taken away. Everything learned from a correction is
// keyed on those two.

// vpaPattern finds a UPI ID (a virtual payment address): name@handle.
var vpaPattern = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9._-]*@[A-Za-z][A-Za-z0-9]+`)

// railWords say how money moved, not who it moved to, so they are left out of
// the payee name. This is the tool's own list, not anybody's standard.
var railWords = map[string]bool{
	"UPI": true, "IMPS": true, "NEFT": true, "RTGS": true, "NACH": true, "ACH": true, "ECS": true,
	"POS": true, "DR": true, "CR": true, "TO": true, "FROM": true, "BY": true, "VIA": true,
	"TRANSFER": true, "TRF": true, "TFR": true, "PAYMENT": true, "PAID": true, "PAY": true,
	"REF": true, "NO": true, "TXN": true, "TRANSACTION": true, "MOB": true, "INB": true, "MB": true,
	"P2A": true, "P2M": true, "P2P": true, "P2V": true, "SENT": true, "SEND": true, "RECEIVED": true,
	"MONEY": true, "GCASH": true, "THE": true, "OF": true, "FOR": true, "AND": true,
	"QR": true, "BILLS": true, "BILL": true, "WDL": true, "DEP": true,
}

// findVPA returns the first UPI ID in a description, lower-cased, or "". An
// e-mail address looks the same up to the "@", so a match that carries on into
// ".com" is not taken.
func findVPA(description string) (vpa string, start, end int) {
	for _, loc := range vpaPattern.FindAllStringIndex(description, -1) {
		if loc[1] < len(description) && description[loc[1]] == '.' {
			continue
		}
		return strings.ToLower(description[loc[0]:loc[1]]), loc[0], loc[1]
	}
	return "", 0, 0
}

// words splits text into upper-case runs of letters and digits.
func words(text string) []string {
	return strings.FieldsFunc(strings.ToUpper(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// isReference reports whether a word is a reference number, an account number,
// an IFSC-style bank code or a date rather than part of a name: it is all
// digits, or it has three or more digits in it. "7ELEVEN" and "A2B" survive.
func isReference(word string) bool {
	digits := 0
	for _, r := range word {
		if unicode.IsDigit(r) {
			digits++
		}
	}
	return digits == len([]rune(word)) || digits >= 3
}

// Identify works out who a statement line was with. payee is the name with the
// noise taken out, in upper case; vpa is the UPI ID if the line has one. Either
// may be empty: "UPI/403215678901/Payment" names nobody.
//
// A slash-delimited UPI narration puts the other party in a field of its own
// and the sender's remark in another, so the first field that reads as a name
// is taken and the rest left alone. Joining the whole line instead would fold
// this month's remark — "Covers", "Stock", "Payment for 12 bags" — into the
// key, and the same supplier would look like a new payee every time.
//
// shortcut: only the slash layout is split this way. A hyphen cannot be used
// for it, because a hyphen is also part of names a statement prints, as in
// "ALDRIN SARI-SARI SUPPLY". A hyphen narration therefore keeps its remark in
// the name, where the similarity match has to cover it.
func Identify(description string) (payee, vpa string) {
	vpa, start, end := findVPA(description)
	if vpa != "" {
		description = description[:start] + " " + description[end:]
	}
	if fields := strings.Split(description, "/"); len(fields) >= 3 {
		for _, field := range fields {
			if kept := nameWords(field); len(kept) > 0 {
				return strings.Join(kept, " "), vpa
			}
		}
		return "", vpa
	}
	return strings.Join(nameWords(description), " "), vpa
}

// nameWords is the words of a piece of text that could be part of a name:
// everything that is not a payment-rail word and not a reference number.
func nameWords(text string) []string {
	var kept []string
	for _, word := range words(text) {
		if railWords[word] || isReference(word) {
			continue
		}
		kept = append(kept, word)
	}
	return kept
}

// trigrams is the set of three-character windows over a padded name.
func trigrams(name string) map[string]bool {
	padded := []rune(" " + name + " ")
	set := make(map[string]bool, len(padded))
	for i := 0; i+3 <= len(padded); i++ {
		set[string(padded[i:i+3])] = true
	}
	return set
}

// Similarity scores two payee names from 0 to 1 with the Sørensen–Dice
// coefficient over character trigrams: twice the trigrams they share over the
// trigrams they have between them. "RAMESH KIRANA STORE" against "RAMESH KIRANA
// STORES" scores about 0.95; two unrelated names score near zero. It forgives a
// dropped letter, a plural, a truncated name and a trailing remark, which is
// what bank narrations do to a name.
func Similarity(a, b string) float64 {
	if a == "" || b == "" {
		return 0
	}
	return dice(trigrams(a), trigrams(b))
}

func dice(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	shared := 0
	for gram := range a {
		if b[gram] {
			shared++
		}
	}
	return 2 * float64(shared) / float64(len(a)+len(b))
}
