package ledger

import (
	"encoding/json"
	"testing"
)

func TestParseDate(t *testing.T) {
	d, err := ParseDate("2026-03-25")
	if err != nil {
		t.Fatal(err)
	}
	if d.String() != "2026-03-25" {
		t.Fatalf("round trip gave %s", d)
	}
	if empty, err := ParseDate("  "); err != nil || !empty.Zero() {
		t.Fatalf("an empty date was not read as unset: %v, %v", empty, err)
	}
	// Go's own parser normalises an impossible day into the next month, which
	// for a wage register would mean a line silently moving.
	for _, raw := range []string{"2026-02-30", "2027-02-29", "25/03/2026", "2026-13-01", "today"} {
		if got, err := ParseDate(raw); err == nil {
			t.Errorf("ParseDate(%q) = %s, want an error", raw, got)
		}
	}
	if got, err := ParseDate("2028-02-29"); err != nil || got.String() != "2028-02-29" {
		t.Fatalf("a real leap day was refused: %v, %v", got, err)
	}
}

func TestDaysBetweenCrossesALeapFebruaryExactly(t *testing.T) {
	cases := []struct {
		from, to string
		want     int
	}{
		{"2026-03-25", "2026-03-25", 0},
		{"2026-03-25", "2026-03-26", 1},
		{"2026-03-26", "2026-03-25", -1},
		{"2028-02-28", "2028-03-01", 2},
		{"2027-02-28", "2027-03-01", 1},
		{"2026-01-01", "2027-01-01", 365},
	}
	for _, c := range cases {
		got := DaysBetween(MustParseDate(c.from), MustParseDate(c.to))
		if got != c.want {
			t.Errorf("DaysBetween(%s, %s) = %d, want %d", c.from, c.to, got, c.want)
		}
	}
	if got := DaysBetween(Date{}, MustParseDate("2026-03-25")); got != 0 {
		t.Errorf("DaysBetween from an unset date = %d, want 0", got)
	}
}

func TestAddDays(t *testing.T) {
	if got := AddDays(MustParseDate("2028-02-28"), 2); got.String() != "2028-03-01" {
		t.Fatalf("AddDays across a leap February gave %s", got)
	}
	if got := AddDays(Date{}, 5); !got.Zero() {
		t.Fatalf("AddDays on an unset date gave %s", got)
	}
}

func TestWithinIsClosedAtBothEndsAndOpenWhereUnset(t *testing.T) {
	day := MustParseDate("2026-03-25")
	from, to := MustParseDate("2026-03-01"), MustParseDate("2026-03-31")
	if !day.Within(from, to) {
		t.Fatal("a day inside the window was reported outside it")
	}
	if !day.Within(day, day) {
		t.Fatal("the window must include both its own ends")
	}
	if !day.Within(Date{}, Date{}) {
		t.Fatal("an unset window must be open at both ends")
	}
	if day.Within(MustParseDate("2026-04-01"), Date{}) {
		t.Fatal("a day before an open-ended window was reported inside it")
	}
	if (Date{}).Within(from, to) {
		t.Fatal("an unset day was reported inside a window")
	}
}

func TestDateJSONUsesTheISOStringAndSurvivesTheOldObjectForm(t *testing.T) {
	raw, err := json.Marshal(MustParseDate("2026-03-25"))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `"2026-03-25"` {
		t.Fatalf("marshalled to %s", raw)
	}
	if raw, err = json.Marshal(Date{}); err != nil || string(raw) != `""` {
		t.Fatalf("an unset date marshalled to %s (%v); a date input will not accept 0000-00-00", raw, err)
	}

	var back Date
	if err := json.Unmarshal([]byte(`{"year":2026,"month":3,"day":25}`), &back); err != nil {
		t.Fatal(err)
	}
	if back.String() != "2026-03-25" {
		t.Fatalf("an older data file's date read as %s", back)
	}
	if err := json.Unmarshal([]byte(`"2026-02-30"`), &back); err == nil {
		t.Fatal("an impossible date in a data file was accepted")
	}
}
