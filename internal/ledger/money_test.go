package ledger

import (
	"encoding/json"
	"testing"
)

func TestParseMoney(t *testing.T) {
	cases := []struct {
		raw  string
		want Money
	}{
		{"", 0},
		{"0", 0},
		{"1800", 180000},
		{"1800.00", 180000},
		{"1800.5", 180050},
		{"1800.50", 180050},
		{"1,800.50", 180050},
		{"1,23,456.78", 12345678},
		{"123,456.78", 12345678},
		{"₹1,800.50", 180050},
		{"₱1,800.50", 180050},
		{" 45.50 ", 4550},
		{".99", 99},
		{"-250", -25000},
		{"+250", 25000},
		{"0.01", 1},
		{"0.1", 10},
		{"1 800", 180000}, // a statement that groups with spaces
	}
	for _, c := range cases {
		got, err := ParseMoney(c.raw)
		if err != nil {
			t.Errorf("ParseMoney(%q): %v", c.raw, err)
			continue
		}
		if got != c.want {
			t.Errorf("ParseMoney(%q) = %d, want %d", c.raw, got, c.want)
		}
	}
}

func TestParseMoneyRefusesWhatItCannotHoldExactly(t *testing.T) {
	// A third decimal place is a mistake, not a rounding problem. Accepting it
	// would mean the register silently disagrees with whatever was typed.
	for _, raw := range []string{"1800.555", "45.5555", "abc", "1800.5x", "1.2.3", "₹", "-", "1.800,50"} {
		if got, err := ParseMoney(raw); err == nil {
			t.Errorf("ParseMoney(%q) = %d, want an error", raw, got)
		}
	}
}

func TestMoneyStringAndFormat(t *testing.T) {
	cases := []struct {
		amount Money
		plain  string
		inr    string
		php    string
	}{
		{0, "0.00", "₹0.00", "₱0.00"},
		{1, "0.01", "₹0.01", "₱0.01"},
		{55738, "557.38", "₹557.38", "₱557.38"},
		{180050, "1800.50", "₹1,800.50", "₱1,800.50"},
		{12345678, "123456.78", "₹1,23,456.78", "₱123,456.78"},
		{1234567890, "12345678.90", "₹1,23,45,678.90", "₱12,345,678.90"},
		{-9262, "-92.62", "-₹92.62", "-₱92.62"},
	}
	for _, c := range cases {
		if got := c.amount.String(); got != c.plain {
			t.Errorf("Money(%d).String() = %q, want %q", c.amount, got, c.plain)
		}
		if got := c.amount.Format(INR); got != c.inr {
			t.Errorf("Money(%d).Format(INR) = %q, want %q", c.amount, got, c.inr)
		}
		if got := c.amount.Format(PHP); got != c.php {
			t.Errorf("Money(%d).Format(PHP) = %q, want %q", c.amount, got, c.php)
		}
	}
}

func TestMoneyJSONKeepsTheInteger(t *testing.T) {
	raw, err := json.Marshal(Money(55738))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "55738" {
		t.Fatalf("marshalled to %s, want the raw minor units", raw)
	}

	var back Money
	if err := json.Unmarshal([]byte(`55738`), &back); err != nil || back != 55738 {
		t.Fatalf("unmarshal integer: %v, %d", err, back)
	}
	if err := json.Unmarshal([]byte(`"557.38"`), &back); err != nil || back != 55738 {
		t.Fatalf("unmarshal decimal string: %v, %d", err, back)
	}
	// A float in the data file is refused rather than accepted and rounded.
	// Once an amount has been through a float it is no longer certain, and
	// hiding that would defeat the point of holding money as an integer.
	if err := json.Unmarshal([]byte(`557.38`), &back); err == nil {
		t.Fatal("a float amount was accepted; it must be refused")
	}
}

func TestParseQty(t *testing.T) {
	cases := []struct {
		raw  string
		want Qty
	}{
		{"", 0},
		{"2", 2000},
		{"12.25", 12250},
		{"12.250", 12250},
		{"0.125", 125},
		{"1,200", 1200000},
		{"0.001", 1},
	}
	for _, c := range cases {
		got, err := ParseQty(c.raw)
		if err != nil {
			t.Errorf("ParseQty(%q): %v", c.raw, err)
			continue
		}
		if got != c.want {
			t.Errorf("ParseQty(%q) = %d, want %d", c.raw, got, c.want)
		}
	}
	for _, raw := range []string{"12.2501", "two", "1.2.3"} {
		if _, err := ParseQty(raw); err == nil {
			t.Errorf("ParseQty(%q) was accepted, want an error", raw)
		}
	}
}

func TestQtyString(t *testing.T) {
	cases := []struct {
		qty  Qty
		want string
	}{
		{0, "0"},
		{2000, "2"},
		{12250, "12.25"},
		{125, "0.125"},
		{1, "0.001"},
		{-2000, "-2"},
	}
	for _, c := range cases {
		if got := c.qty.String(); got != c.want {
			t.Errorf("Qty(%d).String() = %q, want %q", c.qty, got, c.want)
		}
	}
}

// TestExtendRounding is the test that matters most in this repository.
//
// Extend is what an artisan is owed. Every case below was worked out by hand,
// and the half-paisa cases are the point: a wage register that rounds a
// remainder of exactly half down shorts the worker a paisa at a time, and one
// that rounds inconsistently cannot be reconciled against its own slips.
func TestExtendRounding(t *testing.T) {
	cases := []struct {
		name string
		rate Money
		qty  Qty
		want Money
	}{
		{"two sarees at 1800 rupees", 180000, 2000, 360000},
		{"twelve and a quarter metres at 45.50 — exactly half a paisa, rounds up", 4550, 12250, 55738},
		{"the same lot one thousandth short — below half, rounds down", 4550, 12249, 55733},
		{"the same lot one thousandth over — above half, rounds up", 4550, 12251, 55742},
		{"one paisa for half a unit is half a paisa, rounds up", 1, 500, 1},
		{"one paisa for 0.499 of a unit rounds down to nothing", 1, 499, 0},
		{"one paisa for 0.501 of a unit rounds up to one", 1, 501, 1},
		{"three paise for one and a half units is 4.5, rounds up to 5", 3, 1500, 5},
		{"a whole quantity never rounds at all", 333, 1000, 333},
		{"a quantity of nothing earns nothing", 180000, 0, 0},
		{"a rate of nothing earns nothing", 0, 12250, 0},
		{"a kilogram and a half of silver at 6,250 a kilo", 625000, 1500, 937500},
		{"negative quantity is the exact mirror, so a reversal cancels", 4550, -12250, -55738},
	}
	for _, c := range cases {
		got, err := Extend(c.rate, c.qty)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s: Extend(%d, %d) = %d, want %d", c.name, c.rate, c.qty, got, c.want)
		}
	}
}

func TestExtendIsSymmetricSoAReversalCancelsExactly(t *testing.T) {
	// A reversal is posted as the negation of the amount that was recorded, so
	// the pair must sum to nothing for every rate and quantity. Rounding half
	// towards even, or half up towards positive infinity, would break this.
	for rate := Money(1); rate < 200; rate++ {
		for qty := Qty(1); qty < 2000; qty += 7 {
			forward, err := Extend(rate, qty)
			if err != nil {
				t.Fatal(err)
			}
			backward, err := Extend(rate, -qty)
			if err != nil {
				t.Fatal(err)
			}
			if forward+backward != 0 {
				t.Fatalf("Extend(%d,%d)=%d and Extend(%d,%d)=%d do not cancel", rate, qty, forward, rate, -qty, backward)
			}
		}
	}
}

func TestExtendRefusesToWrap(t *testing.T) {
	// A wrapped int64 would show a negative wage, which is worse than a
	// refusal, so the overflow is caught rather than allowed to happen.
	if _, err := Extend(Money(1)<<40, Qty(1)<<40); err == nil {
		t.Fatal("a product that overflows int64 was accepted")
	}
}

func TestApplyRate(t *testing.T) {
	cases := []struct {
		name string
		base Money
		bps  int64
		want Money
	}{
		{"one per cent of 3,600 rupees", 360000, 100, 3600},
		{"two per cent of 3,600 rupees", 360000, 200, 7200},
		{"two and a half per cent of 557.38", 55738, 250, 1393},             // 1393.45 -> 1393
		{"one per cent of 557.38", 55738, 100, 557},                         // 557.38 -> 557
		{"half a per cent of an amount ending in half a paisa", 100, 50, 1}, // 0.5 -> 1
		{"nothing withheld at a rate of nothing", 360000, 0, 0},
		{"nothing withheld from nothing", 0, 250, 0},
	}
	for _, c := range cases {
		got, err := ApplyRate(c.base, c.bps)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s: ApplyRate(%d, %d) = %d, want %d", c.name, c.base, c.bps, got, c.want)
		}
	}
}

func TestAddMoneyRefusesToWrap(t *testing.T) {
	nearlyAll := Money(1<<62) + Money(1<<62-1)
	if _, err := AddMoney(nearlyAll, nearlyAll); err == nil {
		t.Fatal("a sum that overflows int64 was accepted")
	}
	total, err := AddMoney(360000, 55738, -125000, -200000)
	if err != nil {
		t.Fatal(err)
	}
	if total != 90738 {
		t.Fatalf("AddMoney = %d, want 90738", total)
	}
}

func TestParseCurrency(t *testing.T) {
	for raw, want := range map[string]Currency{"": INR, "inr": INR, "INR": INR, "php": PHP, "₱": PHP} {
		got, err := ParseCurrency(raw)
		if err != nil || got != want {
			t.Errorf("ParseCurrency(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	if _, err := ParseCurrency("USD"); err == nil {
		t.Fatal("USD was accepted; this register keeps rupees or pesos")
	}
}
