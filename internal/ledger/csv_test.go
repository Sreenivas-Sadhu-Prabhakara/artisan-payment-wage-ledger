package ledger

import (
	"strings"
	"testing"
)

func TestParseLooseDateReadsWhatBanksActuallyWrite(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"2026-03-25", "2026-03-25"},
		{"25/03/2026", "2026-03-25"},
		{"25-03-2026", "2026-03-25"},
		{"25-Mar-2026", "2026-03-25"},
		{"25 Mar 2026", "2026-03-25"},
		{"2026/03/25", "2026-03-25"},
		{"25/03/26", "2026-03-25"},
		{"2026-03-25 14:32:01", "2026-03-25"},
		{"25/03/2026 14:32", "2026-03-25"},
		// The trap: in an Indian or Philippine export this is the third of
		// April, not the fourth of March. Day-first layouts are tried first,
		// so an ambiguous date is always read day-first.
		{"03/04/2026", "2026-04-03"},
		// Nothing can read this day-first, so the month-first layout is
		// reached and it means the fourth of December.
		{"12/04/2026", "2026-04-12"},
	}
	for _, c := range cases {
		got, err := ParseLooseDate(c.raw)
		if err != nil {
			t.Errorf("ParseLooseDate(%q): %v", c.raw, err)
			continue
		}
		if got.String() != c.want {
			t.Errorf("ParseLooseDate(%q) = %s, want %s", c.raw, got, c.want)
		}
	}
	for _, raw := range []string{"", "not a date", "32/01/2026", "1985-01-01"} {
		if got, err := ParseLooseDate(raw); err == nil {
			t.Errorf("ParseLooseDate(%q) = %s, want an error", raw, got)
		}
	}
}

func TestReadPayoutCSVFindsTheColumnsRatherThanDemandingALayout(t *testing.T) {
	// A real export: a preamble before the header, the columns in an arbitrary
	// order, the amount in a Debit column with a trailing Dr, a narration
	// carrying the payment handle, and a blank line in the middle.
	file := `Statement of account 1234567890
Period: 01-03-2026 to 31-03-2026

Txn Date,Value Date,Narration,UTR / Ref No.,Debit,Credit
25/03/2026,25/03/2026,UPI/lakshmi@upi/Payment from collective,4123 5678 9012,"9,07.38",

26/03/2026,26/03/2026,UPI/ramesh@upi/Payment from collective,412345678902,"1,250.00",
`
	payouts, warnings, err := ReadPayoutCSV(strings.NewReader(file))
	if err != nil {
		t.Fatalf("%v (warnings %v)", err, warnings)
	}
	if len(payouts) != 2 {
		t.Fatalf("%d rows read, want 2: %+v", len(payouts), payouts)
	}
	first := payouts[0]
	if first.Row != 5 {
		t.Fatalf("the first row is reported as line %d; it is line 5 of the file", first.Row)
	}
	// encoding/csv skips blank lines, so a record's index is not its line. The
	// second payout is on line 7 because line 6 is blank, and a warning that
	// names the wrong line sends the treasurer to the wrong row of their own
	// statement.
	if payouts[1].Row != 7 {
		t.Fatalf("the second row is reported as line %d; it is line 7 of the file", payouts[1].Row)
	}
	if first.Ref != "412356789012" {
		t.Fatalf("the reference read as %q", first.Ref)
	}
	if first.RawRef != "4123 5678 9012" {
		t.Fatalf("the reference as printed was not kept: %q", first.RawRef)
	}
	if first.On.String() != "2026-03-25" {
		t.Fatalf("the date read as %s", first.On)
	}
	if first.Amount != 90738 {
		t.Fatalf("the amount read as %d, want 90738", first.Amount)
	}
	if !strings.Contains(first.Counterparty, "lakshmi@upi") {
		t.Fatalf("the counterparty read as %q", first.Counterparty)
	}
}

func TestReadPayoutCSVTakesADebitHoweverItIsSigned(t *testing.T) {
	file := "date,amount,ref\n2026-03-25,-907.38,412345678901\n"
	payouts, _, err := ReadPayoutCSV(strings.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	if payouts[0].Amount != 90738 {
		t.Fatalf("a debit shown as a negative read as %d", payouts[0].Amount)
	}
}

func TestReadPayoutCSVWarnsAboutABadRowAndKeepsGoing(t *testing.T) {
	file := `date,amount,utr
2026-03-25,907.38,412345678901
not a date,100.00,412345678902
2026-03-26,abc,412345678903
2026-03-27,0.00,412345678904
2026-03-28,50.00,412345678905
`
	payouts, warnings, err := ReadPayoutCSV(strings.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	if len(payouts) != 2 {
		t.Fatalf("%d good rows read, want 2", len(payouts))
	}
	if len(warnings) != 3 {
		t.Fatalf("%d warnings, want one for each bad row: %v", len(warnings), warnings)
	}
	for _, w := range warnings {
		if !strings.HasPrefix(w, "row ") {
			t.Errorf("a warning does not name its row: %q", w)
		}
	}
}

func TestReadPayoutCSVRefusesAFileWithNoUsableColumns(t *testing.T) {
	for _, file := range []string{"", "nothing,useful,here\n1,2,3\n", "date\n2026-03-25\n"} {
		if _, _, err := ReadPayoutCSV(strings.NewReader(file)); err == nil {
			t.Errorf("a file with no date and amount columns was accepted: %q", file)
		}
	}
}

func TestReadPayoutCSVReadsAnArtisanCodeColumnWhenTheFileHasOne(t *testing.T) {
	file := "date,amount,reference,artisan\n2026-03-25,907.38,412345678901,lx-04\n"
	payouts, _, err := ReadPayoutCSV(strings.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	if payouts[0].Artisan != "LX-04" {
		t.Fatalf("the artisan code read as %q", payouts[0].Artisan)
	}
}

func TestWriteLedgerCSVHoldsEveryLineIncludingReversals(t *testing.T) {
	r := paid(t)
	if _, err := r.Reverse(5, "sent to the wrong number", MustParseDate("2026-03-26")); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := WriteLedgerCSV(&out, r); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) != 1+len(r.Entries) {
		t.Fatalf("the export has %d lines for a register of %d entries", len(lines), len(r.Entries))
	}
	if !strings.Contains(lines[0], "reversed_by_line") || !strings.Contains(lines[0], "write_up_lag_days") {
		t.Fatalf("the header is missing the audit columns: %q", lines[0])
	}
	// The reversed payment names its reversal, and the reversal names it back.
	if !strings.Contains(lines[5], ",6,") {
		t.Fatalf("the reversed payment does not point at its reversal: %q", lines[5])
	}
	if !strings.Contains(lines[6], "sent to the wrong number") {
		t.Fatalf("the reversal does not carry its reason: %q", lines[6])
	}
	if !strings.Contains(lines[6], "-907.38") {
		t.Fatalf("the reversal is not the negation of the line it cancels: %q", lines[6])
	}
}

func TestWriteStatementCSVCarriesTheChecksAndTheirLabels(t *testing.T) {
	r := worked(t)
	r.Settings.MinimumWage = MinimumWage{DailyRate: 40000, Source: "state notification for handloom weaving"}
	s, err := r.Statement("LX-04", Date{}, MustParseDate("2026-03-31"), nil)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := WriteStatementCSV(&out, s); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{
		"closing_balance_owed_to_artisan,907.38",
		"minimum_wage_shortfall,242.62",
		CheckTheNotification,
		"closed_through",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the statement export does not carry %q", want)
		}
	}
}

func TestWriteReconciliationCSVShowsTheBasisOfEveryMatch(t *testing.T) {
	r := paid(t)
	rec := r.Reconcile([]Payout{
		{Row: 2, Ref: "412345678901", On: MustParseDate("2026-03-25"), Amount: 9073},
		{Row: 3, Ref: "999999999999", On: MustParseDate("2026-03-25"), Amount: 100000},
	})
	var out strings.Builder
	if err := WriteReconciliationCSV(&out, rec); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{"matched,reference", "amount-mismatch", "in-payouts-not-in-ledger", "payout_total"} {
		if !strings.Contains(text, want) {
			t.Errorf("the reconciliation export does not carry %q", want)
		}
	}
}

func TestWritePanelCSV(t *testing.T) {
	r := worked(t)
	rows, err := r.Panel(nil)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := WritePanelCSV(&out, rows); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.Contains(text, "LX-04,Lakshmi,Pedana") || !strings.Contains(text, "907.38") {
		t.Fatalf("the panel export is missing the artisan or the balance:\n%s", text)
	}
}
