package categorize

import "testing"

func TestParseDate(t *testing.T) {
	cases := []struct {
		raw      string
		dayFirst bool
		want     string
	}{
		{"2026-01-15", true, "2026-01-15"},
		{"15-Jan-2026", true, "2026-01-15"},
		{"15/01/2026", true, "2026-01-15"},
		{"01/15/2026", false, "2026-01-15"},
		{"15-01-26", true, "2026-01-15"},
		{"15 Jan 26", true, "2026-01-15"},
		{"Jan 15, 2026", true, "2026-01-15"},
		{"2026 Jan 15", true, "2026-01-15"},
		{"20260115", true, "2026-01-15"},
		{"15-Jan-2026 10:30 AM", true, "2026-01-15"},
		{"2026-01-15T10:30:00", true, "2026-01-15"},
		{"15Jan26", true, "2026-01-15"},
		{"05/04/2026", true, "2026-04-05"},
		{"05/04/2026", false, "2026-05-04"},
	}
	for _, c := range cases {
		got, err := parseDate(c.raw, c.dayFirst)
		if err != nil {
			t.Errorf("parseDate(%q, %v): %v", c.raw, c.dayFirst, err)
			continue
		}
		if got != c.want {
			t.Errorf("parseDate(%q, %v) = %q, want %q", c.raw, c.dayFirst, got, c.want)
		}
	}
}

func TestParseDateRefuses(t *testing.T) {
	// A day above twelve read month-first is refused here rather than guessed
	// at; it is detectDateOrder's job to settle the column before this is
	// called, which is what ReadStatement does.
	for _, raw := range []string{"", "Closing balance", "31/02/2026", "2026-13-01", "15-Jen-2026", "1899-01-01", "32/01/2026"} {
		if got, err := parseDate(raw, true); err == nil {
			t.Errorf("parseDate(%q) = %q, want an error", raw, got)
		}
	}
}

func TestDetectDateOrder(t *testing.T) {
	cases := []struct {
		name  string
		cells []string
		want  DateOrder
	}{
		{"iso", []string{"2026-01-15", "2026-02-20"}, OrderClear},
		{"named month", []string{"15-Jan-2026"}, OrderClear},
		{"day above twelve first", []string{"05/04/2026", "25/04/2026"}, OrderDayFirst},
		{"day above twelve second", []string{"04/25/2026"}, OrderMonthFirst},
		{"both readable", []string{"05/04/2026", "03/02/2026"}, OrderAmbiguous},
		{"contradicts itself", []string{"25/04/2026", "04/25/2026"}, OrderConflict},
		{"non-dates ignored", []string{"Opening balance", "25/04/2026"}, OrderDayFirst},
	}
	for _, c := range cases {
		if got := detectDateOrder(c.cells); got != c.want {
			t.Errorf("%s: detectDateOrder = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestInPeriod(t *testing.T) {
	cases := []struct {
		date, from, to string
		want           bool
	}{
		{"2026-01-15", "", "", true},
		{"2026-01-15", "2026-01-01", "2026-01-31", true},
		{"2026-01-15", "2026-01-15", "2026-01-15", true},
		{"2026-01-15", "2026-02-01", "", false},
		{"2026-01-15", "", "2026-01-14", false},
	}
	for _, c := range cases {
		if got := InPeriod(c.date, c.from, c.to); got != c.want {
			t.Errorf("InPeriod(%q, %q, %q) = %v, want %v", c.date, c.from, c.to, got, c.want)
		}
	}
}
