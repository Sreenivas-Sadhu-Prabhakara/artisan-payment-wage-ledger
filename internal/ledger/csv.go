package ledger

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// maxPayoutRows caps an import. A monthly payout file for a maker panel is
// tens of rows; ten thousand is somebody importing their whole bank history,
// which the tool will do, and a hundred thousand is a mistake.
const maxPayoutRows = 10000

// ReadPayoutCSV reads a payout file exported from a bank, a UPI app or GCash.
//
// Every bank in two countries names its columns differently and none of them
// was designed for this, so the reader looks for the column rather than
// demanding a layout: anything whose header contains "utr", "rrn", "ref" or
// "transaction id" is the reference; "date" is the date; "amount", "debit" or
// "withdrawal" is the amount; "beneficiary", "payee", "to", "narration",
// "particulars", "remarks" or "details" is the counterparty.
//
// A row that cannot be read produces a warning naming its line number, and the
// rest of the file still imports. A refused file helps nobody at eleven at
// night with a payout to get out.
func ReadPayoutCSV(r io.Reader) ([]Payout, []string, error) {
	records, err := readRows(r)
	if err != nil {
		return nil, nil, err
	}
	if len(records) == 0 {
		return nil, nil, fmt.Errorf("that file is empty")
	}

	header, start := findHeader(records)
	if header == nil {
		return nil, nil, fmt.Errorf("no row in that file looks like a header with a date and an amount column in it")
	}
	warnings := []string{}
	out := []Payout{}

	for i := start; i < len(records); i++ {
		row := records[i].cells
		line := records[i].line
		if len(out) >= maxPayoutRows {
			warnings = append(warnings, fmt.Sprintf("stopped after %d rows; the rest of the file was not read", maxPayoutRows))
			break
		}
		if blankRow(row) {
			continue
		}

		rawDate := header.get(row, "date")
		rawAmount := header.get(row, "amount")
		if strings.TrimSpace(rawDate) == "" && strings.TrimSpace(rawAmount) == "" {
			continue
		}

		on, err := ParseLooseDate(rawDate)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("row %d: %v", line, err))
			continue
		}
		amount, err := ParseMoney(strings.TrimSuffix(strings.TrimSuffix(strings.ToUpper(strings.TrimSpace(rawAmount)), " DR"), " CR"))
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("row %d: %v", line, err))
			continue
		}
		// A statement shows a debit as a negative number or in its own column.
		// Either way the payout is the size of the movement.
		if amount < 0 {
			amount = -amount
		}
		if amount == 0 {
			warnings = append(warnings, fmt.Sprintf("row %d: the amount is nought, so there is nothing to reconcile", line))
			continue
		}
		if amount > MaxLineAmount {
			warnings = append(warnings, fmt.Sprintf("row %d: %s is larger than any payout this tool will hold", line, amount))
			continue
		}

		rawRef := strings.TrimSpace(header.get(row, "ref"))
		channel, err := ParseChannel(header.get(row, "channel"))
		if err != nil {
			channel = ""
		}
		out = append(out, Payout{
			Row:          line,
			Ref:          NormaliseRef(rawRef),
			RawRef:       rawRef,
			On:           on,
			Amount:       amount,
			Counterparty: strings.TrimSpace(header.get(row, "counterparty")),
			Artisan:      NormaliseCode(header.get(row, "artisan")),
			Channel:      channel,
			Note:         strings.TrimSpace(header.get(row, "note")),
		})
	}

	if len(out) == 0 {
		return nil, warnings, fmt.Errorf("no row in that file carried both a date and an amount this tool could read")
	}
	return out, warnings, nil
}

// rawRow is one record with the line of the file it came from. The line number
// is tracked because encoding/csv skips blank lines, so the index of a record
// is not the line a treasurer will find it on when they open the file to check
// what the tool complained about.
type rawRow struct {
	line  int
	cells []string
}

// readRows reads every record and remembers which line of the file each one
// started on.
func readRows(r io.Reader) ([]rawRow, error) {
	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	reader.LazyQuotes = true

	var out []rawRow
	for {
		cells, err := reader.Read()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("could not read that as a CSV file: %w", err)
		}
		line, _ := reader.FieldPos(0)
		out = append(out, rawRow{line: line, cells: cells})
	}
}

// columns maps the roles the reader needs onto the positions it found them in.
type columns map[string]int

func (c columns) get(row []string, role string) string {
	index, ok := c[role]
	if !ok || index >= len(row) {
		return ""
	}
	return row[index]
}

// findHeader looks for the header row rather than assuming it is the first:
// a bank export routinely opens with the account number, the period and two
// blank lines before the column names.
func findHeader(records []rawRow) (columns, int) {
	for i, row := range records {
		if i > 12 {
			break
		}
		found := classifyHeader(row.cells)
		if _, hasDate := found["date"]; !hasDate {
			continue
		}
		if _, hasAmount := found["amount"]; !hasAmount {
			continue
		}
		return found, i + 1
	}
	return nil, 0
}

func classifyHeader(row []string) columns {
	found := columns{}
	put := func(role string, index int) {
		if _, taken := found[role]; !taken {
			found[role] = index
		}
	}
	for index, cell := range row {
		name := strings.ToLower(strings.TrimSpace(cell))
		if name == "" {
			continue
		}
		switch {
		case contains(name, "utr", "rrn", "reference", "ref no", "ref.", "refno", "transaction id", "txn id", "transactionid", "upi ref"):
			put("ref", index)
		case name == "ref":
			put("ref", index)
		case contains(name, "artisan", "weaver", "maker", "member code", "code"):
			put("artisan", index)
		case contains(name, "date"):
			put("date", index)
		case contains(name, "debit", "withdrawal", "amount", "paid out", "value"):
			put("amount", index)
		case contains(name, "beneficiary", "payee", "counterparty", "narration", "particulars", "remarks", "description", "details", "to account", "upi id", "vpa", "mobile"):
			put("counterparty", index)
		case contains(name, "channel", "mode", "method"):
			put("channel", index)
		case contains(name, "note", "comment"):
			put("note", index)
		}
	}
	return found
}

func contains(haystack string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(haystack, n) {
			return true
		}
	}
	return false
}

func blankRow(row []string) bool {
	for _, cell := range row {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}

// looseFormats are the date layouts bank and wallet exports actually use in
// India and the Philippines. ISO is first because it is unambiguous.
var looseFormats = []string{
	"2006-01-02",
	"02/01/2006",
	"02-01-2006",
	"02/01/06",
	"02-01-06",
	"02-Jan-2006",
	"02 Jan 2006",
	"2006/01/02",
	"01/02/2006",
}

// ParseLooseDate reads a date the way a bank wrote it.
//
// The one real trap is 01/02/2026: in an Indian or Philippine export that is
// the first of February, and the American reading of it is the second of
// January. Day-first layouts are therefore tried before month-first ones, and
// the month-first layout is only reached by a date whose first number is
// greater than twelve — which no day-first layout could have parsed — so a
// genuinely ambiguous date is always read day-first. Anything with a time on
// the end has it cut off: a payout file often carries one, and the day is all
// a register wants.
func ParseLooseDate(raw string) (Date, error) {
	text := strings.TrimSuffix(strings.TrimSpace(raw), ",")
	if text == "" {
		return Date{}, fmt.Errorf("no date in that row")
	}
	// Try the whole string first, so "02 Jan 2026" is read as written; only
	// then drop everything after the first space, which is how a timestamp on
	// the end of a statement date comes off.
	attempts := []string{text}
	if before, _, found := strings.Cut(text, " "); found {
		attempts = append(attempts, before)
	}
	for _, attempt := range attempts {
		for _, layout := range looseFormats {
			t, err := time.ParseInLocation(layout, attempt, time.UTC)
			if err != nil {
				continue
			}
			// Reject a two-digit year Go has read as the nineteen hundreds: a
			// payout file is not from 1998.
			if t.Year() < 1990 || t.Year() > 2200 {
				continue
			}
			return fromTime(t), nil
		}
	}
	return Date{}, fmt.Errorf("%q is not a date this tool can read; use YYYY-MM-DD or DD/MM/YYYY", raw)
}

// ---------- exports ----------

// WriteLedgerCSV writes the whole register, one row per line, in line order.
// This is the backup that is readable without this tool, and the thing to hand
// an auditor.
func WriteLedgerCSV(w io.Writer, r *Register) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{
		"line", "artisan_code", "artisan_name", "kind", "on", "posted_on", "write_up_lag_days",
		"item", "unit", "rate", "quantity", "days", "amount", "signed_amount",
		"channel", "reference", "reference_shape", "corrects_line", "reason", "reversed_by_line", "note",
	}); err != nil {
		return err
	}
	for _, e := range r.Entries {
		artisan, _ := r.Artisan(e.Artisan)
		reversedBy := ""
		if by := r.ReversedBy(e.Seq); by != 0 {
			reversedBy = strconv.Itoa(by)
		}
		corrects := ""
		if e.Corrects != 0 {
			corrects = strconv.Itoa(e.Corrects)
		}
		shape := ""
		if e.Ref != "" {
			shape = ClassifyRef(e.Ref).Code
		}
		if err := out.Write([]string{
			strconv.Itoa(e.Seq), e.Artisan, artisan.Name, string(e.Kind), e.On.String(), e.PostedOn.String(),
			strconv.Itoa(e.WriteUpLag()), e.Item, string(e.Unit), moneyOrBlank(e.Rate), qtyOrBlank(e.Qty),
			intOrBlank(e.Days), e.Amount.String(), e.Signed().String(), string(e.Channel), e.Ref, shape,
			corrects, e.Reason, reversedBy, e.Note,
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// WriteStatementCSV writes one artisan's statement: the lines, then the
// totals, then the checks, as rows a spreadsheet can read.
func WriteStatementCSV(w io.Writer, s Statement) error {
	out := csv.NewWriter(w)
	rows := [][]string{
		{"statement", s.Artisan.Code, s.Artisan.Name},
		{"collective", s.Collective},
		{"currency", string(s.Currency)},
		{"window_from", s.From.String()},
		{"window_to", s.To.String()},
		{"closed_through", s.ClosedThrough.String()},
		{},
		{"line", "on", "kind", "item", "rate", "quantity", "amount", "signed_amount", "running_balance",
			"channel", "reference", "reconciled", "corrects_line", "reversed_by_line", "note"},
	}
	for _, l := range s.Lines {
		e := l.Entry
		reversedBy := ""
		if l.ReversedBy != 0 {
			reversedBy = strconv.Itoa(l.ReversedBy)
		}
		corrects := ""
		if e.Corrects != 0 {
			corrects = strconv.Itoa(e.Corrects)
		}
		reconciled := ""
		if e.Kind == Payment {
			reconciled = l.MatchNote
		}
		rows = append(rows, []string{
			strconv.Itoa(e.Seq), e.On.String(), string(e.Kind), e.Item, moneyOrBlank(e.Rate), qtyOrBlank(e.Qty),
			e.Amount.String(), e.Signed().String(), l.Running.String(), string(e.Channel), e.Ref,
			reconciled, corrects, reversedBy, e.Note,
		})
	}
	rows = append(rows,
		[]string{},
		[]string{"opening_balance", s.Opening.String()},
		[]string{"work_received", s.Totals.Earned.String()},
		[]string{"material_issued", s.Totals.Materials.String()},
		[]string{"advances_paid", s.Totals.Advances.String()},
		[]string{"deductions", s.Totals.Deducted.String()},
		[]string{"payments_sent", s.Totals.Paid.String()},
		[]string{"closing_balance_owed_to_artisan", s.Closing.String()},
		[]string{},
		[]string{"minimum_wage_floor_per_day", s.Wage.DailyRate.String(), s.Wage.Source, CheckTheNotification},
		[]string{"minimum_wage_check", boolWord(s.Wage.Possible, boolWord(s.Wage.Meets, "met", "SHORT"), "not possible"), s.Wage.Why},
		[]string{"minimum_wage_shortfall", s.Wage.Shortfall.String()},
		[]string{"withholding_label", s.Withholding.Label, s.Withholding.Rate, CheckTheNotification},
		[]string{"withholding_indicated", s.Withholding.Amount.String(), s.Withholding.Why},
		[]string{"withholding_actually_deducted", s.Withholding.AlreadyDeducted.String()},
		[]string{"withholding_indicated_tax_year", s.Withholding.YearDue.String(), "since " + s.Withholding.YearStart.String()},
		[]string{"all_deductions_tax_year", s.Withholding.YearDeducted.String(), "since " + s.Withholding.YearStart.String()},
	)
	for _, caveat := range s.Caveats {
		rows = append(rows, []string{"caveat", caveat})
	}
	for _, row := range rows {
		if err := out.Write(row); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// WriteReconciliationCSV writes what matched, what is only suggested and every
// exception, in one sheet, so the whole thing can be worked through on paper.
func WriteReconciliationCSV(w io.Writer, rec Reconciliation) error {
	out := csv.NewWriter(w)
	rows := [][]string{
		{"result", "basis_or_code", "line", "payout_row", "artisan", "reference", "ledger_amount", "payout_amount", "difference", "days_apart", "detail"},
	}
	for _, m := range rec.Matches {
		rows = append(rows, []string{"matched", string(m.Basis), strconv.Itoa(m.Seq), strconv.Itoa(m.Row),
			m.Artisan, m.Ref, m.LedgerAmount.String(), m.PayoutAmount.String(), m.Difference.String(),
			strconv.Itoa(m.DaysApart), m.Basis.Label()})
	}
	for _, m := range rec.Suggested {
		rows = append(rows, []string{"suggested", string(m.Basis), strconv.Itoa(m.Seq), strconv.Itoa(m.Row),
			m.Artisan, m.Ref, m.LedgerAmount.String(), m.PayoutAmount.String(), m.Difference.String(),
			strconv.Itoa(m.DaysApart), m.Note})
	}
	for _, e := range rec.Exceptions {
		rows = append(rows, []string{boolWord(e.Serious, "exception", "note"), e.Code, intOrBlank(e.Seq),
			intOrBlank(e.Row), e.Artisan, e.Ref, "", "", e.Amount.String(), "", e.What})
	}
	rows = append(rows,
		[]string{},
		[]string{"ledger_total", "", "", "", "", "", rec.LedgerTotal.String()},
		[]string{"payout_total", "", "", "", "", "", "", rec.PayoutTotal.String()},
		[]string{"difference", "", "", "", "", "", "", "", rec.Difference.String()},
	)
	for _, row := range rows {
		if err := out.Write(row); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// WritePanelCSV writes one row per artisan: the panel as a sheet.
func WritePanelCSV(w io.Writer, rows []PanelRow) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{"code", "name", "village", "craft", "handle", "on_panel", "lines",
		"work_received", "material_issued", "advances_paid", "deductions", "payments_sent",
		"balance_owed_to_artisan", "last_line", "payments_unreconciled"}); err != nil {
		return err
	}
	for _, r := range rows {
		if err := out.Write([]string{r.Artisan.Code, r.Artisan.Name, r.Artisan.Village, r.Artisan.Craft,
			r.Artisan.Handle, boolWord(r.Artisan.Active, "yes", "no"), strconv.Itoa(r.Lines),
			r.Earned.String(), r.Materials.String(), r.Advances.String(), r.Deducted.String(), r.Paid.String(),
			r.Balance.String(), r.LastLine.String(), strconv.Itoa(r.Unreconciled)}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

func moneyOrBlank(m Money) string {
	if m == 0 {
		return ""
	}
	return m.String()
}

func qtyOrBlank(q Qty) string {
	if q == 0 {
		return ""
	}
	return q.String()
}

func intOrBlank(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func boolWord(b bool, yes, no string) string {
	if b {
		return yes
	}
	return no
}
