package categorize

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Dates are kept as "YYYY-MM-DD" strings: they sort correctly as text, they
// are what an <input type="date"> speaks, and a statement has no time zone.

var monthNames = map[string]int{
	"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6,
	"jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12,
}

// dateTokens splits a date cell into runs of digits and runs of letters, so
// "15-Jan-2024 10:30 AM", "2024-01-15T10:30:00" and "15Jan24" all come apart
// the same way.
func dateTokens(raw string) []string {
	var tokens []string
	var current []rune
	var digits bool
	flush := func() {
		if len(current) > 0 {
			tokens = append(tokens, string(current))
			current = current[:0]
		}
	}
	for _, r := range raw {
		switch {
		case unicode.IsDigit(r):
			if len(current) > 0 && !digits {
				flush()
			}
			digits = true
			current = append(current, r)
		case unicode.IsLetter(r):
			if len(current) > 0 && digits {
				flush()
			}
			digits = false
			current = append(current, r)
		default:
			flush()
		}
	}
	flush()
	return tokens
}

// dateParts is a date cell with its three fields found but, for an all-numeric
// date that does not start with the year, not yet told apart.
type dateParts struct {
	year, month, day int  // set when the cell is unambiguous
	a, b             int  // first and second number when the order is open
	open             bool // true when a/b could be day/month or month/day
}

func splitDate(raw string) (dateParts, error) {
	bad := fmt.Errorf("%q is not a date", strings.TrimSpace(raw))
	tokens := dateTokens(raw)
	if len(tokens) == 1 && len(tokens[0]) == 8 { // 20240115
		tokens = []string{tokens[0][:4], tokens[0][4:6], tokens[0][6:]}
	}
	if len(tokens) < 3 {
		return dateParts{}, bad
	}
	tokens = tokens[:3]

	var numbers []int
	var widths []int
	month := 0
	for _, token := range tokens {
		if n, err := strconv.Atoi(token); err == nil {
			numbers = append(numbers, n)
			widths = append(widths, len(token))
			continue
		}
		if len(token) < 3 || month != 0 {
			return dateParts{}, bad
		}
		month = monthNames[strings.ToLower(token[:3])]
		if month == 0 {
			return dateParts{}, bad
		}
	}

	year := func(n, width int) int {
		if width <= 2 {
			return 2000 + n // a two-digit year on a statement is this century
		}
		return n
	}
	switch {
	case month != 0 && len(numbers) == 2: // 15 Jan 2024, Jan 15 2024, 2024 Jan 15
		if widths[0] == 4 {
			return dateParts{year: numbers[0], month: month, day: numbers[1]}, nil
		}
		return dateParts{year: year(numbers[1], widths[1]), month: month, day: numbers[0]}, nil
	case len(numbers) == 3 && widths[0] == 4: // 2024-01-15
		return dateParts{year: numbers[0], month: numbers[1], day: numbers[2]}, nil
	case len(numbers) == 3:
		return dateParts{year: year(numbers[2], widths[2]), a: numbers[0], b: numbers[1], open: true}, nil
	}
	return dateParts{}, bad
}

// parseDate reads one date cell. dayFirst settles 05/04/2024: true reads it as
// 5 April, false as 4 May. It has no say over a date that is not ambiguous.
func parseDate(raw string, dayFirst bool) (string, error) {
	parts, err := splitDate(raw)
	if err != nil {
		return "", err
	}
	if parts.open {
		parts.day, parts.month = parts.a, parts.b
		if !dayFirst {
			parts.day, parts.month = parts.b, parts.a
		}
	}
	t := time.Date(parts.year, time.Month(parts.month), parts.day, 0, 0, 0, 0, time.UTC)
	if t.Year() != parts.year || int(t.Month()) != parts.month || t.Day() != parts.day ||
		parts.year < 1990 || parts.year > 2100 {
		return "", fmt.Errorf("%q is not a date", strings.TrimSpace(raw))
	}
	return t.Format("2006-01-02"), nil
}

// DateOrder is what a column of dates says about itself.
type DateOrder string

const (
	OrderClear      DateOrder = "clear"       // named months or year-first: nothing to decide
	OrderDayFirst   DateOrder = "day-first"   // some date has a first number above 12
	OrderMonthFirst DateOrder = "month-first" // some date has a second number above 12
	OrderAmbiguous  DateOrder = "ambiguous"   // every date reads both ways
	OrderConflict   DateOrder = "conflict"    // the column contradicts itself
)

// detectDateOrder looks down a column of date cells for the one that gives the
// order away: 25/04/2024 can only be day-first. Cells that are not dates are
// ignored here; Parse reports them.
func detectDateOrder(cells []string) DateOrder {
	open, dayFirst, monthFirst := false, false, false
	for _, cell := range cells {
		parts, err := splitDate(cell)
		if err != nil || !parts.open {
			continue
		}
		open = true
		if parts.a > 12 {
			dayFirst = true
		}
		if parts.b > 12 {
			monthFirst = true
		}
	}
	switch {
	case dayFirst && monthFirst:
		return OrderConflict
	case dayFirst:
		return OrderDayFirst
	case monthFirst:
		return OrderMonthFirst
	case open:
		return OrderAmbiguous
	}
	return OrderClear
}
