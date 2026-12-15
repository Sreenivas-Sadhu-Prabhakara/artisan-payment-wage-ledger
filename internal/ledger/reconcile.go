package ledger

import (
	"fmt"
	"sort"
	"strings"
)

// Payout is one row of the payout file: a transfer that actually left the
// account, as the bank, the UPI app or GCash reports it.
//
// This is the other side of the register. The ledger says what the treasurer
// meant to pay; the payout file says what the account actually did. The whole
// of reconciliation is the difference between those two statements.
type Payout struct {
	// Row is the line number in the imported file, so a complaint about a row
	// can be found again in the original.
	Row int `json:"row"`
	// Ref is the reference as normalised: no spaces, no hyphens, upper case.
	Ref string `json:"ref"`
	// RawRef is what was in the file, kept so the treasurer can search their
	// own statement for it.
	RawRef string `json:"rawRef"`
	On     Date   `json:"on"`
	Amount Money  `json:"amount"`
	// Counterparty is whatever the file says about who was paid: a UPI
	// address, a mobile number, a name, an account tail.
	Counterparty string `json:"counterparty,omitempty"`
	// Artisan is the artisan code if the file carried one. Most bank exports
	// do not, which is why the handle is matched as well.
	Artisan string  `json:"artisan,omitempty"`
	Channel Channel `json:"channel,omitempty"`
	Note    string  `json:"note,omitempty"`
}

// RefShape is what a reference looks like. It is an observation about the
// characters in the string and nothing more.
//
// This tool makes no network call and is connected to no payment system. It
// cannot verify that a reference exists, that it refers to this payment, or
// that the money arrived. It can only say whether the thing in the column has
// the shape of the sort of reference the channel usually issues, which catches
// the ordinary mistake — a date, an amount or a name pasted into the
// reference column — and catches nothing else.
type RefShape struct {
	Code  string `json:"code"`
	Note  string `json:"note"`
	Known bool   `json:"known"`
}

// ClassifyRef describes the shape of a normalised reference.
//
// Two shapes are stated with any confidence, both Indian: the twelve-digit
// retrieval reference number that UPI apps and bank statements label UTR or
// RRN, and the sixteen-character UTR that NEFT and RTGS credits carry, whose
// first four characters are the sending bank's IFSC prefix. Philippine
// references are deliberately not classified: InstaPay, PESONet and GCash
// reference numbers differ between the sending and the receiving institution,
// and the tool has nothing it can assert about them. Everything unclassified
// is accepted without complaint.
func ClassifyRef(ref string) RefShape {
	ref = NormaliseRef(ref)
	switch {
	case ref == "":
		return RefShape{Code: "none", Note: "no reference"}
	case len(ref) == 12 && allDigits(ref):
		return RefShape{Code: "rrn12", Known: true,
			Note: "twelve digits — the shape of the retrieval reference number a UPI or IMPS credit carries, which apps and statements label UTR or RRN"}
	case len(ref) == 16 && allLetters(ref[:4]) && allDigits(ref[4:]):
		return RefShape{Code: "utr16", Known: true,
			Note: "sixteen characters beginning with four letters — the shape of a NEFT or RTGS UTR, whose first four characters are the sending bank's IFSC prefix"}
	case len(ref) < 6:
		return RefShape{Code: "short",
			Note: "shorter than any reference a payment system issues; check the reference column of your statement"}
	}
	return RefShape{Code: "other",
		Note: "no shape this tool recognises, which is normal for a Philippine reference — InstaPay, PESONet and GCash number their transfers differently and nothing is asserted about them here"}
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

func allLetters(s string) bool {
	for _, r := range s {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return s != ""
}

// MatchBasis is how a payout row and a ledger payment were put together, and
// it is the most important field in the whole result: a reference match is
// evidence, and an amount-and-date match is a guess that looks like evidence
// unless it is labelled.
type MatchBasis string

const (
	// ByReference is the reference on the payment line and the reference in
	// the payout file being the same string. This is a match.
	ByReference MatchBasis = "reference"
	// ByHandle is the same amount, a date inside the matching window, and the
	// artisan's own payment handle in the payout row's counterparty column.
	// Strong, but it is still an inference.
	ByHandle MatchBasis = "handle"
	// ByAmountAndDate is the same amount and a date inside the window, with
	// nothing else agreeing, and exactly one candidate on each side. The
	// weakest thing the tool will offer, and it is always offered as a
	// suggestion to confirm rather than as a match.
	ByAmountAndDate MatchBasis = "amount-and-date"
)

// Label describes the basis in words, for the interface and the export.
func (b MatchBasis) Label() string {
	switch b {
	case ByReference:
		return "reference matches"
	case ByHandle:
		return "amount, date and payment handle agree — confirm it"
	case ByAmountAndDate:
		return "amount and date agree and nothing else does — confirm it"
	}
	return string(b)
}

// Evidence reports whether the basis is evidence rather than an inference.
func (b MatchBasis) Evidence() bool { return b == ByReference }

// Match is one payout row put against one ledger payment.
type Match struct {
	Seq     int        `json:"seq"`
	Row     int        `json:"row"`
	Ref     string     `json:"ref"`
	Basis   MatchBasis `json:"basis"`
	Artisan string     `json:"artisan"`
	On      Date       `json:"on"`
	// LedgerAmount and PayoutAmount are both carried because a reference can
	// match while the figures do not, and that is the most interesting thing
	// reconciliation ever finds.
	LedgerAmount Money `json:"ledgerAmount"`
	PayoutAmount Money `json:"payoutAmount"`
	Difference   Money `json:"difference"`
	// DaysApart is the gap between the date on the line and the date in the
	// file, which for an InstaPay or PESONet batch is routinely one or two.
	DaysApart int    `json:"daysApart"`
	Note      string `json:"note,omitempty"`
}

// Exception is something reconciliation found that a person has to look at.
type Exception struct {
	// Code is machine-readable so the interface can group them.
	Code string `json:"code"`
	// What is the exception in one sentence a treasurer can act on.
	What string `json:"what"`
	// Seq and Row point at the line or the file row, nought when it is not
	// about one of them.
	Seq     int    `json:"seq,omitempty"`
	Row     int    `json:"row,omitempty"`
	Artisan string `json:"artisan,omitempty"`
	Ref     string `json:"ref,omitempty"`
	Amount  Money  `json:"amount,omitempty"`
	On      Date   `json:"on,omitempty"`
	// Serious marks the exceptions that are about money, as against the ones
	// that are about tidiness.
	Serious bool `json:"serious"`
}

// Reconciliation is the whole result: what matched, on what basis, and
// everything on either side that did not.
type Reconciliation struct {
	Payouts int `json:"payouts"`
	// Payments is how many ledger payments were in scope: electronic, still
	// standing, not themselves reversals.
	Payments   int         `json:"payments"`
	Matches    []Match     `json:"matches"`
	Suggested  []Match     `json:"suggested"`
	Exceptions []Exception `json:"exceptions"`
	// Totals, both sides, over the rows and lines in scope.
	LedgerTotal Money `json:"ledgerTotal"`
	PayoutTotal Money `json:"payoutTotal"`
	Difference  Money `json:"difference"`
	// MatchedSeqs maps a matched line number to the reference it matched, for
	// the statement to colour its payment lines with. Suggestions are not in
	// here: an unconfirmed suggestion is not a match.
	MatchedSeqs map[int]string `json:"matchedSeqs"`
	WindowDays  int            `json:"windowDays"`
}

// Reconcile puts the payout file against the register's own payments.
//
// The ladder is deliberate and its rungs are labelled in the result:
//
//  1. The reference on the line is the reference in the file. That is a match,
//     and if the amounts differ it is a match that has found something.
//  2. Same amount, date inside the window, and the artisan's payment handle in
//     the row's counterparty column. Offered as a suggestion.
//  3. Same amount, date inside the window, exactly one candidate each way,
//     nothing else agreeing. Offered as a weaker suggestion.
//
// A suggestion is never counted as reconciled. The treasurer confirms it by
// putting the reference on the payment line, at which point rung one matches
// it for ever.
func (r *Register) Reconcile(payouts []Payout) Reconciliation {
	window := r.Settings.MatchWindowDays
	if window < 0 || window > MaxMatchWindowDays {
		window = DefaultMatchWindowDays
	}
	out := Reconciliation{
		Payouts:     len(payouts),
		Matches:     []Match{},
		Suggested:   []Match{},
		Exceptions:  []Exception{},
		MatchedSeqs: map[int]string{},
		WindowDays:  window,
	}

	// The payments in scope: electronic, still standing, not reversals. Cash
	// is out because nothing can reconcile it, and a reversed payment is out
	// because it is not a transfer that happened.
	inScope := []Entry{}
	for _, e := range r.Entries {
		if e.Kind != Payment || e.Reversal() || !r.Stands(e.Seq) || e.Channel == ChannelCash {
			continue
		}
		inScope = append(inScope, e)
		out.LedgerTotal += e.Amount
	}
	out.Payments = len(inScope)

	seenRef := map[string][]int{}
	for _, p := range payouts {
		out.PayoutTotal += p.Amount
		if p.Ref != "" {
			seenRef[p.Ref] = append(seenRef[p.Ref], p.Row)
		}
	}
	out.Difference = out.LedgerTotal - out.PayoutTotal

	for ref, rows := range seenRef {
		if len(rows) > 1 {
			out.Exceptions = append(out.Exceptions, Exception{
				Code: "duplicate-payout-ref", Ref: ref, Row: rows[0], Serious: true,
				What: fmt.Sprintf("the reference %s appears on %d rows of the payout file (rows %s). Either the file was imported twice or the account was debited twice.",
					ref, len(rows), joinInts(rows)),
			})
		}
	}

	usedRow := map[int]bool{}
	usedSeq := map[int]bool{}

	// Rung one: the reference.
	for _, e := range inScope {
		if e.Ref == "" {
			continue
		}
		for _, p := range payouts {
			if usedRow[p.Row] || p.Ref != e.Ref {
				continue
			}
			match := Match{
				Seq: e.Seq, Row: p.Row, Ref: e.Ref, Basis: ByReference, Artisan: e.Artisan,
				On: e.On, LedgerAmount: e.Amount, PayoutAmount: p.Amount,
				Difference: e.Amount - p.Amount, DaysApart: DaysBetween(e.On, p.On),
			}
			out.Matches = append(out.Matches, match)
			out.MatchedSeqs[e.Seq] = e.Ref
			usedRow[p.Row], usedSeq[e.Seq] = true, true
			if match.Difference != 0 {
				out.Exceptions = append(out.Exceptions, Exception{
					Code: "amount-mismatch", Seq: e.Seq, Row: p.Row, Ref: e.Ref, Artisan: e.Artisan,
					Amount: match.Difference, On: e.On, Serious: true,
					What: fmt.Sprintf("line %d and payout row %d carry the same reference %s but different amounts: the register says %s, the payout file says %s. One of the two is wrong and the artisan's balance depends on which.",
						e.Seq, p.Row, e.Ref, e.Amount, p.Amount),
				})
			}
			if match.DaysApart > window || match.DaysApart < -window {
				out.Exceptions = append(out.Exceptions, Exception{
					Code: "date-far-apart", Seq: e.Seq, Row: p.Row, Ref: e.Ref, Artisan: e.Artisan, On: e.On,
					What: fmt.Sprintf("line %d is dated %s and payout row %d is dated %s, %d days apart. The reference matches, so they are the same transfer; the date on one of them is wrong.",
						e.Seq, e.On, p.Row, p.On, abs(match.DaysApart)),
				})
			}
			break
		}
	}

	// Rung two and three: amount and date, with or without the handle.
	for _, e := range inScope {
		if usedSeq[e.Seq] {
			continue
		}
		artisan, _ := r.Artisan(e.Artisan)
		handle := strings.ToLower(strings.TrimSpace(artisan.Handle))

		var byHandle []Payout
		var byAmount []Payout
		for _, p := range payouts {
			if usedRow[p.Row] || p.Amount != e.Amount {
				continue
			}
			if gap := DaysBetween(e.On, p.On); gap > window || gap < -window {
				continue
			}
			byAmount = append(byAmount, p)
			namesTheArtisan := p.Artisan != "" && NormaliseCode(p.Artisan) == NormaliseCode(e.Artisan)
			if namesTheArtisan || (handle != "" && strings.Contains(strings.ToLower(p.Counterparty), handle)) {
				byHandle = append(byHandle, p)
			}
		}

		var chosen *Payout
		basis := ByAmountAndDate
		switch {
		case len(byHandle) == 1:
			chosen, basis = &byHandle[0], ByHandle
		case len(byAmount) == 1:
			chosen = &byAmount[0]
		case len(byAmount) > 1:
			out.Exceptions = append(out.Exceptions, Exception{
				Code: "ambiguous", Seq: e.Seq, Artisan: e.Artisan, Amount: e.Amount, On: e.On,
				What: fmt.Sprintf("line %d (%s on %s) could be any of %d payout rows with that amount and date, and nothing tells them apart. Put the reference on the line from your statement.",
					e.Seq, e.Amount, e.On, len(byAmount)),
			})
			continue
		default:
			continue
		}

		suggestion := Match{
			Seq: e.Seq, Row: chosen.Row, Ref: chosen.Ref, Basis: basis, Artisan: e.Artisan,
			On: e.On, LedgerAmount: e.Amount, PayoutAmount: chosen.Amount,
			Difference: 0, DaysApart: DaysBetween(e.On, chosen.On),
			Note: "not reconciled: put this reference on the payment line to confirm it",
		}
		out.Suggested = append(out.Suggested, suggestion)
		usedRow[chosen.Row], usedSeq[e.Seq] = true, true
	}

	// What is left on each side.
	for _, e := range inScope {
		if usedSeq[e.Seq] {
			continue
		}
		artisan, _ := r.Artisan(e.Artisan)
		out.Exceptions = append(out.Exceptions, Exception{
			Code: "in-ledger-not-in-payouts", Seq: e.Seq, Ref: e.Ref, Artisan: e.Artisan,
			Amount: e.Amount, On: e.On, Serious: true,
			What: fmt.Sprintf("line %d says %s was sent to %s on %s, and no row of the payout file shows it leaving the account.",
				e.Seq, e.Amount, nameOr(artisan, e.Artisan), e.On),
		})
	}
	for _, p := range payouts {
		if usedRow[p.Row] {
			continue
		}
		out.Exceptions = append(out.Exceptions, Exception{
			Code: "in-payouts-not-in-ledger", Row: p.Row, Ref: p.Ref,
			Amount: p.Amount, On: p.On, Serious: true,
			What: fmt.Sprintf("payout row %d shows %s leaving the account on %s to %s, and there is no payment line for it. Either a transfer was never written up, or it was not a wage payment at all.",
				p.Row, p.Amount, p.On, firstNonEmpty(p.Counterparty, p.Artisan, "an unnamed counterparty")),
		})
	}

	sort.SliceStable(out.Matches, func(i, j int) bool { return out.Matches[i].Seq < out.Matches[j].Seq })
	sort.SliceStable(out.Suggested, func(i, j int) bool { return out.Suggested[i].Seq < out.Suggested[j].Seq })
	sort.SliceStable(out.Exceptions, func(i, j int) bool {
		if out.Exceptions[i].Serious != out.Exceptions[j].Serious {
			return out.Exceptions[i].Serious
		}
		if out.Exceptions[i].Code != out.Exceptions[j].Code {
			return out.Exceptions[i].Code < out.Exceptions[j].Code
		}
		if out.Exceptions[i].Seq != out.Exceptions[j].Seq {
			return out.Exceptions[i].Seq < out.Exceptions[j].Seq
		}
		return out.Exceptions[i].Row < out.Exceptions[j].Row
	})
	return out
}

func nameOr(a Artisan, code string) string {
	if a.Name != "" {
		return a.Name
	}
	return code
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func joinInts(values []int) string {
	parts := make([]string, 0, len(values))
	for _, v := range values {
		parts = append(parts, fmt.Sprintf("%d", v))
	}
	return strings.Join(parts, ", ")
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
