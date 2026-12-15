package ledger

import (
	"fmt"
	"sort"
)

// StatementLine is one line of the register as it appears on a statement, with
// the balance as it stood after it and whatever the reconciliation found.
type StatementLine struct {
	Entry   Entry `json:"entry"`
	Running Money `json:"running"`
	// ReversedBy is the line number that cancelled this one, nought if it
	// stands. A reversed line is still printed: a statement that hid it would
	// be a statement that could not be audited.
	ReversedBy int `json:"reversedBy,omitempty"`
	// Matched is set on a payment that a payout row has been matched to.
	Matched bool `json:"matched"`
	// MatchNote says how it matched, or why it has not.
	MatchNote string `json:"matchNote,omitempty"`
}

// Totals are the buckets a statement adds up.
type Totals struct {
	Earned    Money `json:"earned"`
	Materials Money `json:"materials"`
	Advances  Money `json:"advances"`
	Deducted  Money `json:"deducted"`
	Paid      Money `json:"paid"`
	// Movement is the net effect of the window on the balance.
	Movement Money `json:"movement"`
	Lines    int   `json:"lines"`
	// Reversals is how many of those lines are corrections.
	Reversals int `json:"reversals"`
}

// WageCheck is the minimum-wage comparison for the window, against the daily
// floor the user typed in.
type WageCheck struct {
	// Possible is false when the check cannot be made, which is the ordinary
	// case until somebody has recorded days of work and a daily floor.
	Possible bool   `json:"possible"`
	Why      string `json:"why"`
	// DailyRate is the floor the user set, repeated here so a statement
	// carries the figure it was judged against.
	DailyRate Money  `json:"dailyRate"`
	Source    string `json:"source"`
	// Days is the total declared against the piece credits in the window, and
	// Gross is what those credits came to.
	Days  int   `json:"days"`
	Gross Money `json:"gross"`
	// PerDay is Gross divided by Days, for display. The verdict below does not
	// use it: it is reached by comparing Gross against DailyRate × Days, so no
	// rounding can turn a shortfall into a pass or the other way about.
	PerDay Money `json:"perDay"`
	// Meets is true when the gross is at least the floor times the days.
	Meets bool `json:"meets"`
	// Shortfall is how much more the window would have had to pay to meet the
	// floor, nought when it is met.
	Shortfall Money `json:"shortfall"`
	// LotsWithoutDays is how many piece credits in the window carry no days of
	// work, and are therefore outside the check.
	LotsWithoutDays int `json:"lotsWithoutDays"`
}

// WithholdingView is what the user's own withholding figures produce on the
// work credited in the window. It is advisory: the tool never posts a
// deduction by itself.
type WithholdingView struct {
	Active bool   `json:"active"`
	Label  string `json:"label"`
	Rate   string `json:"rate"`
	// Gross is what the figures were applied to.
	Gross Money `json:"gross"`
	// YearToDate is what had already been credited before this window, which
	// is what an annual threshold is tested against.
	YearToDate Money  `json:"yearToDate"`
	Amount     Money  `json:"amount"`
	Why        string `json:"why"`
	// AlreadyDeducted is what has actually been posted as deduction lines in
	// the window, so the two can be compared.
	AlreadyDeducted Money `json:"alreadyDeducted"`
}

// Statement is one artisan's account for a window: what they earned, what came
// off it, what was paid, and what is still owed.
type Statement struct {
	Collective string   `json:"collective"`
	Currency   Currency `json:"currency"`
	Artisan    Artisan  `json:"artisan"`
	From       Date     `json:"from"`
	To         Date     `json:"to"`
	// Opening is the balance carried in from before the window.
	Opening Money           `json:"opening"`
	Lines   []StatementLine `json:"lines"`
	Totals  Totals          `json:"totals"`
	Closing Money           `json:"closing"`
	// ClosedThrough is the date this account is closed to, beyond which no
	// line may be back-dated.
	ClosedThrough Date            `json:"closedThrough"`
	Withholding   WithholdingView `json:"withholding"`
	Wage          WageCheck       `json:"wage"`
	// Caveats are the things a reader of this statement has to know about it.
	Caveats []string `json:"caveats"`
}

// Statement builds one artisan's statement for a window. Either end of the
// window may be the zero date, meaning open: the default statement is the
// whole account up to today.
//
// matched carries the result of the last reconciliation — line number to the
// payout reference it matched — so the statement can say of every payment
// whether it has been seen in the bank. Pass nil when there has been no
// reconciliation; the payments then read as unreconciled, which is the truth.
func (r *Register) Statement(code string, from, to Date, matched map[int]string) (Statement, error) {
	artisan, found := r.Artisan(code)
	if !found {
		return Statement{}, fmt.Errorf("no artisan on the panel has the code %q", code)
	}

	out := Statement{
		Collective:    r.Settings.Collective,
		Currency:      r.Settings.Currency,
		Artisan:       artisan,
		From:          from,
		To:            to,
		ClosedThrough: r.ClosedThrough(artisan.Code),
		Lines:         []StatementLine{},
		Caveats:       []string{},
	}

	entries := r.EntriesFor(artisan.Code)
	// A statement reads in date order, with the line number as the tiebreak so
	// that two lines on one day always come out in the order they were
	// written. The register itself stays in line order; this is only how it is
	// presented.
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].On != entries[j].On {
			return entries[i].On.Before(entries[j].On)
		}
		return entries[i].Seq < entries[j].Seq
	})

	var err error
	var unmatchedPayments, cashPayments int
	for _, e := range entries {
		if !from.Zero() && e.On.Before(from) {
			out.Opening, err = AddMoney(out.Opening, e.Signed())
			if err != nil {
				return Statement{}, err
			}
			continue
		}
		if !to.Zero() && e.On.After(to) {
			continue
		}

		line := StatementLine{Entry: e, ReversedBy: r.ReversedBy(e.Seq)}
		if e.Kind == Payment {
			switch {
			case e.Reversal():
				line.MatchNote = "a reversal, not a transfer"
			case line.ReversedBy != 0:
				line.MatchNote = fmt.Sprintf("reversed by line %d", line.ReversedBy)
			case e.Channel == ChannelCash:
				line.MatchNote = "cash in hand — there is nothing to reconcile it against"
				cashPayments++
			default:
				if ref, ok := matched[e.Seq]; ok {
					line.Matched, line.MatchNote = true, "matched to payout "+ref
				} else {
					line.MatchNote = "not yet seen in a payout file"
					unmatchedPayments++
				}
			}
		}

		out.Totals.Lines++
		if e.Reversal() {
			out.Totals.Reversals++
		}
		switch e.Kind {
		case PieceCredit:
			out.Totals.Earned, err = AddMoney(out.Totals.Earned, e.Amount)
		case MaterialDebit:
			out.Totals.Materials, err = AddMoney(out.Totals.Materials, e.Amount)
		case Advance:
			out.Totals.Advances, err = AddMoney(out.Totals.Advances, e.Amount)
		case Deduction:
			out.Totals.Deducted, err = AddMoney(out.Totals.Deducted, e.Amount)
		case Payment:
			out.Totals.Paid, err = AddMoney(out.Totals.Paid, e.Amount)
		}
		if err != nil {
			return Statement{}, err
		}
		out.Totals.Movement, err = AddMoney(out.Totals.Movement, e.Signed())
		if err != nil {
			return Statement{}, err
		}
		line.Running, err = AddMoney(out.Opening, out.Totals.Movement)
		if err != nil {
			return Statement{}, err
		}
		out.Lines = append(out.Lines, line)
	}

	out.Closing, err = AddMoney(out.Opening, out.Totals.Movement)
	if err != nil {
		return Statement{}, err
	}

	out.Wage = r.wageCheck(out.Lines)
	out.Withholding, err = r.withholdingView(artisan.Code, from, out.Totals)
	if err != nil {
		return Statement{}, err
	}

	if out.Totals.Reversals > 0 {
		out.Caveats = append(out.Caveats, fmt.Sprintf("%d of these lines are corrections. Both the original and the reversal are printed; neither is hidden and neither was edited.", out.Totals.Reversals))
	}
	if unmatchedPayments > 0 {
		out.Caveats = append(out.Caveats, fmt.Sprintf("%d payment(s) on this account have not been matched to a payout file. Until they are, this statement says money was sent because somebody typed that it was.", unmatchedPayments))
	}
	if cashPayments > 0 {
		out.Caveats = append(out.Caveats, fmt.Sprintf("%d payment(s) were cash in hand and can never be reconciled against anything. The artisan's signature on the slip is the only evidence they exist.", cashPayments))
	}
	if out.Closing < 0 {
		out.Caveats = append(out.Caveats, "The closing balance is negative: this artisan has drawn more in advances, materials and payments than the work received has earned.")
	}
	return out, nil
}

// wageCheck compares what the window earned against the daily floor the user
// set, over the days of work declared on the piece credits in it.
//
// The comparison is exact: gross against floor × days, both integers, with no
// division anywhere in the verdict. Dividing first and comparing afterwards
// would let a rounded rupee decide whether a wage met a legal minimum, which
// is not a thing this tool is going to do.
func (r *Register) wageCheck(lines []StatementLine) WageCheck {
	out := WageCheck{DailyRate: r.Settings.MinimumWage.DailyRate, Source: r.Settings.MinimumWage.Source}
	for _, l := range lines {
		if l.Entry.Kind != PieceCredit {
			continue
		}
		// A reversed lot is not work the artisan did, and its own reversal
		// carries the negative days, so both are counted as they stand and the
		// pair cancels exactly.
		if l.Entry.Days == 0 && !l.Entry.Reversal() {
			out.LotsWithoutDays++
			continue
		}
		out.Days += l.Entry.Days
		out.Gross += l.Entry.Amount
	}

	switch {
	case out.DailyRate <= 0:
		out.Why = "no daily minimum wage has been set for this register. Type in the figure from the notification that covers this trade in this state or region, and this check starts working — " + CheckTheNotification
		return out
	case out.Days <= 0:
		out.Why = "no days of work are recorded against the lots in this window, so there is no denominator to compare a daily floor against. Record days on a lot when the artisan tells you how long it took."
		return out
	}

	out.Possible = true
	floor := out.DailyRate * Money(out.Days)
	out.PerDay = Money(divRoundHalfAway(int64(out.Gross), int64(out.Days)))
	out.Meets = out.Gross >= floor
	if !out.Meets {
		out.Shortfall = floor - out.Gross
		out.Why = fmt.Sprintf("%s over %d declared day(s) is %s a day, against a floor of %s a day",
			out.Gross, out.Days, out.PerDay, out.DailyRate)
		return out
	}
	out.Why = fmt.Sprintf("%s over %d declared day(s) is %s a day, at or above the floor of %s a day",
		out.Gross, out.Days, out.PerDay, out.DailyRate)
	return out
}

func (r *Register) withholdingView(code string, from Date, totals Totals) (WithholdingView, error) {
	w := r.Settings.Withholding
	out := WithholdingView{
		Active:          w.Active,
		Label:           w.Label,
		Rate:            formatBasisPoints(w.BasisPoints),
		Gross:           totals.Earned,
		AlreadyDeducted: totals.Deducted,
	}
	if !w.Active {
		out.Why = "no withholding is configured for this register. If you withhold tax at source, set the label, the rate and the thresholds your own adviser gave you under settings — " + CheckTheNotification
		return out, nil
	}
	// Everything credited before the window opened is what an annual threshold
	// has already eaten into. An open-ended window has nothing before it.
	var before Money
	if !from.Zero() {
		earlier, err := r.YearToDateCredited(code, Date{}, AddDays(from, -1))
		if err != nil {
			return WithholdingView{}, err
		}
		before = earlier
	}
	out.YearToDate = before
	amount, why, err := w.Due(totals.Earned, before)
	if err != nil {
		return WithholdingView{}, err
	}
	out.Amount, out.Why = amount, why
	return out, nil
}
