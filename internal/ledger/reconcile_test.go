package ledger

import (
	"strings"
	"testing"
)

// paid is the worked example with the balance sent out by UPI.
func paid(t *testing.T) *Register {
	t.Helper()
	r := worked(t)
	mustAppend(t, r, Entry{Artisan: "LX-04", Kind: Payment, On: MustParseDate("2026-03-25"),
		Amount: 90738, Channel: ChannelUPI, Ref: "412345678901"}, "2026-03-25")
	return r
}

func exception(rec Reconciliation, code string) (Exception, bool) {
	for _, e := range rec.Exceptions {
		if e.Code == code {
			return e, true
		}
	}
	return Exception{}, false
}

func TestReconcileMatchesOnTheReference(t *testing.T) {
	r := paid(t)
	rec := r.Reconcile([]Payout{
		{Row: 2, Ref: "412345678901", RawRef: "4123 5678 9012", On: MustParseDate("2026-03-25"),
			Amount: 90738, Counterparty: "lakshmi@upi"},
	})

	if len(rec.Matches) != 1 {
		t.Fatalf("%d matches, want 1", len(rec.Matches))
	}
	m := rec.Matches[0]
	if m.Basis != ByReference || !m.Basis.Evidence() {
		t.Fatalf("matched on %q, want the reference", m.Basis)
	}
	if m.Difference != 0 {
		t.Fatalf("the match reports a difference of %d", m.Difference)
	}
	if rec.MatchedSeqs[5] != "412345678901" {
		t.Fatalf("the matched line is not recorded: %+v", rec.MatchedSeqs)
	}
	if len(rec.Exceptions) != 0 {
		t.Fatalf("a clean reconciliation produced %d exceptions: %+v", len(rec.Exceptions), rec.Exceptions)
	}
	if rec.Difference != 0 {
		t.Fatalf("the two sides differ by %d", rec.Difference)
	}
}

func TestReconcileFlagsAReferenceThatMatchesWithTheWrongAmount(t *testing.T) {
	// The most valuable thing reconciliation ever finds: the transfer is the
	// transfer, but one of the two figures is wrong, and the artisan's balance
	// depends on which.
	r := paid(t)
	rec := r.Reconcile([]Payout{
		{Row: 2, Ref: "412345678901", On: MustParseDate("2026-03-25"), Amount: 9073, Counterparty: "lakshmi@upi"},
	})
	if len(rec.Matches) != 1 {
		t.Fatalf("%d matches, want 1 — a reference match is a match even when the amounts differ", len(rec.Matches))
	}
	if rec.Matches[0].Difference != 90738-9073 {
		t.Fatalf("the difference is %d", rec.Matches[0].Difference)
	}
	e, found := exception(rec, "amount-mismatch")
	if !found {
		t.Fatalf("no amount mismatch was raised: %+v", rec.Exceptions)
	}
	if !e.Serious {
		t.Fatal("an amount mismatch was raised as a tidiness note")
	}
}

func TestReconcileFlagsAReferenceMatchedFarFromItsDate(t *testing.T) {
	r := paid(t)
	rec := r.Reconcile([]Payout{
		{Row: 2, Ref: "412345678901", On: MustParseDate("2026-04-15"), Amount: 90738},
	})
	if _, found := exception(rec, "date-far-apart"); !found {
		t.Fatalf("a reference matched three weeks from its line raised nothing: %+v", rec.Exceptions)
	}
}

func TestReconcileSuggestsOnTheHandleWithoutCountingItAsMatched(t *testing.T) {
	r := worked(t)
	// A payment written up with a reference the treasurer invented, so the
	// reference cannot match.
	mustAppend(t, r, Entry{Artisan: "LX-04", Kind: Payment, On: MustParseDate("2026-03-25"),
		Amount: 90738, Channel: ChannelUPI, Ref: "PAIDBYHAND"}, "2026-03-25")

	rec := r.Reconcile([]Payout{
		{Row: 2, Ref: "412345678901", On: MustParseDate("2026-03-26"), Amount: 90738,
			Counterparty: "UPI/lakshmi@upi/Payment from Collective"},
	})
	if len(rec.Matches) != 0 {
		t.Fatalf("%d matches, want none — nothing matched on a reference", len(rec.Matches))
	}
	if len(rec.Suggested) != 1 {
		t.Fatalf("%d suggestions, want 1", len(rec.Suggested))
	}
	s := rec.Suggested[0]
	if s.Basis != ByHandle || s.Basis.Evidence() {
		t.Fatalf("suggested on %q, and Evidence() says %v", s.Basis, s.Basis.Evidence())
	}
	// A suggestion is not a reconciliation: the statement must still say the
	// payment has not been seen in a payout file.
	if _, matched := rec.MatchedSeqs[5]; matched {
		t.Fatal("an unconfirmed suggestion was counted as a match")
	}
}

func TestReconcileRefusesToGuessBetweenTwoIdenticalRows(t *testing.T) {
	r := worked(t)
	if _, err := r.PutArtisan(Artisan{Code: "RM-11", Name: "Ramesh", Handle: "", Active: true}); err != nil {
		t.Fatal(err)
	}
	mustAppend(t, r, Entry{Artisan: "RM-11", Kind: Payment, On: MustParseDate("2026-03-25"),
		Amount: 50000, Channel: ChannelUPI, Ref: "NOTINTHEFILE"}, "2026-03-25")

	rec := r.Reconcile([]Payout{
		{Row: 2, Ref: "412345678901", On: MustParseDate("2026-03-25"), Amount: 50000},
		{Row: 3, Ref: "412345678902", On: MustParseDate("2026-03-25"), Amount: 50000},
	})
	if len(rec.Suggested) != 0 {
		t.Fatalf("the tool guessed between two identical rows: %+v", rec.Suggested)
	}
	if _, found := exception(rec, "ambiguous"); !found {
		t.Fatalf("no ambiguity was reported: %+v", rec.Exceptions)
	}
}

func TestReconcileReportsBothSidesOfWhatIsMissing(t *testing.T) {
	r := paid(t)
	rec := r.Reconcile([]Payout{
		{Row: 7, Ref: "999999999999", On: MustParseDate("2026-03-26"), Amount: 123400, Counterparty: "SOMEONE ELSE"},
	})

	missing, found := exception(rec, "in-ledger-not-in-payouts")
	if !found {
		t.Fatalf("a payment with no payout row was not reported: %+v", rec.Exceptions)
	}
	if missing.Seq != 5 || !strings.Contains(missing.What, "Lakshmi") {
		t.Fatalf("the exception does not name the line and the artisan: %+v", missing)
	}

	stray, found := exception(rec, "in-payouts-not-in-ledger")
	if !found {
		t.Fatalf("a payout row with no payment line was not reported: %+v", rec.Exceptions)
	}
	if stray.Row != 7 {
		t.Fatalf("the exception points at row %d, want 7", stray.Row)
	}
	if rec.Difference != 90738-123400 {
		t.Fatalf("the two totals differ by %d", rec.Difference)
	}
}

func TestReconcileReportsTheSameReferenceOnTwoPayoutRows(t *testing.T) {
	r := paid(t)
	rec := r.Reconcile([]Payout{
		{Row: 2, Ref: "412345678901", On: MustParseDate("2026-03-25"), Amount: 90738},
		{Row: 9, Ref: "412345678901", On: MustParseDate("2026-03-25"), Amount: 90738},
	})
	e, found := exception(rec, "duplicate-payout-ref")
	if !found {
		t.Fatalf("a reference on two payout rows was not reported: %+v", rec.Exceptions)
	}
	if !e.Serious {
		t.Fatal("a possible double debit was raised as a tidiness note")
	}
}

func TestReconcileIgnoresCashAndReversedPayments(t *testing.T) {
	r := worked(t)
	mustAppend(t, r, Entry{Artisan: "LX-04", Kind: Payment, On: MustParseDate("2026-03-25"),
		Amount: 5000, Channel: ChannelCash, Note: "handed over at the shed"}, "2026-03-25")
	wrong := mustAppend(t, r, Entry{Artisan: "LX-04", Kind: Payment, On: MustParseDate("2026-03-25"),
		Amount: 90738, Channel: ChannelUPI, Ref: "412345678901"}, "2026-03-25")
	if _, err := r.Reverse(wrong.Seq, "sent to the wrong number", MustParseDate("2026-03-26")); err != nil {
		t.Fatal(err)
	}

	rec := r.Reconcile(nil)
	if rec.Payments != 0 {
		t.Fatalf("%d payments are in scope, want none: cash cannot be reconciled and a reversed transfer did not happen", rec.Payments)
	}
	if len(rec.Exceptions) != 0 {
		t.Fatalf("reconciling nothing against nothing raised %d exceptions: %+v", len(rec.Exceptions), rec.Exceptions)
	}
}

func TestReconcileHonoursTheMatchingWindow(t *testing.T) {
	r := worked(t)
	mustAppend(t, r, Entry{Artisan: "LX-04", Kind: Payment, On: MustParseDate("2026-03-25"),
		Amount: 90738, Channel: ChannelInstaPay, Ref: "NOTINTHEFILE"}, "2026-03-25")
	payouts := []Payout{{Row: 2, On: MustParseDate("2026-03-28"), Amount: 90738, Counterparty: "lakshmi@upi"}}

	r.Settings.MatchWindowDays = 3
	if rec := r.Reconcile(payouts); len(rec.Suggested) != 1 {
		t.Fatalf("a payout three days later was not suggested inside a three-day window")
	}
	r.Settings.MatchWindowDays = 1
	if rec := r.Reconcile(payouts); len(rec.Suggested) != 0 {
		t.Fatalf("a payout three days later was suggested inside a one-day window")
	}
}

func TestClassifyRefDescribesShapeAndNothingMore(t *testing.T) {
	cases := []struct {
		ref   string
		code  string
		known bool
	}{
		{"412345678901", "rrn12", true},
		{"4123 5678 9012", "rrn12", true},
		{"SBIN123456789012", "utr16", true},
		{"1234567890123", "other", false},
		{"GC-9A7", "short", false},
		{"", "none", false},
	}
	for _, c := range cases {
		got := ClassifyRef(c.ref)
		if got.Code != c.code || got.Known != c.known {
			t.Errorf("ClassifyRef(%q) = %+v, want code %q known %v", c.ref, got, c.code, c.known)
		}
		if got.Note == "" {
			t.Errorf("ClassifyRef(%q) returned no note", c.ref)
		}
	}
}
