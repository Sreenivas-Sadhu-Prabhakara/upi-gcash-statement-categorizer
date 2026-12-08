package categorize

import "testing"

func TestIdentify(t *testing.T) {
	cases := []struct {
		description string
		payee       string
		vpa         string
	}{
		{
			"UPI/DR/403215678901/RAMESH KIRANA/YESB/rameshkirana@ybl/Payment",
			"RAMESH KIRANA", "rameshkirana@ybl",
		},
		{
			"NEFT-HDFCN52026040112345-ACME SUPPLIES PVT LTD-INV 223",
			"ACME SUPPLIES PVT LTD INV", "",
		},
		{
			"Send Money to JUAN DELA CRUZ 09171234567",
			"JUAN DELA CRUZ", "",
		},
		{
			"UPI/403215678901/Payment",
			"", "",
		},
		{
			"POS 4567XXXXXX1234 BIG BAZAAR BENGALURU",
			"BIG BAZAAR BENGALURU", "",
		},
		{
			// A slash narration whose fields are all rail words and numbers
			// names nobody, so there is nothing to learn it by.
			"UPI/DR/403215678901/", "", "",
		},
		{
			// A hyphen is part of the name here, so the line is not split on
			// one; the whole line is cleaned up instead.
			"Pay QR to ALDRIN SARI-SARI SUPPLY", "ALDRIN SARI SARI SUPPLY", "",
		},
		{
			"BY TRANSFER FROM SUNITA DEVI",
			"SUNITA DEVI", "",
		},
		{
			"IMPS/P2A/612345678901/A2B FOODS/payment for 7ELEVEN",
			"A2B FOODS", "", // the remark after the name is left out of the key
		},
	}
	for _, c := range cases {
		payee, vpa := Identify(c.description)
		if payee != c.payee {
			t.Errorf("Identify(%q) payee = %q, want %q", c.description, payee, c.payee)
		}
		if vpa != c.vpa {
			t.Errorf("Identify(%q) vpa = %q, want %q", c.description, vpa, c.vpa)
		}
	}
}

// An e-mail address in a narration is not a UPI ID, so it must not become the
// key everything about a payee is remembered under.
func TestIdentifyIgnoresEmail(t *testing.T) {
	_, vpa := Identify("NEFT ACME SUPPLIES accounts@acme.co.in INV 9")
	if vpa != "" {
		t.Errorf("Identify took %q from an e-mail address as a UPI ID", vpa)
	}
}

func TestSimilarity(t *testing.T) {
	near := []struct{ a, b string }{
		{"RAMESH KIRANA STORE", "RAMESH KIRANA STORES"},
		{"ACME SUPPLIES PVT LTD", "ACME SUPPLIES PVT LT"},
		{"JUAN DELA CRUZ", "JUAN DELA CRUZ JR"},
	}
	for _, c := range near {
		if got := Similarity(c.a, c.b); got < 0.7 {
			t.Errorf("Similarity(%q, %q) = %.2f, want at least 0.70", c.a, c.b, got)
		}
	}
	far := []struct{ a, b string }{
		{"RAMESH KIRANA", "MERALCO"},
		{"ACME SUPPLIES", "SUNITA DEVI"},
		{"", "RAMESH"},
	}
	for _, c := range far {
		if got := Similarity(c.a, c.b); got > 0.4 {
			t.Errorf("Similarity(%q, %q) = %.2f, want below 0.40", c.a, c.b, got)
		}
	}
	if got := Similarity("RAMESH", "RAMESH"); got != 1 {
		t.Errorf("Similarity of a name with itself = %.2f, want 1", got)
	}
}
