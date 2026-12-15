package ledger

import (
	"fmt"
	"strings"
)

// Kind is what an entry records. Five kinds carry every movement a collective
// has with a maker on its panel, and the sign each one has against the balance
// is fixed by the kind, never typed in — an amount in this register is always
// a positive number of paise, and whether it is owed or owing is decided by
// which line it went on.
type Kind string

const (
	// PieceCredit is work received and accepted: rate times quantity, the
	// thing the collective owes for. The only kind that increases what the
	// artisan is owed.
	PieceCredit Kind = "piece"
	// MaterialDebit is material issued on credit — yarn, beads, clay, silver,
	// thread — recoverable from what the artisan earns.
	MaterialDebit Kind = "material"
	// Advance is cash handed over before the work, recoverable the same way.
	Advance Kind = "advance"
	// Deduction is anything withheld from the payout: a statutory withholding,
	// or an agreed deduction the artisan has consented to.
	Deduction Kind = "deduction"
	// Payment is money actually sent, carrying the UPI or GCash reference the
	// payout is reconciled against.
	Payment Kind = "payment"
)

// AllKinds is every kind, in the order they are shown.
func AllKinds() []Kind {
	return []Kind{PieceCredit, MaterialDebit, Advance, Deduction, Payment}
}

// ParseKind reads a kind from the interface or a CSV column.
func ParseKind(raw string) (Kind, error) {
	text := strings.ToLower(strings.TrimSpace(raw))
	for _, k := range AllKinds() {
		if text == string(k) {
			return k, nil
		}
	}
	return "", fmt.Errorf("%q is not a kind of entry: use piece, material, advance, deduction or payment", raw)
}

// Label is the kind in words, for a heading or a statement column.
func (k Kind) Label() string {
	switch k {
	case PieceCredit:
		return "Work received"
	case MaterialDebit:
		return "Material issued"
	case Advance:
		return "Advance paid"
	case Deduction:
		return "Deduction"
	case Payment:
		return "Payment sent"
	}
	return string(k)
}

// Credit reports whether the kind increases what the artisan is owed. Only
// work received does.
func (k Kind) Credit() bool { return k == PieceCredit }

// Unit is what a piece rate is quoted per.
type Unit string

const (
	PerPiece Unit = "piece"
	PerMetre Unit = "metre"
	PerKg    Unit = "kg"
)

// AllUnits is every unit a rate can be quoted in.
func AllUnits() []Unit { return []Unit{PerPiece, PerMetre, PerKg} }

// ParseUnit reads a unit, defaulting to the piece.
func ParseUnit(raw string) (Unit, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "piece", "pieces", "pc", "pcs":
		return PerPiece, nil
	case "metre", "metres", "meter", "meters", "m":
		return PerMetre, nil
	case "kg", "kilo", "kilos", "kilogram", "kilograms":
		return PerKg, nil
	}
	return "", fmt.Errorf("%q is not a unit: use piece, metre or kg", raw)
}

// Channel is how money moved, which decides what kind of reference the payment
// should be carrying.
type Channel string

const (
	ChannelUPI      Channel = "upi"
	ChannelGCash    Channel = "gcash"
	ChannelInstaPay Channel = "instapay"
	ChannelBank     Channel = "bank"
	ChannelCash     Channel = "cash"
)

// AllChannels is every channel, India first then the Philippines.
func AllChannels() []Channel {
	return []Channel{ChannelUPI, ChannelGCash, ChannelInstaPay, ChannelBank, ChannelCash}
}

// ParseChannel reads a channel, defaulting to UPI.
func ParseChannel(raw string) (Channel, error) {
	text := strings.ToLower(strings.TrimSpace(raw))
	if text == "" {
		return ChannelUPI, nil
	}
	for _, c := range AllChannels() {
		if text == string(c) {
			return c, nil
		}
	}
	return "", fmt.Errorf("%q is not a payment channel: use upi, gcash, instapay, bank or cash", raw)
}

// Label names the channel for the interface.
func (c Channel) Label() string {
	switch c {
	case ChannelUPI:
		return "UPI (India)"
	case ChannelGCash:
		return "GCash (Philippines)"
	case ChannelInstaPay:
		return "InstaPay / PESONet (Philippines)"
	case ChannelBank:
		return "Bank transfer (NEFT / IMPS / RTGS)"
	case ChannelCash:
		return "Cash in hand"
	}
	return string(c)
}

// NeedsReference reports whether a payment on this channel should carry a
// reference. Cash cannot have one; everything electronic can and must, because
// a payout with no reference cannot be reconciled and is the whole reason this
// tool exists.
func (c Channel) NeedsReference() bool { return c != ChannelCash }

// Entry is one line of the register. It is written once and never changed.
//
// Nothing in this struct is ever edited after it is appended. A mistake is
// corrected by appending a reversal that points back at the line it cancels
// (see Register.Reverse) and then appending the right line, so the register
// shows what was recorded, when, and what it was changed to — which is what
// makes it worth anything if somebody later asks what an artisan was paid.
type Entry struct {
	// Seq is the line number: 1, 2, 3, assigned by the register, never reused
	// and never renumbered, so a reference to line 41 means the same thing for
	// as long as the file exists.
	Seq int `json:"seq"`
	// Artisan is the code of the maker whose account the line belongs to.
	Artisan string `json:"artisan"`
	Kind    Kind   `json:"kind"`
	// On is the day the thing happened: the day the work came in, the day the
	// cash was handed over, the day the transfer was sent.
	On Date `json:"on"`
	// PostedOn is the day the register received the line, set by the tool and
	// not by the person typing. The gap between the two is the write-up lag,
	// and it is shown rather than hidden.
	PostedOn Date   `json:"postedOn"`
	Note     string `json:"note,omitempty"`

	// Piece credits only.
	Item string `json:"item,omitempty"`
	Unit Unit   `json:"unit,omitempty"`
	// Rate is minor units per whole unit: 4550 is ₹45.50 a metre.
	Rate Money `json:"rate,omitempty"`
	Qty  Qty   `json:"qty,omitempty"`
	// Days is how many days of work the lot represents, if the artisan told
	// you. It is the denominator of the minimum-wage check and nothing else;
	// leave it at nought and that check simply reports that it cannot be made.
	Days int `json:"days,omitempty"`

	// Amount is the line's value in minor units, always set. For a piece
	// credit it is the frozen result of rate times quantity as computed on the
	// day it was posted, so a later change to a design's rate cannot rewrite
	// wages already earned.
	Amount Money `json:"amount"`

	// Payments only.
	Ref     string  `json:"ref,omitempty"`
	Channel Channel `json:"channel,omitempty"`

	// Corrects is the Seq of the line this entry reverses, nought for an
	// ordinary line. A reversal's Amount is the exact negation of the line it
	// cancels.
	Corrects int    `json:"corrects,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// Reversal reports whether the entry is a correction of an earlier line.
func (e Entry) Reversal() bool { return e.Corrects != 0 }

// Signed is the entry's effect on what the artisan is owed: positive for work
// received, negative for everything that comes off the account.
func (e Entry) Signed() Money {
	if e.Kind.Credit() {
		return e.Amount
	}
	return -e.Amount
}

// WriteUpLag is how many days passed between the event and the line going in.
func (e Entry) WriteUpLag() int { return DaysBetween(e.On, e.PostedOn) }

// trim tidies the free text on an entry before it is validated, so that a
// stray space does not become part of a reference that has to match a bank
// statement exactly.
func (e *Entry) trim() {
	e.Artisan = strings.TrimSpace(e.Artisan)
	e.Note = strings.TrimSpace(e.Note)
	e.Item = strings.TrimSpace(e.Item)
	e.Reason = strings.TrimSpace(e.Reason)
	e.Ref = NormaliseRef(e.Ref)
}

// validateShape checks everything about an entry that can be judged without
// looking at the rest of the register: the fields the kind needs, the fields
// it must not carry, and the arithmetic of a piece credit.
//
// The checks that need the register — that the artisan exists, that the date
// is not behind a payment already made — live on the Register, because only it
// can see them.
func (e *Entry) validateShape() error {
	e.trim()
	if e.Artisan == "" {
		return fmt.Errorf("every line belongs to an artisan; none was given")
	}
	if _, err := ParseKind(string(e.Kind)); err != nil {
		return err
	}
	if e.On.Zero() {
		return fmt.Errorf("a line needs the date the thing happened")
	}
	if len(e.Note) > 400 || len(e.Item) > 120 || len(e.Reason) > 400 {
		return fmt.Errorf("that note is longer than this register will hold")
	}

	switch e.Kind {
	case PieceCredit:
		unit, err := ParseUnit(string(e.Unit))
		if err != nil {
			return err
		}
		e.Unit = unit
		if e.Item == "" {
			return fmt.Errorf("say what was made, so the statement reads as something other than a number")
		}
		if e.Rate <= 0 {
			return fmt.Errorf("a piece rate must be more than nothing")
		}
		if e.Qty <= 0 {
			return fmt.Errorf("a quantity must be more than nothing")
		}
		if e.Days < 0 || e.Days > 366 {
			return fmt.Errorf("days of work must be between nought and 366")
		}
		extended, err := Extend(e.Rate, e.Qty)
		if err != nil {
			return err
		}
		// The amount is computed here and not taken from the caller: the
		// interface should never be able to post a lot whose total disagrees
		// with its own rate and quantity.
		e.Amount = extended
		if e.Amount <= 0 {
			return fmt.Errorf("that rate and quantity come to nothing once rounded to the whole coin")
		}
		e.Ref, e.Channel = "", ""
	case Payment:
		channel, err := ParseChannel(string(e.Channel))
		if err != nil {
			return err
		}
		e.Channel = channel
		if channel.NeedsReference() && e.Ref == "" {
			return fmt.Errorf("a %s payout carries a reference from the sending app or bank; without it the payment cannot be reconciled", channel.Label())
		}
		if !channel.NeedsReference() {
			e.Ref = ""
		}
		if len(e.Ref) > 64 {
			return fmt.Errorf("that reference is longer than any payment system issues")
		}
		e.Rate, e.Qty, e.Days, e.Item, e.Unit = 0, 0, 0, "", ""
	default:
		if e.Kind == Deduction && e.Note == "" {
			return fmt.Errorf("a deduction must say what it is for; an unexplained deduction from a wage is not a record anybody can stand behind")
		}
		e.Rate, e.Qty, e.Days, e.Item, e.Unit = 0, 0, 0, "", ""
		e.Ref, e.Channel = "", ""
	}

	if e.Amount > MaxLineAmount {
		return fmt.Errorf("%s is larger than any single line this register will hold; check where the decimal point went", e.Amount)
	}
	if e.Kind != PieceCredit && e.Amount <= 0 {
		return fmt.Errorf("an amount must be more than nothing; the kind of line decides whether it is owed or owing, so it is never typed as a negative")
	}
	return nil
}

// NormaliseRef puts a payment reference into the one form it is stored and
// matched in: no spaces, no hyphens, upper case.
//
// Bank statements, UPI apps and GCash all print the same reference differently
// — "1234 5678 9012", "123456789012", sometimes with a hyphen — and a register
// that stores what was pasted will fail to match a payout it actually made.
func NormaliseRef(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(raw)) {
		switch {
		case r >= '0' && r <= '9', r >= 'A' && r <= 'Z':
			b.WriteRune(r)
		}
	}
	return b.String()
}
