package ledger

import (
	"fmt"
	"strings"
)

// Every number in this file that is not arithmetic is a default the user can
// change. None of them is a rate quoted from a statute, because this tool does
// not quote rates: a minimum wage and a withholding rate both vary by state,
// by trade, by year and by the kind of payee, and anything hardcoded here
// would be wrong somewhere on the day it shipped.

const (
	// DefaultWriteUpDays is how far back a line may be dated. A collective
	// writes its register up weekly or monthly; a month gives room for that
	// without leaving the book open to a line being slipped in behind a
	// quarter that has already been reported. The treasurer can change it.
	DefaultWriteUpDays = 31
	// MaxWriteUpDays is the largest write-up window the tool will accept. A
	// register that can be dated a year back is not a contemporaneous record
	// of anything.
	MaxWriteUpDays = 185
	// DefaultMatchWindowDays is how many days apart a payout row and a payment
	// line may be and still be offered as the same transfer. A UPI credit
	// lands the same day; a PESONet batch can take one banking day, and a
	// weekend pushes it to three.
	DefaultMatchWindowDays = 3
	// MaxMatchWindowDays caps that window: beyond a fortnight, "same amount,
	// similar date" is not evidence of anything.
	MaxMatchWindowDays = 14
	// MaxDailyWage is the largest daily minimum wage the tool will accept —
	// ten lakh minor units, a hundred thousand rupees or pesos a day. Nothing
	// real is near it; the cap is there to catch a figure typed in minor units
	// by mistake, and to keep rate x days inside an int64.
	MaxDailyWage Money = 1_000_000_00
	// MaxLineAmount is the largest amount one line or one payout row may
	// carry: a thousand crore in minor units. No wage line is near it, and
	// capping it is what lets the register sum millions of lines into an int64
	// without ever having to think about it again.
	MaxLineAmount Money = 1_000_000_000_000
)

// CheckTheNotification is the label every rate in this tool that comes from
// outside it carries, in the interface, in the exports and in the README. It
// is not decoration. A minimum wage is set by a state government notification
// by skill and area, revised with dearness allowance, and a
// withholding rate is set by the Finance Act of the year — the figures move,
// and a tool that prints one without this sentence is inviting somebody to
// rely on it.
const CheckTheNotification = "check the current notification"

// Withholding is tax or statutory deduction withheld at source, entirely as
// the user configures it.
//
// The tool ships it switched off with a rate of nought. It computes what the
// user's own figures produce and it says, every time it does, where those
// figures came from — which is the user. It asserts no rate and no
// threshold of its own.
type Withholding struct {
	// Active switches the whole calculation on. Off by default: most
	// collectives paying piece rates to home workers withhold nothing, and a
	// tool that volunteers a deduction from a wage has done harm.
	Active bool `json:"active"`
	// Label is the user's own description, printed on the statement — "TDS u/s
	// 393(1), Table Sl. No. 6(i)", "withholding per BIR", whatever their
	// accountant told them.
	Label string `json:"label"`
	// BasisPoints is the rate in hundredths of a per cent: 100 is 1%, 250 is
	// 2.5%. Basis points because the rates in use are quoted in halves and
	// quarters of a per cent and an integer percentage cannot hold them.
	BasisPoints int64 `json:"basisPoints"`
	// PerPaymentThreshold brings in a single payment above it, whatever the
	// year's total. Nought means no such threshold.
	PerPaymentThreshold Money `json:"perPaymentThreshold"`
	// YearThreshold is the figure that, once the artisan's gross for the tax
	// year passes it, brings the whole year's gross into withholding. Nought means
	// no such threshold.
	YearThreshold Money `json:"yearThreshold"`
}

// Validate keeps a typo from producing an absurd deduction: somebody who means
// 2% and types 2 in a basis-points field gets 0.02%, which is harmless, but
// somebody who types 200 in a percentage field would get 200%.
func (w Withholding) Validate() error {
	if w.BasisPoints < 0 || w.BasisPoints > 5000 {
		return fmt.Errorf("a withholding rate of %d basis points is not a rate this tool will apply; basis points are hundredths of a per cent, so 2%% is 200", w.BasisPoints)
	}
	if w.PerPaymentThreshold < 0 || w.YearThreshold < 0 {
		return fmt.Errorf("a threshold cannot be negative")
	}
	if len(w.Label) > 120 {
		return fmt.Errorf("that withholding label is too long for a statement line")
	}
	if w.Active && w.BasisPoints == 0 {
		return fmt.Errorf("withholding is switched on with a rate of nought; set the rate your own adviser gave you, or switch it off")
	}
	return nil
}

// NewTaxActFrom is the day the Income-tax Act 2025 took over from the 1961 Act.
// The earlier of credit or payment decides: up to 31 March 2026 a payment to a
// contractor is under section 194C, from this day under section 393(1), Table
// Sl. No. 6(i). Checked 22 December 2026:
// https://www.incometax.gov.in/iec/foportal/help/all-topics/e-filing-services/tds-compliance
var NewTaxActFrom = Date{Year: 2026, Month: 4, Day: 1}

// The names of the contractor provision in the two Acts, as a statement label.
const (
	ContractorLabel1961 = "TDS u/s 194C"
	ContractorLabel2025 = "TDS u/s 393(1), Table Sl. No. 6(i)"
)

// LabelFor is the label for a statement from one day to another. A user who
// takes the 2025 name still gets the old name on a statement for the old Act's
// period, and both on one that runs across 1 April 2026. Any other label is
// printed as typed.
func (w Withholding) LabelFor(from, to Date) string {
	switch {
	case w.Label != ContractorLabel2025 || !from.Before(NewTaxActFrom):
		return w.Label
	case to.Before(NewTaxActFrom):
		return ContractorLabel1961
	}
	return ContractorLabel1961 + " to 31 March 2026, then " + ContractorLabel2025
}

// LabelNotice says when the saved label names a section that has been replaced.
// The label is the user's, so it is never changed for them. Empty when there is
// nothing to say.
func (w Withholding) LabelNotice(today Date) string {
	if today.Before(NewTaxActFrom) || !strings.Contains(strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(w.Label)), "194C") {
		return ""
	}
	return fmt.Sprintf("Your withholding label, %q, names section 194C of the Income-tax Act, 1961. Since 1 April 2026 the same rule is section 393(1), Table Sl. No. 6(i), of the Income-tax Act, 2025. With the new label, statements go on printing the old one for the days up to 31 March 2026.", w.Label)
}

// TaxYearStart is the first day of the tax year a day falls in: 1 April in
// India, 1 January in the Philippines.
func TaxYearStart(c Currency, on Date) Date {
	if c == PHP {
		return Date{Year: on.Year, Month: 1, Day: 1}
	}
	if on.Month < 4 {
		return Date{Year: on.Year - 1, Month: 4, Day: 1}
	}
	return Date{Year: on.Year, Month: 4, Day: 1}
}

// TaxedBase is how much of one tax year's payments the thresholds bring in.
// Either one is enough. A payment above the per-payment threshold is taxed on
// its own. Once the year's total is above the year threshold every payment of
// the year is taxed, the earlier ones too. With no threshold set, everything is.
// The rule for contractors in India, before and after 1 April 2026: s.194C(5),
// now s.393(1), with a worked example of the catch-up.
// https://taxguru.in/income-tax/section-194c-tds-payment-contractor.html
// https://www.aubsp.com/income-tax-act-2025-section-393
func (w Withholding) TaxedBase(payments []Money) (Money, error) {
	var total, single Money
	var err error
	for _, p := range payments {
		if total, err = AddMoney(total, p); err != nil {
			return 0, err
		}
		if w.PerPaymentThreshold > 0 && p > w.PerPaymentThreshold {
			single += p
		}
	}
	if (w.PerPaymentThreshold == 0 && w.YearThreshold == 0) || (w.YearThreshold > 0 && total > w.YearThreshold) {
		return max(total, 0), nil
	}
	return single, nil
}

func formatBasisPoints(bps int64) string {
	whole, frac := bps/100, bps%100
	if frac == 0 {
		return fmt.Sprintf("%d%%", whole)
	}
	if frac%10 == 0 {
		return fmt.Sprintf("%d.%d%%", whole, frac/10)
	}
	return fmt.Sprintf("%d.%02d%%", whole, frac)
}

// MinimumWage is the daily floor the user types in, and the note they type
// beside it saying which notification it came from.
//
// There is no table of minimum wages in this repository and there will not be
// one. In India a minimum wage is fixed per state, by skill and area, for every
// job since the Code on Wages 2019 came into force on 21 November 2025, and
// revised with the variable dearness allowance twice a year; in the Philippines it is fixed by the Regional Tripartite Wages and
// Productivity Board for each region, with its own rules for workers paid by
// results. A single number cannot be right for two artisans in different
// states, let alone for a year.
type MinimumWage struct {
	// DailyRate is the floor for a full day's work, in minor units. Nought
	// means the user has not set one and the check is not made.
	DailyRate Money `json:"dailyRate"`
	// Source is where they got it: the notification, the wage order, the date
	// on it. Printed beside every comparison the tool makes.
	Source string `json:"source"`
}

// Validate stops an obviously mistyped floor.
func (m MinimumWage) Validate() error {
	if m.DailyRate < 0 {
		return fmt.Errorf("a daily minimum wage cannot be negative")
	}
	// An absurd floor is a typo, and capping it here is also what keeps
	// floor = rate x days inside an int64 in the wage check.
	if m.DailyRate > MaxDailyWage {
		return fmt.Errorf("a daily minimum wage of %s is a mistyped figure", m.DailyRate)
	}
	if len(m.Source) > 240 {
		return fmt.Errorf("that note about the notification is too long")
	}
	return nil
}

// Settings are the register's own parameters, all of them the user's.
type Settings struct {
	// Collective is the name that goes on a statement.
	Collective string   `json:"collective"`
	Currency   Currency `json:"currency"`
	// WriteUpDays is how far back a line may be dated.
	WriteUpDays int `json:"writeUpDays"`
	// MatchWindowDays is how far apart a payout row and a payment line may be
	// and still be offered as the same transfer.
	MatchWindowDays int         `json:"matchWindowDays"`
	Withholding     Withholding `json:"withholding"`
	MinimumWage     MinimumWage `json:"minimumWage"`
}

// DefaultSettings is what a fresh register starts with: the rupee, a month of
// write-up room, a three-day matching window, no withholding and no minimum
// wage, because the last two are not ours to assume.
func DefaultSettings() Settings {
	return Settings{
		Currency:        INR,
		WriteUpDays:     DefaultWriteUpDays,
		MatchWindowDays: DefaultMatchWindowDays,
	}
}

// Validate checks the settings as a set and returns the first thing wrong.
func (s *Settings) Validate() error {
	currency, err := ParseCurrency(string(s.Currency))
	if err != nil {
		return err
	}
	s.Currency = currency
	if s.WriteUpDays < 1 || s.WriteUpDays > MaxWriteUpDays {
		return fmt.Errorf("the write-up window must be between 1 and %d days; a register that can be written up a year late is not a contemporaneous record", MaxWriteUpDays)
	}
	if s.MatchWindowDays < 0 || s.MatchWindowDays > MaxMatchWindowDays {
		return fmt.Errorf("the matching window must be between 0 and %d days", MaxMatchWindowDays)
	}
	if len(s.Collective) > 160 {
		return fmt.Errorf("that collective name is too long for a statement heading")
	}
	if err := s.Withholding.Validate(); err != nil {
		return err
	}
	return s.MinimumWage.Validate()
}

// Normalise fills in anything a hand-edited or older data file left out.
func (s *Settings) Normalise() {
	if s.Currency == "" {
		s.Currency = INR
	}
	if s.WriteUpDays <= 0 || s.WriteUpDays > MaxWriteUpDays {
		s.WriteUpDays = DefaultWriteUpDays
	}
	if s.MatchWindowDays < 0 || s.MatchWindowDays > MaxMatchWindowDays {
		s.MatchWindowDays = DefaultMatchWindowDays
	}
}
