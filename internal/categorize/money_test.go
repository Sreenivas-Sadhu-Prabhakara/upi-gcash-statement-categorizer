package categorize

import "testing"

func TestParseAmount(t *testing.T) {
	cases := []struct {
		raw      string
		want     Money
		negative bool
		marker   string
		empty    bool
	}{
		{raw: "1,23,456.78", want: 12345678},
		{raw: "1,250.00", want: 125000},
		{raw: "₹ 500", want: 50000},
		{raw: "PHP 1,250.00", want: 125000},
		{raw: "Rs. 2,000", want: 200000},
		{raw: "500", want: 50000},
		{raw: "500.5", want: 50050},
		{raw: "0.05", want: 5},
		{raw: ".75", want: 75},
		{raw: "(500.00)", want: 50000, negative: true},
		{raw: "-500", want: 50000, negative: true},
		{raw: "500.00-", want: 50000, negative: true},
		{raw: "+500.00", want: 50000},
		{raw: "500.00 Dr", want: 50000, marker: "DR"},
		{raw: "1,000.00 CR", want: 100000, marker: "CR"},
		{raw: "DR. 340.00", want: 34000, marker: "DR"},
		{raw: "", empty: true},
		{raw: "  ", empty: true},
		{raw: "-", empty: true},
		{raw: "NIL", empty: true},
	}
	for _, c := range cases {
		got, err := parseAmount(c.raw)
		if err != nil {
			t.Errorf("parseAmount(%q): %v", c.raw, err)
			continue
		}
		if got.empty != c.empty {
			t.Errorf("parseAmount(%q).empty = %v, want %v", c.raw, got.empty, c.empty)
		}
		if got.value != c.want {
			t.Errorf("parseAmount(%q) = %d, want %d", c.raw, got.value, c.want)
		}
		if got.negative != c.negative {
			t.Errorf("parseAmount(%q).negative = %v, want %v", c.raw, got.negative, c.negative)
		}
		if got.marker != c.marker {
			t.Errorf("parseAmount(%q).marker = %q, want %q", c.raw, got.marker, c.marker)
		}
	}
}

// A statement amount is read digit by digit into whole paise or centavos, so
// the tenth-of-a-cent amounts that break a binary float are exact here, and
// an amount with more precision than the currency has is refused rather than
// silently rounded.
func TestParseAmountIsExact(t *testing.T) {
	var total Money
	for i := 0; i < 10; i++ {
		cell, err := parseAmount("0.10")
		if err != nil {
			t.Fatalf("parseAmount: %v", err)
		}
		total += cell.value
	}
	if total != 100 {
		t.Errorf("ten lots of 0.10 came to %s, want 1.00", total)
	}
}

func TestParseAmountRefuses(t *testing.T) {
	for _, raw := range []string{"abc", "1.234", "12,34,567,890,123,456.00", "1.2.3", "**", "1,0O0.00"} {
		if cell, err := parseAmount(raw); err == nil {
			t.Errorf("parseAmount(%q) = %d, want an error", raw, cell.value)
		}
	}
}

func TestMoneyString(t *testing.T) {
	cases := map[Money]string{0: "0.00", 5: "0.05", 50: "0.50", 100: "1.00", 123456: "1234.56", -50000: "-500.00"}
	for in, want := range cases {
		if got := in.String(); got != want {
			t.Errorf("Money(%d).String() = %q, want %q", int64(in), got, want)
		}
	}
}

func TestDecimalHasNoSign(t *testing.T) {
	if got := Decimal(-125000); got != "1250.00" {
		t.Errorf("Decimal(-125000) = %q, want 1250.00", got)
	}
}
