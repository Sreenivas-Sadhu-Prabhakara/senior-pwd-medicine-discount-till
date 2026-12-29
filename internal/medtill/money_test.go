package medtill

import "testing"

func TestParsePesosAcceptsWellFormedGrouping(t *testing.T) {
	cases := map[string]Centavos{
		"1120":          112000,
		"1120.5":        112050,
		"1,120.00":      112000,
		"₱1,120.00":     112000,
		"PHP 15":        1500,
		"100,000":       10000000,
		"1,00,000":      10000000, // Indian grouping
		"12,34,567.89":  123456789,
		"1,234,567.89":  123456789,
		"0.01":          1,
		" 7.25 ":        725,
		"10,000,000.00": 1000000000,
	}
	for in, want := range cases {
		got, err := ParsePesos(in)
		if err != nil || got != want {
			t.Errorf("ParsePesos(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
}

// Trap 25: a comma that is not a thousands separator must be refused, never stripped.
func TestParsePesosRefusesMisplacedCommasAndDecimals(t *testing.T) {
	for _, in := range []string{"1,12", "80,50", "1,00,00", "1,5", "12,3456", ",500", "1.005", "-5", "", "abc", "1.2.3", "10,000,000.01", "1e3"} {
		if got, err := ParsePesos(in); err == nil {
			t.Errorf("ParsePesos(%q) = %d, want a refusal", in, got)
		}
	}
	_, err := ParsePesos("80,50")
	if err == nil || !contains(err.Error(), `"80,50"`) {
		t.Errorf("the refusal should quote what was typed, got %v", err)
	}
}

// Every value the tool writes into an input must read back through the same parser.
func TestFormatRoundTrips(t *testing.T) {
	for _, c := range []Centavos{0, 1, 99, 100, 112000, 123456789, 100000000, MaxAmount} {
		for _, text := range []string{c.Format(), c.Plain()} {
			back, err := ParsePesos(text)
			if err != nil || back != c {
				t.Errorf("%d written as %q reads back as %d, %v", c, text, back, err)
			}
		}
	}
	if got := Centavos(112000).Format(); got != "1,120.00" {
		t.Errorf("Format = %q", got)
	}
}

func TestMulDivHalfUp(t *testing.T) {
	cases := []struct {
		a        Centavos
		num, den int64
		want     Centavos
	}{
		{5, 1, 2, 3}, // 2.5 -> 3
		{4, 1, 2, 2}, // exact
		{112000, 10000, 11200, 100000},
		{5, 10000, 11200, 4}, // 4.46 -> 4
		{100000, 2000, 10000, 20000},
		{3, 2000, 10000, 1}, // 0.6 -> 1
		{2, 2000, 10000, 0}, // 0.4 -> 0
	}
	for _, c := range cases {
		if got := mulDivHalfUp(c.a, c.num, c.den); got != c.want {
			t.Errorf("mulDivHalfUp(%d,%d,%d) = %d, want %d", c.a, c.num, c.den, got, c.want)
		}
	}
}

func TestParsePercent(t *testing.T) {
	if bp, err := ParsePercent("12"); err != nil || bp != 1200 {
		t.Errorf("12 -> %d %v", bp, err)
	}
	if bp, err := ParsePercent("12.5"); err != nil || bp != 1250 {
		t.Errorf("12.5 -> %d %v", bp, err)
	}
	if _, err := ParsePercent("1,2"); err == nil {
		t.Error("1,2 should be refused")
	}
	if bpText(1250) != "12.5" || bpText(2000) != "20" || bpText(1205) != "12.05" {
		t.Error("bpText")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
