package ledger

import (
	"testing"
)

// panel builds a register with one artisan on it, the fixture almost every
// test here starts from.
func panel(t *testing.T) *Register {
	t.Helper()
	r := New()
	r.Settings.Collective = "Kalamkari Makers' Collective"
	if _, err := r.PutArtisan(Artisan{Code: "LX-04", Name: "Lakshmi", Village: "Pedana", Handle: "lakshmi@upi", Active: true}); err != nil {
		t.Fatal(err)
	}
	return r
}

func mustAppend(t *testing.T, r *Register, e Entry, today string) Entry {
	t.Helper()
	saved, err := r.Append(e, MustParseDate(today))
	if err != nil {
		t.Fatalf("appending %s: %v", e.Kind, err)
	}
	return saved
}

func TestAppendAssignsLineNumbersThatNeverRepeat(t *testing.T) {
	r := panel(t)
	first := mustAppend(t, r, Entry{Artisan: "lx-04", Kind: Advance, On: MustParseDate("2026-03-03"), Amount: 200000}, "2026-03-03")
	second := mustAppend(t, r, Entry{Artisan: "LX-04", Kind: MaterialDebit, On: MustParseDate("2026-03-04"), Amount: 125000}, "2026-03-04")

	if first.Seq != 1 || second.Seq != 2 {
		t.Fatalf("line numbers are %d and %d, want 1 and 2", first.Seq, second.Seq)
	}
	if first.Artisan != "LX-04" {
		t.Fatalf("the artisan code was stored as %q, want it normalised to LX-04", first.Artisan)
	}
	if first.PostedOn.String() != "2026-03-03" {
		t.Fatalf("posted on %s, want the day it was written", first.PostedOn)
	}
	if r.NextSeq != 3 {
		t.Fatalf("NextSeq is %d, want 3", r.NextSeq)
	}
	// Reversing the last line must not let its number be handed out again: a
	// reused number would make a correction point at the wrong line.
	if _, err := r.Reverse(2, "wrong artisan", MustParseDate("2026-03-05")); err != nil {
		t.Fatal(err)
	}
	third := mustAppend(t, r, Entry{Artisan: "LX-04", Kind: Advance, On: MustParseDate("2026-03-05"), Amount: 100}, "2026-03-05")
	if third.Seq != 4 {
		t.Fatalf("the line after a reversal took number %d, want 4", third.Seq)
	}
}

func TestAppendRefusesAFutureDate(t *testing.T) {
	r := panel(t)
	_, err := r.Append(Entry{Artisan: "LX-04", Kind: Advance, On: MustParseDate("2026-03-10"), Amount: 100}, MustParseDate("2026-03-09"))
	if err == nil {
		t.Fatal("a line dated tomorrow was accepted; a register records what has happened")
	}
}

func TestAppendRefusesALineBehindAPaymentThatStands(t *testing.T) {
	r := panel(t)
	mustAppend(t, r, Entry{Artisan: "LX-04", Kind: PieceCredit, On: MustParseDate("2026-03-02"),
		Item: "cotton saree", Unit: PerPiece, Rate: 180000, Qty: 2000}, "2026-03-02")
	payment := mustAppend(t, r, Entry{Artisan: "LX-04", Kind: Payment, On: MustParseDate("2026-03-10"),
		Amount: 360000, Channel: ChannelUPI, Ref: "412345678901"}, "2026-03-10")

	if got := r.ClosedThrough("LX-04"); got.String() != "2026-03-10" {
		t.Fatalf("the account is closed through %s, want 2026-03-10", got)
	}

	// This is the rule that makes the register worth keeping: once money has
	// gone out on the strength of it, nothing can be written behind the day it
	// went out.
	_, err := r.Append(Entry{Artisan: "LX-04", Kind: Advance, On: MustParseDate("2026-03-08"), Amount: 50000}, MustParseDate("2026-03-12"))
	if err == nil {
		t.Fatal("a line was written behind a payment that still stands")
	}

	// Today's line is fine, and so is a line on the day of the payment.
	mustAppend(t, r, Entry{Artisan: "LX-04", Kind: Advance, On: MustParseDate("2026-03-10"), Amount: 50000}, "2026-03-12")
	mustAppend(t, r, Entry{Artisan: "LX-04", Kind: Advance, On: MustParseDate("2026-03-12"), Amount: 50000}, "2026-03-12")

	// Reversing the payment re-opens the account, because the payment it was
	// closed by did not happen.
	if _, err := r.Reverse(payment.Seq, "sent to the wrong number", MustParseDate("2026-03-12")); err != nil {
		t.Fatal(err)
	}
	if got := r.ClosedThrough("LX-04"); !got.Zero() {
		t.Fatalf("the account is still closed through %s after the only payment was reversed", got)
	}
}

func TestAppendRefusesALineOlderThanTheWriteUpWindow(t *testing.T) {
	r := panel(t)
	r.Settings.WriteUpDays = 7
	_, err := r.Append(Entry{Artisan: "LX-04", Kind: Advance, On: MustParseDate("2026-03-01"), Amount: 100}, MustParseDate("2026-03-20"))
	if err == nil {
		t.Fatal("a line nineteen days old was accepted into a seven-day write-up window")
	}
	// Exactly at the edge of the window is in.
	mustAppend(t, r, Entry{Artisan: "LX-04", Kind: Advance, On: MustParseDate("2026-03-13"), Amount: 100}, "2026-03-20")
}

func TestAppendRefusesALineForSomebodyNotOnThePanel(t *testing.T) {
	r := panel(t)
	if _, err := r.Append(Entry{Artisan: "ZZ-99", Kind: Advance, On: MustParseDate("2026-03-03"), Amount: 100}, MustParseDate("2026-03-03")); err == nil {
		t.Fatal("a line was written to an artisan who is not on the panel")
	}
	if err := r.SetArtisanActive("LX-04", false); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Append(Entry{Artisan: "LX-04", Kind: Advance, On: MustParseDate("2026-03-03"), Amount: 100}, MustParseDate("2026-03-03")); err == nil {
		t.Fatal("a line was written to an artisan who has left the panel")
	}
	// Their existing lines are untouched by being taken off the panel: an
	// inactive artisan is hidden from the forms, never deleted.
	if _, found := r.Artisan("LX-04"); !found {
		t.Fatal("the artisan disappeared when they were taken off the panel")
	}
}

func TestAppendFreezesThePieceCreditArithmetic(t *testing.T) {
	r := panel(t)
	// The caller's amount is ignored: the interface must never be able to post
	// a lot whose total disagrees with its own rate and quantity.
	saved := mustAppend(t, r, Entry{Artisan: "LX-04", Kind: PieceCredit, On: MustParseDate("2026-03-20"),
		Item: "cotton running metre", Unit: PerMetre, Rate: 4550, Qty: 12250, Amount: 999999, Days: 2}, "2026-03-20")
	if saved.Amount != 55738 {
		t.Fatalf("the lot was posted at %d, want the 55738 its own rate and quantity come to", saved.Amount)
	}
}

func TestAppendRefusesAnElectronicPayoutWithNoReference(t *testing.T) {
	r := panel(t)
	if _, err := r.Append(Entry{Artisan: "LX-04", Kind: Payment, On: MustParseDate("2026-03-10"),
		Amount: 100, Channel: ChannelGCash}, MustParseDate("2026-03-10")); err == nil {
		t.Fatal("a GCash payout with no reference was accepted; it could never be reconciled")
	}
	// Cash has no reference and cannot have one.
	saved := mustAppend(t, r, Entry{Artisan: "LX-04", Kind: Payment, On: MustParseDate("2026-03-10"),
		Amount: 100, Channel: ChannelCash, Ref: "nonsense"}, "2026-03-10")
	if saved.Ref != "" {
		t.Fatalf("a cash payment kept the reference %q", saved.Ref)
	}
}

func TestAppendRefusesTheSameReferenceTwice(t *testing.T) {
	r := panel(t)
	mustAppend(t, r, Entry{Artisan: "LX-04", Kind: Payment, On: MustParseDate("2026-03-10"),
		Amount: 100, Channel: ChannelUPI, Ref: "4123 5678 9012"}, "2026-03-10")
	// The same transfer typed twice is the commonest way a register ends up
	// claiming to have paid an artisan twice. Normalisation means the spacing
	// does not disguise it.
	if _, err := r.Append(Entry{Artisan: "LX-04", Kind: Payment, On: MustParseDate("2026-03-11"),
		Amount: 100, Channel: ChannelUPI, Ref: "412356789012"}, MustParseDate("2026-03-11")); err == nil {
		t.Fatal("the same payout reference was accepted on two lines")
	}
}

func TestAppendRefusesANegativeOrAbsurdAmount(t *testing.T) {
	r := panel(t)
	for _, amount := range []Money{0, -100, MaxLineAmount + 1} {
		if _, err := r.Append(Entry{Artisan: "LX-04", Kind: Advance, On: MustParseDate("2026-03-03"), Amount: amount},
			MustParseDate("2026-03-03")); err == nil {
			t.Errorf("an advance of %d was accepted", amount)
		}
	}
}

func TestDeductionMustSayWhatItIsFor(t *testing.T) {
	r := panel(t)
	if _, err := r.Append(Entry{Artisan: "LX-04", Kind: Deduction, On: MustParseDate("2026-03-03"), Amount: 5000},
		MustParseDate("2026-03-03")); err == nil {
		t.Fatal("an unexplained deduction from a wage was accepted")
	}
	mustAppend(t, r, Entry{Artisan: "LX-04", Kind: Deduction, On: MustParseDate("2026-03-03"), Amount: 5000,
		Note: "cloth damaged in the dyeing, agreed with Lakshmi"}, "2026-03-03")
}

func TestReverseAppendsAnExactNegationAndChangesNothing(t *testing.T) {
	r := panel(t)
	original := mustAppend(t, r, Entry{Artisan: "LX-04", Kind: PieceCredit, On: MustParseDate("2026-03-20"),
		Item: "cotton running metre", Unit: PerMetre, Rate: 4550, Qty: 12250, Days: 2}, "2026-03-20")

	reversal, err := r.Reverse(original.Seq, "the metres were measured before shrinking", MustParseDate("2026-03-22"))
	if err != nil {
		t.Fatal(err)
	}

	// The original line is exactly as it was written.
	again, _ := r.Find(original.Seq)
	if again != original {
		t.Fatalf("the original line changed when it was reversed:\n%+v\n%+v", original, again)
	}
	if reversal.Amount != -original.Amount || reversal.Qty != -original.Qty || reversal.Days != -original.Days {
		t.Fatalf("the reversal is not the exact negation of the line it cancels: %+v", reversal)
	}
	if reversal.Corrects != original.Seq {
		t.Fatalf("the reversal points at line %d, want %d", reversal.Corrects, original.Seq)
	}
	if reversal.On.String() != "2026-03-22" || reversal.PostedOn.String() != "2026-03-22" {
		t.Fatalf("the reversal is dated %s; a correction happens on the day it is found", reversal.On)
	}
	balance, err := r.Balance("LX-04")
	if err != nil {
		t.Fatal(err)
	}
	if balance != 0 {
		t.Fatalf("the balance after a line and its reversal is %d, want nothing", balance)
	}
}

func TestReverseRefusesWhatWouldMakeTheTrailUseless(t *testing.T) {
	r := panel(t)
	first := mustAppend(t, r, Entry{Artisan: "LX-04", Kind: Advance, On: MustParseDate("2026-03-03"), Amount: 200000}, "2026-03-03")

	if _, err := r.Reverse(first.Seq, "   ", MustParseDate("2026-03-04")); err == nil {
		t.Fatal("a line was cancelled with no reason given")
	}
	if _, err := r.Reverse(99, "typo", MustParseDate("2026-03-04")); err == nil {
		t.Fatal("a line that does not exist was reversed")
	}
	reversal, err := r.Reverse(first.Seq, "paid to the wrong artisan", MustParseDate("2026-03-04"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Reverse(first.Seq, "again", MustParseDate("2026-03-05")); err == nil {
		t.Fatal("the same line was reversed twice")
	}
	if _, err := r.Reverse(reversal.Seq, "undo the undo", MustParseDate("2026-03-05")); err == nil {
		t.Fatal("a reversal was itself reversed; corrections must go forward, not in circles")
	}
}

func TestNothingIsEverRemovedFromTheRegister(t *testing.T) {
	r := panel(t)
	mustAppend(t, r, Entry{Artisan: "LX-04", Kind: Advance, On: MustParseDate("2026-03-03"), Amount: 200000}, "2026-03-03")
	mustAppend(t, r, Entry{Artisan: "LX-04", Kind: MaterialDebit, On: MustParseDate("2026-03-04"), Amount: 125000}, "2026-03-04")
	before := len(r.Entries)

	if _, err := r.Reverse(1, "wrong amount", MustParseDate("2026-03-05")); err != nil {
		t.Fatal(err)
	}
	mustAppend(t, r, Entry{Artisan: "LX-04", Kind: Advance, On: MustParseDate("2026-03-05"), Amount: 20000}, "2026-03-05")
	if err := r.SetArtisanActive("LX-04", false); err != nil {
		t.Fatal(err)
	}
	r.Normalise()

	if len(r.Entries) != before+2 {
		t.Fatalf("the register holds %d lines after two more were added to %d", len(r.Entries), before)
	}
	for i, want := range []int{1, 2, 3, 4} {
		if r.Entries[i].Seq != want {
			t.Fatalf("line %d is numbered %d, want %d; numbers are never reassigned", i, r.Entries[i].Seq, want)
		}
	}
}

func TestBalanceAndPanel(t *testing.T) {
	r := worked(t)
	balance, err := r.Balance("LX-04")
	if err != nil {
		t.Fatal(err)
	}
	// 3,600.00 + 557.38 earned, less 1,250.00 of yarn and a 2,000.00 advance.
	if balance != 90738 {
		t.Fatalf("balance is %d, want 90738", balance)
	}

	rows, err := r.Panel(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("the panel has %d rows, want 1", len(rows))
	}
	row := rows[0]
	if row.Earned != 415738 || row.Materials != 125000 || row.Advances != 200000 || row.Balance != 90738 {
		t.Fatalf("panel row totals are wrong: %+v", row)
	}
	if row.Lines != 4 {
		t.Fatalf("the panel counted %d lines, want 4", row.Lines)
	}
}

func TestPanelCountsUnreconciledPaymentsButNotCash(t *testing.T) {
	r := worked(t)
	mustAppend(t, r, Entry{Artisan: "LX-04", Kind: Payment, On: MustParseDate("2026-03-25"),
		Amount: 90738, Channel: ChannelUPI, Ref: "412345678901"}, "2026-03-25")
	mustAppend(t, r, Entry{Artisan: "LX-04", Kind: Payment, On: MustParseDate("2026-03-25"),
		Amount: 100, Channel: ChannelCash}, "2026-03-25")

	rows, err := r.Panel(nil)
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Unreconciled != 1 {
		t.Fatalf("%d payments count as unreconciled, want only the electronic one", rows[0].Unreconciled)
	}
	rows, err = r.Panel(map[int]bool{5: true})
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Unreconciled != 0 {
		t.Fatalf("%d payments count as unreconciled after the transfer was matched", rows[0].Unreconciled)
	}
}

func TestPutArtisanRules(t *testing.T) {
	r := New()
	if _, err := r.PutArtisan(Artisan{Code: "", Name: "No code"}); err == nil {
		t.Fatal("an artisan with no code was accepted")
	}
	if _, err := r.PutArtisan(Artisan{Code: "LX 04", Name: "Spaces"}); err == nil {
		t.Fatal("a code with a space in it was accepted")
	}
	if _, err := r.PutArtisan(Artisan{Code: "LX-04", Name: ""}); err == nil {
		t.Fatal("an artisan with no name was accepted")
	}
	if _, err := r.PutArtisan(Artisan{Code: "lx-04", Name: "Lakshmi", Handle: "lakshmi@upi", Active: true}); err != nil {
		t.Fatal(err)
	}
	// Two artisans sharing one payment handle would make every payout
	// ambiguous, which is the one thing this tool exists to prevent.
	if _, err := r.PutArtisan(Artisan{Code: "RM-11", Name: "Ramesh", Handle: "lakshmi@upi", Active: true}); err == nil {
		t.Fatal("two artisans were given the same payment handle")
	}
	// Updating the same artisan keeps their own handle.
	if _, err := r.PutArtisan(Artisan{Code: "LX-04", Name: "Lakshmi Devi", Handle: "lakshmi@upi", Active: true}); err != nil {
		t.Fatal(err)
	}
	if len(r.Artisans) != 1 {
		t.Fatalf("the panel has %d artisans after one was updated", len(r.Artisans))
	}
}

func TestNormaliseRepairsAHandEditedFileWithoutLosingALine(t *testing.T) {
	r := New()
	r.Entries = []Entry{
		{Seq: 7, Artisan: "LX-04", Kind: Advance, On: MustParseDate("2026-03-09"), Amount: 100},
		{Seq: 3, Artisan: "LX-04", Kind: Advance, On: MustParseDate("2026-03-03"), Amount: 100},
	}
	r.NextSeq = 1
	r.Normalise()

	if len(r.Entries) != 2 {
		t.Fatalf("Normalise dropped a line")
	}
	if r.Entries[0].Seq != 3 || r.Entries[1].Seq != 7 {
		t.Fatalf("lines are not in line order after Normalise: %d, %d", r.Entries[0].Seq, r.Entries[1].Seq)
	}
	if r.NextSeq != 8 {
		t.Fatalf("NextSeq is %d, want 8 so that 7 can never be handed out again", r.NextSeq)
	}
	if r.Entries[0].PostedOn.Zero() {
		t.Fatal("a line with no posting date was left with none")
	}
}

func TestNormaliseCode(t *testing.T) {
	for raw, want := range map[string]string{" lx-04 ": "LX-04", "LX-04": "LX-04", "": ""} {
		if got := NormaliseCode(raw); got != want {
			t.Errorf("NormaliseCode(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestNormaliseRef(t *testing.T) {
	for raw, want := range map[string]string{
		"4123 5678 9012":  "412356789012",
		"412345678901":    "412345678901",
		"sbin-1234567890": "SBIN1234567890",
		"  ":              "",
	} {
		if got := NormaliseRef(raw); got != want {
			t.Errorf("NormaliseRef(%q) = %q, want %q", raw, got, want)
		}
	}
}
