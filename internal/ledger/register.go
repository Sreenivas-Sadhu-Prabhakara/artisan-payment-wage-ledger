package ledger

import (
	"fmt"
	"sort"
	"strings"
)

// Artisan is a maker on the panel.
//
// What is deliberately not here: any government identity number. A wage
// register does not need an Aadhaar number, a PAN, a PhilSys number or an
// e-Shram UAN to do its arithmetic, and a JSON file on a treasurer's laptop is
// the wrong place to keep one. The handle below is a payment address — the
// thing a payout row names — and nothing more.
type Artisan struct {
	// Code is the short identifier used on every line and expected in the
	// payout file: initials, a roll number, whatever the collective already
	// writes in its book.
	Code string `json:"code"`
	Name string `json:"name"`
	// Village or barangay, so a statement can be handed to the right person
	// in a panel with two Lakshmis.
	Village string `json:"village,omitempty"`
	Phone   string `json:"phone,omitempty"`
	// Handle is the UPI address or GCash mobile number payouts are sent to.
	// Reconciliation looks for it in the counterparty column of the payout
	// file, which is how a row with no artisan code on it still finds its
	// account.
	Handle string `json:"handle,omitempty"`
	Craft  string `json:"craft,omitempty"`
	// Active is false for a maker who has left the panel. Their lines stay in
	// the register for ever — an inactive artisan is hidden from the forms,
	// never deleted, because deleting them would delete a wage record.
	Active bool   `json:"active"`
	Notes  string `json:"notes,omitempty"`
}

// Register is the whole book: the panel, the lines, and the settings the
// arithmetic uses.
//
// The entries slice is append-only. Nothing in this package removes an element
// from it, changes one in place, or renumbers it. That is the single property
// the rest of the tool is built on, and the tests in register_test.go are there
// to keep it true.
type Register struct {
	Settings Settings  `json:"settings"`
	Artisans []Artisan `json:"artisans"`
	Entries  []Entry   `json:"entries"`
	// NextSeq is the line number the next entry will take. It is stored rather
	// than derived from the length of the slice so that it cannot go backwards
	// if a file is ever trimmed by hand — a reused line number would make a
	// correction point at the wrong line.
	NextSeq int `json:"nextSeq"`
}

// New starts an empty register.
func New() *Register {
	return &Register{Settings: DefaultSettings(), Artisans: []Artisan{}, Entries: []Entry{}, NextSeq: 1}
}

// Normalise repairs whatever a hand-edited or older data file left in an odd
// state, without ever dropping an entry.
func (r *Register) Normalise() {
	r.Settings.Normalise()
	if r.Artisans == nil {
		r.Artisans = []Artisan{}
	}
	if r.Entries == nil {
		r.Entries = []Entry{}
	}
	sort.SliceStable(r.Entries, func(i, j int) bool { return r.Entries[i].Seq < r.Entries[j].Seq })
	highest := 0
	for i := range r.Entries {
		if r.Entries[i].Seq > highest {
			highest = r.Entries[i].Seq
		}
		if r.Entries[i].Unit == "" && r.Entries[i].Kind == PieceCredit {
			r.Entries[i].Unit = PerPiece
		}
		if r.Entries[i].PostedOn.Zero() {
			r.Entries[i].PostedOn = r.Entries[i].On
		}
	}
	if r.NextSeq <= highest {
		r.NextSeq = highest + 1
	}
	if r.NextSeq < 1 {
		r.NextSeq = 1
	}
}

// ---------- the panel ----------

// Artisan finds a maker by code, case-insensitively.
func (r *Register) Artisan(code string) (Artisan, bool) {
	wanted := NormaliseCode(code)
	for _, a := range r.Artisans {
		if NormaliseCode(a.Code) == wanted {
			return a, true
		}
	}
	return Artisan{}, false
}

// NormaliseCode is the one form an artisan code is stored and compared in:
// trimmed and upper case, so "lx-04" and "LX-04" are the same maker.
func NormaliseCode(raw string) string { return strings.ToUpper(strings.TrimSpace(raw)) }

// PutArtisan adds a maker or updates their details. Details are the one part
// of the register that can be edited: a phone number changing is not a wage
// record changing. The code itself cannot change, because every line points at
// it — add a new artisan and mark the old one inactive instead.
func (r *Register) PutArtisan(in Artisan) (Artisan, error) {
	in.Code = NormaliseCode(in.Code)
	in.Name = strings.TrimSpace(in.Name)
	in.Village = strings.TrimSpace(in.Village)
	in.Phone = strings.TrimSpace(in.Phone)
	in.Handle = strings.TrimSpace(in.Handle)
	in.Craft = strings.TrimSpace(in.Craft)
	in.Notes = strings.TrimSpace(in.Notes)

	if in.Code == "" {
		return Artisan{}, fmt.Errorf("an artisan needs a short code: the thing you already write in your book")
	}
	if len(in.Code) > 24 {
		return Artisan{}, fmt.Errorf("a code of more than 24 characters is not a code anybody will type")
	}
	for _, ch := range in.Code {
		if !(ch >= 'A' && ch <= 'Z') && !(ch >= '0' && ch <= '9') && ch != '-' && ch != '_' {
			return Artisan{}, fmt.Errorf("a code holds letters, digits, hyphens and underscores; %q does not", in.Code)
		}
	}
	if in.Name == "" {
		return Artisan{}, fmt.Errorf("an artisan needs a name")
	}
	if len(in.Name) > 120 || len(in.Village) > 120 || len(in.Craft) > 120 || len(in.Notes) > 400 {
		return Artisan{}, fmt.Errorf("one of those details is longer than this register will hold")
	}
	if len(in.Handle) > 120 || len(in.Phone) > 40 {
		return Artisan{}, fmt.Errorf("that payment handle or phone number is too long")
	}
	if other, found := r.artisanByHandle(in.Handle); found && NormaliseCode(other.Code) != in.Code {
		return Artisan{}, fmt.Errorf("%s already pays to %s; two artisans sharing one payment handle would make every payout ambiguous", other.Name, in.Handle)
	}

	for i := range r.Artisans {
		if NormaliseCode(r.Artisans[i].Code) == in.Code {
			r.Artisans[i] = in
			return in, nil
		}
	}
	r.Artisans = append(r.Artisans, in)
	r.sortArtisans()
	return in, nil
}

func (r *Register) artisanByHandle(handle string) (Artisan, bool) {
	wanted := strings.ToLower(strings.TrimSpace(handle))
	if wanted == "" {
		return Artisan{}, false
	}
	for _, a := range r.Artisans {
		if strings.ToLower(strings.TrimSpace(a.Handle)) == wanted {
			return a, true
		}
	}
	return Artisan{}, false
}

func (r *Register) sortArtisans() {
	sort.SliceStable(r.Artisans, func(i, j int) bool {
		if r.Artisans[i].Active != r.Artisans[j].Active {
			return r.Artisans[i].Active
		}
		return r.Artisans[i].Name < r.Artisans[j].Name
	})
}

// SetArtisanActive takes a maker off the panel or puts them back on. Their
// lines are untouched either way.
func (r *Register) SetArtisanActive(code string, active bool) error {
	wanted := NormaliseCode(code)
	for i := range r.Artisans {
		if NormaliseCode(r.Artisans[i].Code) == wanted {
			r.Artisans[i].Active = active
			r.sortArtisans()
			return nil
		}
	}
	return fmt.Errorf("no artisan on the panel has the code %q", code)
}

// ---------- the lines ----------

// EntriesFor is every line on one artisan's account, in line order.
func (r *Register) EntriesFor(code string) []Entry {
	wanted := NormaliseCode(code)
	out := []Entry{}
	for _, e := range r.Entries {
		if NormaliseCode(e.Artisan) == wanted {
			out = append(out, e)
		}
	}
	return out
}

// Find returns the line with that number.
func (r *Register) Find(seq int) (Entry, bool) {
	for _, e := range r.Entries {
		if e.Seq == seq {
			return e, true
		}
	}
	return Entry{}, false
}

// ReversedBy returns the line number of the reversal that cancels this line,
// or nought if it still stands.
func (r *Register) ReversedBy(seq int) int {
	for _, e := range r.Entries {
		if e.Corrects == seq {
			return e.Seq
		}
	}
	return 0
}

// Stands reports whether a line still counts: it has not been reversed, and it
// is not itself a reversal of a line that was reversed twice over.
func (r *Register) Stands(seq int) bool { return r.ReversedBy(seq) == 0 }

// ClosedThrough is the date the artisan's account is closed to: the day of the
// most recent payment on it that still stands.
//
// Nothing may be written behind that date. Once money has gone out on the
// strength of the register, the lines that justified it are settled, and
// slipping a lot or an advance in behind them would change what was already
// paid without anybody being able to see that it had changed.
func (r *Register) ClosedThrough(code string) Date {
	wanted := NormaliseCode(code)
	var latest Date
	for _, e := range r.Entries {
		if e.Kind != Payment || NormaliseCode(e.Artisan) != wanted {
			continue
		}
		if e.Reversal() || !r.Stands(e.Seq) {
			continue
		}
		if latest.Zero() || e.On.After(latest) {
			latest = e.On
		}
	}
	return latest
}

// Append writes one line to the register and returns it as it was written,
// with its line number and posting date filled in.
//
// today is passed in rather than read from the clock so that the date rules
// are testable, and so that one import of fifty lines cannot straddle midnight
// and post half of them on a different day.
func (r *Register) Append(in Entry, today Date) (Entry, error) {
	if err := in.validateShape(); err != nil {
		return Entry{}, err
	}
	artisan, found := r.Artisan(in.Artisan)
	if !found {
		return Entry{}, fmt.Errorf("no artisan on the panel has the code %q; add them to the panel first", in.Artisan)
	}
	if !artisan.Active {
		return Entry{}, fmt.Errorf("%s is no longer on the panel; put them back on it before writing a line to their account", artisan.Name)
	}
	in.Artisan = NormaliseCode(artisan.Code)
	if err := r.checkDate(in.Artisan, in.On, today); err != nil {
		return Entry{}, err
	}
	if in.Kind == Payment && in.Ref != "" {
		if clash, found := r.paymentByRef(in.Ref); found {
			return Entry{}, fmt.Errorf("line %d already records a payment with the reference %s, on %s; one transfer is one line, and a reference that genuinely repeats is a reference the bank reused",
				clash.Seq, in.Ref, clash.On)
		}
	}
	in.Corrects, in.Reason = 0, ""
	in.Seq = r.NextSeq
	in.PostedOn = today
	r.Entries = append(r.Entries, in)
	r.NextSeq++
	return in, nil
}

func (r *Register) paymentByRef(ref string) (Entry, bool) {
	if ref == "" {
		return Entry{}, false
	}
	for _, e := range r.Entries {
		if e.Kind == Payment && !e.Reversal() && e.Ref == ref && r.Stands(e.Seq) {
			return e, true
		}
	}
	return Entry{}, false
}

// checkDate holds the three date rules, and they are the reason this tool can
// be called a register rather than a spreadsheet.
//
//  1. Nothing is dated in the future. A line for work not yet received is not
//     a record, it is a plan.
//  2. Nothing is written behind a payment that still stands. See
//     ClosedThrough.
//  3. Nothing is dated further back than the write-up window the treasurer
//     set. A line that old goes in with today's date and the event named in
//     the note, so the lag is on the face of the register instead of being
//     disguised as a contemporaneous entry.
func (r *Register) checkDate(code string, on, today Date) error {
	if on.After(today) {
		return fmt.Errorf("that line is dated %s, which is in the future; a register records what has happened", on)
	}
	if closed := r.ClosedThrough(code); !closed.Zero() && on.Before(closed) {
		return fmt.Errorf("this account is closed through %s — a payment was made on that day and still stands. A line cannot be written behind a payment. Post it with today's date and say in the note when it happened, or reverse the payment first",
			closed)
	}
	window := r.Settings.WriteUpDays
	if window <= 0 {
		window = DefaultWriteUpDays
	}
	if lag := DaysBetween(on, today); lag > window {
		return fmt.Errorf("that line is dated %s, %d days ago, and this register is written up within %d days. Post it with today's date and say in the note when it happened",
			on, lag, window)
	}
	return nil
}

// Reverse cancels a line by appending its exact negation, pointing back at it.
//
// Nothing is edited and nothing is deleted. The original line stays on the
// face of the register, the reversal sits below it with the reason, and the
// corrected figure goes in as a fresh line afterwards. A statement shows all
// three, which is the point: somebody reading it later can see that a mistake
// was made, when it was found, and what it was changed to.
//
// The reversal is always dated today. Letting the user date a correction would
// re-open every hole the date rules close.
func (r *Register) Reverse(seq int, reason string, today Date) (Entry, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return Entry{}, fmt.Errorf("a reversal must say why; a line cancelled without a reason is the thing this register exists to prevent")
	}
	if len(reason) > 400 {
		return Entry{}, fmt.Errorf("that reason is longer than this register will hold")
	}
	original, found := r.Find(seq)
	if !found {
		return Entry{}, fmt.Errorf("there is no line %d in this register", seq)
	}
	if original.Reversal() {
		return Entry{}, fmt.Errorf("line %d is itself a reversal of line %d; post a fresh line rather than reversing a reversal",
			original.Seq, original.Corrects)
	}
	if by := r.ReversedBy(seq); by != 0 {
		return Entry{}, fmt.Errorf("line %d was already reversed by line %d", seq, by)
	}

	reversal := original
	reversal.Seq = r.NextSeq
	reversal.On = today
	reversal.PostedOn = today
	reversal.Amount = -original.Amount
	reversal.Qty = -original.Qty
	reversal.Days = -original.Days
	reversal.Corrects = original.Seq
	reversal.Reason = reason
	reversal.Note = fmt.Sprintf("reverses line %d of %s", original.Seq, original.On)

	r.Entries = append(r.Entries, reversal)
	r.NextSeq++
	return reversal, nil
}

// Balance is what the collective still owes the artisan: everything credited
// for work received, less every advance, material debit, deduction and payment
// on the account. A negative balance means the artisan is in debit — they have
// drawn more than they have earned, which is exactly the state a collective
// needs to be able to see.
func (r *Register) Balance(code string) (Money, error) {
	var total Money
	var err error
	for _, e := range r.EntriesFor(code) {
		total, err = AddMoney(total, e.Signed())
		if err != nil {
			return 0, err
		}
	}
	return total, nil
}

// PanelRow is one artisan's running totals, for the panel view.
type PanelRow struct {
	Artisan   Artisan `json:"artisan"`
	Lines     int     `json:"lines"`
	Earned    Money   `json:"earned"`
	Advances  Money   `json:"advances"`
	Materials Money   `json:"materials"`
	Deducted  Money   `json:"deducted"`
	Paid      Money   `json:"paid"`
	Balance   Money   `json:"balance"`
	LastLine  Date    `json:"lastLine"`
	// Unreconciled is how many payments on this account have no payout row
	// matched to them yet.
	Unreconciled int `json:"unreconciled"`
}

// Panel summarises every artisan, active ones first, biggest amount owed at
// the top of each group — because the question a treasurer opens the tool with
// is "who is waiting for money".
func (r *Register) Panel(matched map[int]bool) ([]PanelRow, error) {
	out := make([]PanelRow, 0, len(r.Artisans))
	for _, a := range r.Artisans {
		row := PanelRow{Artisan: a}
		for _, e := range r.EntriesFor(a.Code) {
			row.Lines++
			if row.LastLine.Zero() || e.On.After(row.LastLine) {
				row.LastLine = e.On
			}
			var err error
			switch e.Kind {
			case PieceCredit:
				row.Earned, err = AddMoney(row.Earned, e.Amount)
			case Advance:
				row.Advances, err = AddMoney(row.Advances, e.Amount)
			case MaterialDebit:
				row.Materials, err = AddMoney(row.Materials, e.Amount)
			case Deduction:
				row.Deducted, err = AddMoney(row.Deducted, e.Amount)
			case Payment:
				row.Paid, err = AddMoney(row.Paid, e.Amount)
				if !e.Reversal() && r.Stands(e.Seq) && e.Channel != ChannelCash && !matched[e.Seq] {
					row.Unreconciled++
				}
			}
			if err != nil {
				return nil, err
			}
			row.Balance, err = AddMoney(row.Balance, e.Signed())
			if err != nil {
				return nil, err
			}
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Artisan.Active != out[j].Artisan.Active {
			return out[i].Artisan.Active
		}
		if out[i].Balance != out[j].Balance {
			return out[i].Balance > out[j].Balance
		}
		return out[i].Artisan.Name < out[j].Artisan.Name
	})
	return out, nil
}

// YearToDateCredited is everything credited to an artisan for work in a window,
// used as the running total a withholding threshold is tested against. A
// reversal is negative and therefore comes off it, which is the right answer.
func (r *Register) YearToDateCredited(code string, from, to Date) (Money, error) {
	var total Money
	var err error
	for _, e := range r.EntriesFor(code) {
		if e.Kind != PieceCredit || !e.On.Within(from, to) {
			continue
		}
		total, err = AddMoney(total, e.Amount)
		if err != nil {
			return 0, err
		}
	}
	return total, nil
}
