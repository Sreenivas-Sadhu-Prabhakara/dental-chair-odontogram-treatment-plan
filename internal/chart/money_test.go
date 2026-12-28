package chart

import "testing"

func TestParseMinor(t *testing.T) {
	ok := map[string]int64{"1500": 150000, "1,500.5": 150050, "₹ 1,50,000.00": 15000000, "₱799.99": 79999, "0": 0, ".5": 50, "0.05": 5}
	for raw, want := range ok {
		got, err := ParseMinor(raw)
		if err != nil || got != want {
			t.Errorf("%q: %d, %v; want %d", raw, got, err, want)
		}
	}
	for _, raw := range []string{"", "-100", "1.234", "12a", "1.", "1e3", "999999999999999"} {
		if _, err := ParseMinor(raw); err == nil {
			t.Errorf("%q accepted", raw)
		}
	}
}

func TestFormatMinor(t *testing.T) {
	cases := []struct {
		c    Currency
		v    int64
		want string
	}{
		{INR, 15000000, "₹1,50,000.00"},
		{INR, 123456789, "₹12,34,567.89"},
		{INR, 99900, "₹999.00"},
		{INR, 5, "₹0.05"},
		{PHP, 15000000, "₱150,000.00"},
		{PHP, 123456789, "₱1,234,567.89"},
	}
	for _, c := range cases {
		if got := FormatMinor(c.c, c.v); got != c.want {
			t.Errorf("%s %d: %q want %q", c.c, c.v, got, c.want)
		}
	}
}

func TestKeyAndLookalike(t *testing.T) {
	if Key("LOT-4471 b") != Key("lot4471B") {
		t.Error("batch typings differ")
	}
	if !Lookalike(Key("Asha Rao"), Key("Asha Raoo")) || !Lookalike("4471b", "4417b") {
		t.Error("near misses not caught")
	}
	if Lookalike("ravi", "priya") || Lookalike("a1", "a1") {
		t.Error("false look-alike")
	}
}
