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
	// Gross is the work credited in the window.
	Gross Money `json:"gross"`
	// Base is what the rate was applied to, earlier work caught up included.
	Base Money `json:"base"`
	// YearToDate is what had already been credited in the tax year before this
	// window, which counts towards the year threshold.
	YearToDate Money  `json:"yearToDate"`
	Amount     Money  `json:"amount"`
	Why        string `json:"why"`
	// AlreadyDeducted is what has actually been posted as deduction lines in
	// the window, so the two can be compared.
	AlreadyDeducted Money `json:"alreadyDeducted"`
	// The same two figures for the whole tax year up to the end of the window,
	// so tax missed earlier in the year shows.
	YearStart    Date  `json:"yearStart"`
	YearDue      Money `json:"yearDue"`
	YearDeducted Money `json:"yearDeducted"`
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
	out.Withholding, err = r.withholdingView(artisan.Code, from, to, out.Totals)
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

// creditedPayments splits what was credited to an artisan in a window into the
// payments it was paid out in: each is the work credited since the last payment
// that still stands. An advance given mostly ahead of the work starts a payment
// too, and the first lot it does not mostly cover starts the next: otherwise work
// paid for month by month in advance would run together into one large payment.
// A reversal comes off the payment its lot was in.
func (r *Register) creditedPayments(code string, from, to Date) ([]Money, error) {
	entries := r.EntriesFor(code)
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].On.Before(entries[j].On) })
	out := []Money{}
	open, ahead := false, false // ahead: the open payment was made by an advance
	in := map[int]int{}         // line number to payment
	var balance Money           // owed to the artisan before the line
	for _, e := range entries {
		owed := balance
		var err error
		if balance, err = AddMoney(balance, e.Signed()); err != nil {
			return nil, err
		}
		if !e.On.Within(from, to) {
			continue
		}
		if !e.Reversal() && r.Stands(e.Seq) {
			switch {
			case e.Kind == Payment:
				open, ahead = false, false
			case e.Kind == Advance && 2*owed < e.Amount:
				open, ahead = false, true
			case e.Kind == PieceCredit && ahead && owed <= 0 && -2*owed < e.Amount:
				open, ahead = false, false
			}
		}
		if e.Kind != PieceCredit {
			continue
		}
		at, known := in[e.Corrects]
		if !known {
			if !open {
				out, open = append(out, 0), true
			}
			at = len(out) - 1
		}
		in[e.Seq] = at
		if out[at], err = AddMoney(out[at], e.Amount); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *Register) withholdingView(code string, from, to Date, totals Totals) (WithholdingView, error) {
	w := r.Settings.Withholding
	out := WithholdingView{
		Active:          w.Active,
		Rate:            formatBasisPoints(w.BasisPoints),
		Gross:           totals.Earned,
		AlreadyDeducted: totals.Deducted,
	}
	var first, last Date
	for _, e := range r.EntriesFor(code) {
		if first.Zero() || e.On.Before(first) {
			first = e.On
		}
		if last.Zero() || e.On.After(last) {
			last = e.On
		}
	}
	if from.Zero() {
		from = first
	}
	if to.Zero() {
		to = last
		if from.After(to) {
			to = from
		}
	}
	out.Label = w.LabelFor(from, to)
	if !w.Active {
		out.Why = "no withholding is configured for this register. If you withhold tax at source, set the label, the rate and the thresholds your own adviser gave you under settings — " + CheckTheNotification
		return out, nil
	}
	if first.Zero() {
		out.Why = "nothing has been credited on this account"
		return out, nil
	}

	// Each tax year stands alone. What the window owes in a year is what the
	// year owes up to the end of the window, less what it owed the day before
	// the window opened, so work credited earlier is caught up exactly once.
	upTo := func(start, end Date) ([]Money, Money, error) {
		payments, err := r.creditedPayments(code, start, end)
		if err != nil {
			return nil, 0, err
		}
		taxed, err := w.TaxedBase(payments)
		return payments, taxed, err
	}
	var base, yearBase, yearTotal, caughtUp Money
	for start := TaxYearStart(r.Settings.Currency, from); !start.After(to); start.Year++ {
		end := AddDays(Date{Year: start.Year + 1, Month: start.Month, Day: 1}, -1)
		if end.After(to) {
			end = to
		}
		payments, due, err := upTo(start, end)
		if err != nil {
			return WithholdingView{}, err
		}
		var earlier []Money
		var before Money
		out.YearToDate, caughtUp = 0, 0
		if from.After(start) {
			if earlier, before, err = upTo(start, AddDays(from, -1)); err != nil {
				return WithholdingView{}, err
			}
			if out.YearToDate, err = r.YearToDateCredited(code, start, AddDays(from, -1)); err != nil {
				return WithholdingView{}, err
			}
		}
		if due > before {
			if base, err = AddMoney(base, due-before); err != nil {
				return WithholdingView{}, err
			}
		}
		out.YearStart, yearBase = start, due
		if yearTotal, err = r.YearToDateCredited(code, start, end); err != nil {
			return WithholdingView{}, err
		}
		// Of what the window owes, how much is on work credited before it.
		if last := len(earlier) - 1; w.YearThreshold > 0 && yearTotal > w.YearThreshold {
			caughtUp = out.YearToDate - before
		} else if last >= 0 && earlier[last] <= w.PerPaymentThreshold && payments[last] > w.PerPaymentThreshold {
			caughtUp = earlier[last]
		}
	}
	for _, e := range r.EntriesFor(code) {
		if e.Kind == Deduction && e.On.Within(out.YearStart, to) {
			var err error
			if out.YearDeducted, err = AddMoney(out.YearDeducted, e.Amount); err != nil {
				return WithholdingView{}, err
			}
		}
	}
	var err error
	if out.Amount, err = ApplyRate(base, w.BasisPoints); err != nil {
		return WithholdingView{}, err
	}
	if out.YearDue, err = ApplyRate(yearBase, w.BasisPoints); err != nil {
		return WithholdingView{}, err
	}

	c := r.Settings.Currency
	out.Base = base
	if base == 0 {
		out.Why = fmt.Sprintf("nothing to withhold in this window: the thresholds you set are %s for one payment and %s for the tax year (0.00 means none), and %s has been credited since %s — %s",
			w.PerPaymentThreshold.Format(c), w.YearThreshold.Format(c), yearTotal.Format(c), out.YearStart, CheckTheNotification)
		return out, nil
	}
	label := out.Label
	if label == "" {
		label = "withholding"
	}
	out.Why = fmt.Sprintf("%s at %s on %s, at the rate you set", label, out.Rate, base.Format(c))
	if caughtUp > 0 && w.YearThreshold > 0 && yearTotal > w.YearThreshold {
		out.Why += fmt.Sprintf(". The year threshold is passed, so this includes %s credited earlier in the tax year on which nothing was due then", caughtUp.Format(c))
	} else if caughtUp > 0 {
		out.Why += fmt.Sprintf(". This includes %s credited before this window, because it was paid out together with work credited in it and the payment is above your threshold for one payment", caughtUp.Format(c))
	}
	out.Why += " — " + CheckTheNotification
	return out, nil
}
