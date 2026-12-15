package ledger

import "testing"

// worked is the example used in the README, on the explainer page and in these
// tests, so that all three say the same thing and a change to the arithmetic
// breaks the documentation's figures too.
//
//	2026-03-02  yarn issued on credit            ₹1,250.00
//	2026-03-03  advance in cash                  ₹2,000.00
//	2026-03-18  2 cotton sarees at ₹1,800.00     ₹3,600.00   9 days
//	2026-03-20  12.25 m at ₹45.50                  ₹557.38   2 days
//	                                      balance   ₹907.38
func worked(t *testing.T) *Register {
	t.Helper()
	r := panel(t)
	mustAppend(t, r, Entry{Artisan: "LX-04", Kind: MaterialDebit, On: MustParseDate("2026-03-02"),
		Amount: 125000, Note: "cotton yarn, 3 kg"}, "2026-03-02")
	mustAppend(t, r, Entry{Artisan: "LX-04", Kind: Advance, On: MustParseDate("2026-03-03"),
		Amount: 200000, Note: "advance before the festival"}, "2026-03-03")
	mustAppend(t, r, Entry{Artisan: "LX-04", Kind: PieceCredit, On: MustParseDate("2026-03-18"),
		Item: "cotton saree", Unit: PerPiece, Rate: 180000, Qty: 2000, Days: 9}, "2026-03-18")
	mustAppend(t, r, Entry{Artisan: "LX-04", Kind: PieceCredit, On: MustParseDate("2026-03-20"),
		Item: "cotton running metre", Unit: PerMetre, Rate: 4550, Qty: 12250, Days: 2}, "2026-03-20")
	return r
}

func TestStatementAddsUpTheWorkedExample(t *testing.T) {
	r := worked(t)
	s, err := r.Statement("LX-04", Date{}, MustParseDate("2026-03-31"), nil)
	if err != nil {
		t.Fatal(err)
	}

	if s.Opening != 0 {
		t.Fatalf("opening balance is %d on an account with nothing before the window", s.Opening)
	}
	if len(s.Lines) != 4 {
		t.Fatalf("the statement has %d lines, want 4", len(s.Lines))
	}
	if s.Totals.Earned != 415738 || s.Totals.Materials != 125000 || s.Totals.Advances != 200000 {
		t.Fatalf("totals are wrong: %+v", s.Totals)
	}
	if s.Closing != 90738 {
		t.Fatalf("closing balance is %d, want 90738 — ₹907.38", s.Closing)
	}
	if s.Closing.Format(INR) != "₹907.38" {
		t.Fatalf("the closing balance formats as %q", s.Closing.Format(INR))
	}

	// The running balance is the opening balance plus everything down to and
	// including that line, in date order.
	wantRunning := []Money{-125000, -325000, 35000, 90738}
	for i, want := range wantRunning {
		if s.Lines[i].Running != want {
			t.Errorf("line %d runs to %d, want %d", i+1, s.Lines[i].Running, want)
		}
	}
}

func TestStatementWindowCarriesAnOpeningBalance(t *testing.T) {
	r := worked(t)
	s, err := r.Statement("LX-04", MustParseDate("2026-03-18"), MustParseDate("2026-03-31"), nil)
	if err != nil {
		t.Fatal(err)
	}
	// The yarn and the advance fall before the window and are carried in.
	if s.Opening != -325000 {
		t.Fatalf("opening balance is %d, want -325000", s.Opening)
	}
	if len(s.Lines) != 2 {
		t.Fatalf("the window holds %d lines, want the two lots", len(s.Lines))
	}
	if s.Closing != 90738 {
		t.Fatalf("closing balance is %d, want 90738 — the window must not change the account", s.Closing)
	}
}

func TestStatementShowsAReversalRatherThanHidingIt(t *testing.T) {
	r := worked(t)
	if _, err := r.Reverse(4, "the metres were measured before shrinking", MustParseDate("2026-03-22")); err != nil {
		t.Fatal(err)
	}
	s, err := r.Statement("LX-04", Date{}, MustParseDate("2026-03-31"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Lines) != 5 {
		t.Fatalf("the statement has %d lines, want 5 — the original and its reversal are both printed", len(s.Lines))
	}
	if s.Lines[3].ReversedBy != 5 {
		t.Fatalf("the reversed line does not say what cancelled it: %+v", s.Lines[3])
	}
	if s.Totals.Reversals != 1 {
		t.Fatalf("the statement counted %d reversals", s.Totals.Reversals)
	}
	if s.Closing != 35000 {
		t.Fatalf("closing balance is %d, want 35000 once the lot is reversed", s.Closing)
	}
	if len(s.Caveats) == 0 {
		t.Fatal("a statement with a correction on it carries no caveat about corrections")
	}
}

func TestWageCheckNeedsAFloorAndDays(t *testing.T) {
	r := worked(t)

	// No floor set: the check says so, in words, and points at the
	// notification rather than inventing a number.
	s, err := r.Statement("LX-04", Date{}, MustParseDate("2026-03-31"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.Wage.Possible {
		t.Fatal("a wage check was made with no daily floor set")
	}
	if s.Wage.Why == "" {
		t.Fatal("the wage check did not say why it could not be made")
	}

	// A floor and no days: still not possible.
	r.Settings.MinimumWage = MinimumWage{DailyRate: 40000, Source: "state notification for handloom weaving"}
	bare := panel(t)
	bare.Settings.MinimumWage = r.Settings.MinimumWage
	mustAppend(t, bare, Entry{Artisan: "LX-04", Kind: PieceCredit, On: MustParseDate("2026-03-18"),
		Item: "cotton saree", Unit: PerPiece, Rate: 180000, Qty: 2000}, "2026-03-18")
	s, err = bare.Statement("LX-04", Date{}, MustParseDate("2026-03-31"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.Wage.Possible {
		t.Fatal("a wage check was made with no days of work recorded")
	}
	if s.Wage.LotsWithoutDays != 1 {
		t.Fatalf("%d lots were reported as having no days, want 1", s.Wage.LotsWithoutDays)
	}
}

func TestWageCheckFindsAShortfallExactly(t *testing.T) {
	r := worked(t)
	// ₹400.00 a day, a figure the user typed in and the tool asserts nothing
	// about.
	r.Settings.MinimumWage = MinimumWage{DailyRate: 40000, Source: "state notification, dated — check the current notification"}

	s, err := r.Statement("LX-04", Date{}, MustParseDate("2026-03-31"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Wage.Possible {
		t.Fatalf("the check was not made: %s", s.Wage.Why)
	}
	if s.Wage.Days != 11 || s.Wage.Gross != 415738 {
		t.Fatalf("the check used %d days and %d gross, want 11 and 415738", s.Wage.Days, s.Wage.Gross)
	}
	if s.Wage.PerDay != 37794 {
		t.Fatalf("earnings a day are %d, want 37794 — ₹377.94", s.Wage.PerDay)
	}
	if s.Wage.Meets {
		t.Fatal("₹377.94 a day was reported as meeting a ₹400.00 floor")
	}
	// 11 days x ₹400.00 is ₹4,400.00 against ₹4,157.38 earned.
	if s.Wage.Shortfall != 24262 {
		t.Fatalf("the shortfall is %d, want 24262 — ₹242.62", s.Wage.Shortfall)
	}
}

func TestWageCheckVerdictDoesNotDependOnRounding(t *testing.T) {
	// One day, one lot, earnings one paisa under the floor. Dividing first and
	// comparing afterwards would round ₹399.99 up to ₹400 on some figures and
	// call a shortfall a pass. Comparing gross against floor × days cannot.
	r := panel(t)
	r.Settings.MinimumWage = MinimumWage{DailyRate: 40000}
	mustAppend(t, r, Entry{Artisan: "LX-04", Kind: PieceCredit, On: MustParseDate("2026-03-18"),
		Item: "dupatta", Unit: PerPiece, Rate: 39999, Qty: 1000, Days: 1}, "2026-03-18")

	s, err := r.Statement("LX-04", Date{}, MustParseDate("2026-03-31"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.Wage.Meets || s.Wage.Shortfall != 1 {
		t.Fatalf("a wage one paisa short was judged %v with a shortfall of %d", s.Wage.Meets, s.Wage.Shortfall)
	}

	// Exactly on the floor meets it.
	exact := panel(t)
	exact.Settings.MinimumWage = MinimumWage{DailyRate: 40000}
	mustAppend(t, exact, Entry{Artisan: "LX-04", Kind: PieceCredit, On: MustParseDate("2026-03-18"),
		Item: "dupatta", Unit: PerPiece, Rate: 40000, Qty: 1000, Days: 1}, "2026-03-18")
	s, err = exact.Statement("LX-04", Date{}, MustParseDate("2026-03-31"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Wage.Meets || s.Wage.Shortfall != 0 {
		t.Fatalf("a wage exactly on the floor was judged short by %d", s.Wage.Shortfall)
	}
}

func TestWithholdingIsOffUntilTheUserConfiguresIt(t *testing.T) {
	r := worked(t)
	s, err := r.Statement("LX-04", Date{}, MustParseDate("2026-03-31"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.Withholding.Active || s.Withholding.Amount != 0 {
		t.Fatalf("the tool volunteered a deduction of %d from a wage", s.Withholding.Amount)
	}
	if s.Withholding.Why == "" {
		t.Fatal("the statement did not say that no withholding is configured")
	}
}

func TestWithholdingUsesTheUsersOwnFigures(t *testing.T) {
	r := worked(t)
	r.Settings.Withholding = Withholding{Active: true, Label: "TDS u/s 194C", BasisPoints: 100}

	s, err := r.Statement("LX-04", Date{}, MustParseDate("2026-03-31"), nil)
	if err != nil {
		t.Fatal(err)
	}
	// 1% of ₹4,157.38 is ₹41.5738, which rounds to ₹41.57.
	if s.Withholding.Amount != 4157 {
		t.Fatalf("withholding is %d, want 4157", s.Withholding.Amount)
	}
	if s.Withholding.Rate != "1%" {
		t.Fatalf("the rate reads %q, want 1%%", s.Withholding.Rate)
	}

	// A threshold above the year's gross switches it off again.
	r.Settings.Withholding.YearThreshold = 1000000
	s, err = r.Statement("LX-04", Date{}, MustParseDate("2026-03-31"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.Withholding.Amount != 0 {
		t.Fatalf("withholding of %d was taken below the user's own year threshold", s.Withholding.Amount)
	}
}

func TestWithholdingValidation(t *testing.T) {
	if err := (Withholding{Active: true, BasisPoints: 0}).Validate(); err == nil {
		t.Fatal("withholding was switched on with a rate of nothing")
	}
	if err := (Withholding{BasisPoints: 9000}).Validate(); err == nil {
		t.Fatal("a rate of 90% was accepted")
	}
	if err := (Withholding{Active: true, BasisPoints: 250, Label: "TDS"}).Validate(); err != nil {
		t.Fatalf("a reasonable configuration was refused: %v", err)
	}
	if err := (MinimumWage{DailyRate: MaxDailyWage + 1}).Validate(); err == nil {
		t.Fatal("an absurd daily wage was accepted")
	}
}

func TestWithholdingDueNamesTheUsersFiguresAndTheNotification(t *testing.T) {
	w := Withholding{Active: true, Label: "TDS u/s 194C", BasisPoints: 100, YearThreshold: 10000000}
	amount, why, err := w.Due(360000, 0)
	if err != nil {
		t.Fatal(err)
	}
	if amount != 0 {
		t.Fatalf("withholding of %d was taken below the threshold", amount)
	}
	amount, why, err = w.Due(360000, 10000000)
	if err != nil {
		t.Fatal(err)
	}
	if amount != 3600 {
		t.Fatalf("withholding is %d, want 3600", amount)
	}
	if !contains(why, CheckTheNotification) {
		t.Fatalf("the reason %q does not tell the user to check the current notification", why)
	}
}

func TestSettingsValidate(t *testing.T) {
	s := DefaultSettings()
	if err := s.Validate(); err != nil {
		t.Fatalf("the defaults do not validate: %v", err)
	}
	s.WriteUpDays = MaxWriteUpDays + 1
	if err := s.Validate(); err == nil {
		t.Fatal("a write-up window of half a year was accepted")
	}
	s = DefaultSettings()
	s.MatchWindowDays = MaxMatchWindowDays + 1
	if err := s.Validate(); err == nil {
		t.Fatal("a matching window of three weeks was accepted")
	}
}

func TestStatementRefusesAnUnknownArtisan(t *testing.T) {
	r := panel(t)
	if _, err := r.Statement("ZZ-99", Date{}, Date{}, nil); err == nil {
		t.Fatal("a statement was produced for somebody not on the panel")
	}
}

func TestStatementMarksPaymentsThatAreNotReconciled(t *testing.T) {
	r := worked(t)
	mustAppend(t, r, Entry{Artisan: "LX-04", Kind: Payment, On: MustParseDate("2026-03-25"),
		Amount: 90738, Channel: ChannelUPI, Ref: "412345678901"}, "2026-03-25")

	s, err := r.Statement("LX-04", Date{}, MustParseDate("2026-03-31"), nil)
	if err != nil {
		t.Fatal(err)
	}
	last := s.Lines[len(s.Lines)-1]
	if last.Matched {
		t.Fatal("a payment nobody has reconciled is marked as matched")
	}
	if len(s.Caveats) == 0 {
		t.Fatal("a statement with an unreconciled payment carries no caveat")
	}

	s, err = r.Statement("LX-04", Date{}, MustParseDate("2026-03-31"), map[int]string{5: "412345678901"})
	if err != nil {
		t.Fatal(err)
	}
	last = s.Lines[len(s.Lines)-1]
	if !last.Matched {
		t.Fatal("a matched payment is not marked as matched")
	}
}
