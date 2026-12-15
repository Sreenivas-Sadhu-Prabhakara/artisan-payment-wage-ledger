package ledger

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Money is an amount in whole minor units — paise for a rupee, centavos for a
// peso. There is no float anywhere in this tool's arithmetic.
//
// A wage is a legally significant number. A binary float cannot hold 0.1 of
// anything exactly, so a register kept in float64 drifts: a piece rate of
// ₹45.50 multiplied out across two hundred pieces and summed into a statement
// stops agreeing with the slip the artisan was handed, by a paisa here and a
// paisa there, and the treasurer cannot say which figure is the real one.
// Integers do not drift. Every rate, every extension, every deduction and
// every balance in this package is an int64 count of the smallest coin.
type Money int64

// Qty is a quantity in thousandths of a unit — 12.25 metres is 12250, two
// sarees is 2000. Three decimal places is what a cloth measure or a weighed
// lot actually carries, and keeping it as an integer means a quantity never
// rounds before it is multiplied by a rate.
type Qty int64

// QtyScale is how many of Qty's units make one whole piece or metre.
const QtyScale = 1000

// Currency is the money the register is kept in. One register, one currency: a
// collective pays its panel in rupees or in pesos, never in both, and mixing
// them in one balance would be a lie rather than a feature.
type Currency string

const (
	// INR is the Indian rupee, kept in paise.
	INR Currency = "INR"
	// PHP is the Philippine peso, kept in centavos.
	PHP Currency = "PHP"
)

// ParseCurrency reads a currency code, defaulting to the rupee for an empty
// one so that an older data file without the field still loads.
func ParseCurrency(raw string) (Currency, error) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "", "INR", "₹", "RS", "RS.":
		return INR, nil
	case "PHP", "₱", "P":
		return PHP, nil
	}
	return "", fmt.Errorf("%q is not a currency this tool keeps: use INR or PHP", raw)
}

// Symbol is what goes in front of a figure on screen and on a statement.
func (c Currency) Symbol() string {
	if c == PHP {
		return "₱"
	}
	return "₹"
}

// MinorName is what the hundredth part is called, used in the interface so
// that "amounts are held in whole paise" reads correctly in both markets.
func (c Currency) MinorName() string {
	if c == PHP {
		return "centavos"
	}
	return "paise"
}

// Label names the currency for a dropdown.
func (c Currency) Label() string {
	if c == PHP {
		return "Philippine peso (centavos)"
	}
	return "Indian rupee (paise)"
}

// AllCurrencies is every currency the register can be kept in.
func AllCurrencies() []Currency { return []Currency{INR, PHP} }

// ParseMoney reads an amount typed by a person and returns whole minor units.
//
// It accepts a currency symbol, thousands separators in either the Indian or
// the Western grouping, and up to two decimal places. It refuses a third
// decimal place rather than rounding it away: somebody who types 1800.555 has
// made a mistake, and silently turning it into 1800.56 is how a register ends
// up disagreeing with the slip.
func ParseMoney(raw string) (Money, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return 0, nil
	}
	text = strings.NewReplacer("₹", "", "₱", "", ",", "", " ", "", " ", "").Replace(text)

	negative := false
	switch {
	case strings.HasPrefix(text, "-"):
		negative, text = true, text[1:]
	case strings.HasPrefix(text, "+"):
		text = text[1:]
	}
	if text == "" {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}

	whole, frac, hasFrac := strings.Cut(text, ".")
	if whole == "" {
		whole = "0"
	}
	if hasFrac && len(frac) > 2 {
		return 0, fmt.Errorf("%q has more than two decimal places; an amount is a whole number of paise or centavos", raw)
	}
	for _, part := range []string{whole, frac} {
		for _, r := range part {
			if r < '0' || r > '9' {
				return 0, fmt.Errorf("%q is not an amount", raw)
			}
		}
	}

	major, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is too large to be an amount", raw)
	}
	if major > (1<<62)/100 {
		return 0, fmt.Errorf("%q is too large to be an amount", raw)
	}
	minor := major * 100
	if hasFrac && frac != "" {
		padded := (frac + "00")[:2]
		fraction, err := strconv.ParseInt(padded, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("%q is not an amount", raw)
		}
		minor += fraction
	}
	if negative {
		minor = -minor
	}
	return Money(minor), nil
}

// String renders the amount as a plain decimal with two places and no symbol
// and no grouping — the form a CSV column and a date-sorted spreadsheet want.
func (m Money) String() string {
	sign := ""
	v := int64(m)
	if v < 0 {
		sign, v = "-", -v
	}
	return fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)
}

// MarshalJSON writes the raw integer count of minor units. The interface is
// given the integer and formats it for display, so there is one authority on
// what the number is and a second one only on how it looks.
func (m Money) MarshalJSON() ([]byte, error) { return json.Marshal(int64(m)) }

// UnmarshalJSON reads either the integer, or a decimal string from a hand-
// edited data file. A float is refused: once an amount has been through a
// float it is no longer certain, and quietly accepting one would hide the fact.
func (m *Money) UnmarshalJSON(raw []byte) error {
	text := strings.TrimSpace(string(raw))
	if text == "null" {
		*m = 0
		return nil
	}
	if strings.HasPrefix(text, `"`) {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return err
		}
		parsed, err := ParseMoney(s)
		if err != nil {
			return err
		}
		*m = parsed
		return nil
	}
	if strings.ContainsAny(text, ".eE") {
		return fmt.Errorf("%s is a decimal: amounts are whole minor units, so write %q as a string instead", text, text)
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err != nil {
		return fmt.Errorf("could not read an amount from %s", text)
	}
	*m = Money(n)
	return nil
}

// Format renders the amount for a human: symbol, grouped digits, two decimal
// places. Indian grouping puts the first separator after three digits and
// every two after that — 12,34,567.00 — which is what a rupee figure looks
// like on a wage slip in India and is not what %d with commas produces.
func (m Money) Format(c Currency) string {
	sign := ""
	v := int64(m)
	if v < 0 {
		sign, v = "-", -v
	}
	digits := strconv.FormatInt(v/100, 10)
	grouped := groupWestern(digits)
	if c == INR {
		grouped = groupIndian(digits)
	}
	return fmt.Sprintf("%s%s%s.%02d", sign, c.Symbol(), grouped, v%100)
}

func groupWestern(digits string) string {
	var out []byte
	for i, r := range []byte(digits) {
		if i > 0 && (len(digits)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, r)
	}
	return string(out)
}

func groupIndian(digits string) string {
	if len(digits) <= 3 {
		return digits
	}
	head, tail := digits[:len(digits)-3], digits[len(digits)-3:]
	var parts []string
	for len(head) > 2 {
		parts = append([]string{head[len(head)-2:]}, parts...)
		head = head[:len(head)-2]
	}
	if head != "" {
		parts = append([]string{head}, parts...)
	}
	return strings.Join(parts, ",") + "," + tail
}

// ParseQty reads a quantity with up to three decimal places. A fourth is
// refused for the same reason a third decimal place on an amount is: the
// register should not round somebody's measurement for them.
func ParseQty(raw string) (Qty, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return 0, nil
	}
	text = strings.NewReplacer(",", "", " ", "", " ", "").Replace(text)
	negative := false
	if strings.HasPrefix(text, "-") {
		negative, text = true, text[1:]
	}
	if text == "" {
		return 0, fmt.Errorf("%q is not a quantity", raw)
	}

	whole, frac, hasFrac := strings.Cut(text, ".")
	if whole == "" {
		whole = "0"
	}
	if hasFrac && len(frac) > 3 {
		return 0, fmt.Errorf("%q has more than three decimal places", raw)
	}
	for _, part := range []string{whole, frac} {
		for _, r := range part {
			if r < '0' || r > '9' {
				return 0, fmt.Errorf("%q is not a quantity", raw)
			}
		}
	}
	units, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || units > (1<<52)/QtyScale {
		return 0, fmt.Errorf("%q is too large to be a quantity", raw)
	}
	total := units * QtyScale
	if hasFrac && frac != "" {
		padded := (frac + "000")[:3]
		thousandths, err := strconv.ParseInt(padded, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("%q is not a quantity", raw)
		}
		total += thousandths
	}
	if negative {
		total = -total
	}
	return Qty(total), nil
}

// String renders a quantity with no more decimal places than it needs, so two
// sarees reads "2" and twelve and a quarter metres reads "12.25".
func (q Qty) String() string {
	sign := ""
	v := int64(q)
	if v < 0 {
		sign, v = "-", -v
	}
	whole, frac := v/QtyScale, v%QtyScale
	if frac == 0 {
		return fmt.Sprintf("%s%d", sign, whole)
	}
	text := fmt.Sprintf("%03d", frac)
	text = strings.TrimRight(text, "0")
	return fmt.Sprintf("%s%d.%s", sign, whole, text)
}

// MarshalJSON writes the raw integer count of thousandths.
func (q Qty) MarshalJSON() ([]byte, error) { return json.Marshal(int64(q)) }

// UnmarshalJSON reads the integer, or a decimal string from a hand-edited file.
func (q *Qty) UnmarshalJSON(raw []byte) error {
	text := strings.TrimSpace(string(raw))
	if text == "null" {
		*q = 0
		return nil
	}
	if strings.HasPrefix(text, `"`) {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return err
		}
		parsed, err := ParseQty(s)
		if err != nil {
			return err
		}
		*q = parsed
		return nil
	}
	if strings.ContainsAny(text, ".eE") {
		return fmt.Errorf("%s is a decimal: quantities are whole thousandths, so write %q as a string instead", text, text)
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err != nil {
		return fmt.Errorf("could not read a quantity from %s", text)
	}
	*q = Qty(n)
	return nil
}

// ErrOverflow is returned instead of a silently wrapped product. A wrapped
// int64 would show a negative wage, which is worse than a refusal.
var ErrOverflow = errors.New("that rate and quantity multiply out to more than this tool will hold")

// Extend is piece rate times quantity: the single most important line of
// arithmetic in the tool, because it is what an artisan is owed.
//
// The rate is in minor units per whole piece or metre and the quantity is in
// thousandths, so the exact product is rate×qty thousandths of a minor unit.
// That is divided by a thousand and rounded **half away from zero** — a
// remainder of exactly half a paisa goes up, which is the rounding a wage
// register should use because it never shorts the worker, and it is symmetric,
// so reversing a rounded line gives back exactly the figure that was posted.
//
// Nothing is rounded before the multiplication. ₹45.50 a metre for 12.25
// metres is 4550 × 12250 ÷ 1000 = 55,737.5 paise exactly, which becomes 55,738
// paise — ₹557.38 — and not ₹557.37 or ₹557.375.
func Extend(rate Money, qty Qty) (Money, error) {
	if rate == 0 || qty == 0 {
		return 0, nil
	}
	product := int64(rate) * int64(qty)
	if product/int64(qty) != int64(rate) {
		return 0, ErrOverflow
	}
	return Money(divRoundHalfAway(product, QtyScale)), nil
}

// ApplyRate takes a rate in basis points — hundredths of a per cent, so 250
// is 2.5% — off an amount, rounded half away from zero.
//
// Basis points rather than a percentage with decimals because a withholding
// rate and a recovery cap are both quoted in halves and quarters of a per
// cent, and 2.5% in an integer field is not expressible without them.
func ApplyRate(base Money, basisPoints int64) (Money, error) {
	if base == 0 || basisPoints == 0 {
		return 0, nil
	}
	product := int64(base) * basisPoints
	if product/basisPoints != int64(base) {
		return 0, ErrOverflow
	}
	return Money(divRoundHalfAway(product, 10000)), nil
}

// divRoundHalfAway divides by a positive divisor and rounds a remainder of
// exactly half away from zero. Go's integer division truncates towards zero,
// which would round a wage down, so the remainder is examined explicitly.
func divRoundHalfAway(numerator, divisor int64) int64 {
	quotient, remainder := numerator/divisor, numerator%divisor
	if remainder < 0 {
		remainder = -remainder
	}
	if remainder*2 < divisor {
		return quotient
	}
	if numerator < 0 {
		return quotient - 1
	}
	return quotient + 1
}

// AddMoney sums amounts and refuses to wrap. Balances are summed across a
// whole register, so the guard belongs here and not at every call site.
func AddMoney(values ...Money) (Money, error) {
	var total int64
	for _, v := range values {
		next := total + int64(v)
		if (next > total) != (int64(v) > 0) && int64(v) != 0 {
			return 0, ErrOverflow
		}
		total = next
	}
	return Money(total), nil
}
