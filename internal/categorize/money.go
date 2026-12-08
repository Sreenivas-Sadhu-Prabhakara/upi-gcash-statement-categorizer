// Package categorize turns a bank, UPI or wallet statement into categorised
// books: it reads the CSV, works out who each transaction was with, assigns an
// income or expense head from rules and from what the owner has corrected
// before, and writes the result out for an accounting program.
//
// It is pure logic with no I/O beyond the readers and writers it is handed.
package categorize

import (
	"fmt"
	"strings"
)

// Money is an amount in minor units: paise or centavos. Statement amounts are
// parsed digit by digit into this and never pass through a binary float.
type Money int64

// String renders the amount with two decimals and no grouping, e.g. "-1234.50".
func (m Money) String() string {
	sign := ""
	v := int64(m)
	if v < 0 {
		sign = "-"
		v = -v
	}
	return fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)
}

// amountCell is what one amount cell of a statement says.
type amountCell struct {
	value    Money  // always zero or positive
	negative bool   // written with a minus sign or in brackets
	marker   string // "DR" or "CR" when the cell carries one, else ""
	empty    bool
}

// currencyWords are stripped from an amount cell before it is read. "RS." has
// to go before the digits are looked at because of its full stop.
var currencyWords = []string{"RS.", "RS", "INR", "PHP", "₹", "₱", "P"}

// parseAmount reads one amount cell the way Indian and Philippine statements
// write them: "1,23,456.78", "₹ 500", "PHP 1,250.00", "(500.00)", "500.00 Dr",
// "-500", "500.00-". A comma is always a thousands separator. More than two
// decimals is refused rather than rounded.
func parseAmount(raw string) (amountCell, error) {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if s == "" || s == "-" || s == "--" || s == "NIL" {
		return amountCell{empty: true}, nil
	}
	var cell amountCell
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		cell.negative = true
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	for _, marker := range []string{"DR", "CR"} {
		switch {
		case strings.HasSuffix(s, marker+"."):
			cell.marker, s = marker, strings.TrimSuffix(s, marker+".")
		case strings.HasSuffix(s, marker):
			cell.marker, s = marker, strings.TrimSuffix(s, marker)
		case strings.HasPrefix(s, marker):
			cell.marker, s = marker, strings.TrimPrefix(strings.TrimPrefix(s, marker), ".")
		}
	}
	s = strings.TrimSpace(s)
	for _, word := range currencyWords {
		s = strings.TrimSpace(strings.TrimPrefix(s, word))
		s = strings.TrimSpace(strings.TrimSuffix(s, word))
	}
	switch {
	case strings.HasPrefix(s, "-"):
		cell.negative, s = true, s[1:]
	case strings.HasSuffix(s, "-"):
		cell.negative, s = true, s[:len(s)-1]
	case strings.HasPrefix(s, "+"):
		s = s[1:]
	}
	s = strings.NewReplacer(",", "", " ", "").Replace(s)

	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" && frac == "" {
		return amountCell{}, fmt.Errorf("%q is not an amount", raw)
	}
	if len(frac) > 2 {
		return amountCell{}, fmt.Errorf("%q has more than two decimals", raw)
	}
	if len(whole) > 13 {
		return amountCell{}, fmt.Errorf("%q is too large to be an amount", raw)
	}
	digits := whole + (frac + "00")[:2]
	var v int64
	for _, r := range digits {
		if r < '0' || r > '9' {
			return amountCell{}, fmt.Errorf("%q is not an amount", raw)
		}
		v = v*10 + int64(r-'0')
	}
	cell.value = Money(v)
	return cell, nil
}
