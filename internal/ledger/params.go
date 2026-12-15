package ledger

import "fmt"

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
// for a scheduled employment, revised with dearness allowance, and a
// withholding rate is set by the Finance Act of the year — the figures move,
// and a tool that prints one without this sentence is inviting somebody to
// rely on it.
const CheckTheNotification = "check the current notification"

// Withholding is tax or statutory deduction withheld at source, entirely as
// the user configures it.
//
// The tool ships it switched off with a rate of nought. It computes what the
// user's own figures produce and it says, every time it does, where those
// figures came from — which is the user. It asserts no rate, no threshold and
// no section number of its own.
type Withholding struct {
	// Active switches the whole calculation on. Off by default: most
	// collectives paying piece rates to home workers withhold nothing, and a
	// tool that volunteers a deduction from a wage has done harm.
	Active bool `json:"active"`
	// Label is the user's own description, printed on the statement — "TDS u/s
	// 194C", "withholding per BIR", whatever their accountant told them.
	Label string `json:"label"`
	// BasisPoints is the rate in hundredths of a per cent: 100 is 1%, 250 is
	// 2.5%. Basis points because the rates in use are quoted in halves and
	// quarters of a per cent and an integer percentage cannot hold them.
	BasisPoints int64 `json:"basisPoints"`
	// PerPaymentThreshold is the single-payment figure below which nothing is
	// withheld. Nought means no such threshold.
	PerPaymentThreshold Money `json:"perPaymentThreshold"`
	// YearThreshold is the figure that, once the artisan's gross for the year
	// passes it, brings the whole year's gross into withholding. Nought means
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

// Due works out what the user's own figures say should be withheld from a
// payment of this size, given what the artisan has already been credited this
// year.
//
// It returns the amount and the reason, and the reason always names the user's
// figures rather than any authority's, because they are the user's figures.
func (w Withholding) Due(gross, yearToDateGross Money) (Money, string, error) {
	if !w.Active || w.BasisPoints == 0 || gross <= 0 {
		return 0, "no withholding is configured", nil
	}
	total, err := AddMoney(yearToDateGross, gross)
	if err != nil {
		return 0, "", err
	}
	if w.YearThreshold > 0 && total < w.YearThreshold {
		return 0, fmt.Sprintf("below the year threshold you set (%s credited this year against a threshold of %s)", total, w.YearThreshold), nil
	}
	if w.PerPaymentThreshold > 0 && gross < w.PerPaymentThreshold && (w.YearThreshold == 0 || total < w.YearThreshold) {
		return 0, fmt.Sprintf("below the per-payment threshold you set (%s)", w.PerPaymentThreshold), nil
	}
	amount, err := ApplyRate(gross, w.BasisPoints)
	if err != nil {
		return 0, "", err
	}
	label := w.Label
	if label == "" {
		label = "withholding"
	}
	return amount, fmt.Sprintf("%s at %s on this payment, at the rate you set — %s",
		label, formatBasisPoints(w.BasisPoints), CheckTheNotification), nil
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
// one. In India a minimum wage is fixed per state, per scheduled employment,
// per class of worker, and revised with the variable dearness allowance twice
// a year; in the Philippines it is fixed by the Regional Tripartite Wages and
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
