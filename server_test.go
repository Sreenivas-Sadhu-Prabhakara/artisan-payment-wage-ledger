package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/artisan-payment-wage-ledger/internal/ledger"
)

func testServer(t *testing.T) *Server {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "register.json"))
	if err != nil {
		t.Fatal(err)
	}
	var ui fs.FS = fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!DOCTYPE html>")}}
	return NewServer(store, ui)
}

func call(t *testing.T, s *Server, method, path, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)

	payload := map[string]any{}
	if strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("%s %s returned unreadable JSON: %v\n%s", method, path, err, rec.Body.String())
		}
	}
	return rec, payload
}

func mustCall(t *testing.T, s *Server, method, path, body string) map[string]any {
	t.Helper()
	rec, payload := call(t, s, method, path, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s %s returned %d: %s", method, path, rec.Code, rec.Body.String())
	}
	return payload
}

// seed walks the whole flow a treasurer would: put an artisan on the panel,
// issue yarn, hand over an advance, take in two lots, and send the balance.
func seed(t *testing.T, s *Server) {
	t.Helper()
	mustCall(t, s, "PUT", "/api/artisan",
		`{"code":"LX-04","name":"Lakshmi","village":"Pedana","handle":"lakshmi@upi","active":true}`)
	today := ledger.Today().String()
	mustCall(t, s, "POST", "/api/entry",
		`{"artisan":"LX-04","kind":"material","on":"`+today+`","amount":"1250.00","note":"cotton yarn, 3 kg"}`)
	mustCall(t, s, "POST", "/api/entry",
		`{"artisan":"LX-04","kind":"advance","on":"`+today+`","amount":"2000.00","note":"before the festival"}`)
	mustCall(t, s, "POST", "/api/entry",
		`{"artisan":"LX-04","kind":"piece","on":"`+today+`","item":"cotton saree","unit":"piece","rate":"1800.00","qty":"2","days":9}`)
	mustCall(t, s, "POST", "/api/entry",
		`{"artisan":"LX-04","kind":"piece","on":"`+today+`","item":"cotton running metre","unit":"metre","rate":"45.50","qty":"12.25","days":2}`)
}

func TestStateStartsEmptyAndCarriesTheVocabulary(t *testing.T) {
	s := testServer(t)
	state := mustCall(t, s, "GET", "/api/state", "")

	if state["entries"].(float64) != 0 {
		t.Fatalf("a fresh register reports %v lines", state["entries"])
	}
	for _, key := range []string{"kinds", "units", "channels", "currencies", "limits", "payouts", "notice"} {
		if _, ok := state[key]; !ok {
			t.Errorf("the state does not carry %q", key)
		}
	}
	if state["notice"] != ledger.CheckTheNotification {
		t.Fatalf("the notice reads %q", state["notice"])
	}
	if state["symbol"] != "₹" {
		t.Fatalf("the default currency symbol is %q", state["symbol"])
	}
}

func TestEntryAmountsAreParsedFromTextNotFromAFloat(t *testing.T) {
	s := testServer(t)
	seed(t, s)

	state := mustCall(t, s, "GET", "/api/state", "")
	panel := state["panel"].([]any)
	if len(panel) != 1 {
		t.Fatalf("%d artisans on the panel", len(panel))
	}
	row := panel[0].(map[string]any)
	// 3,600.00 + 557.38 earned, less 1,250.00 of yarn and a 2,000.00 advance.
	if row["earned"].(float64) != 415738 {
		t.Fatalf("earned is %v, want 415738 whole paise", row["earned"])
	}
	if row["balance"].(float64) != 90738 {
		t.Fatalf("the balance is %v, want 90738 whole paise", row["balance"])
	}
}

func TestStatementOverTheAPI(t *testing.T) {
	s := testServer(t)
	seed(t, s)

	statement := mustCall(t, s, "GET", "/api/statement?artisan=LX-04", "")
	if statement["closing"].(float64) != 90738 {
		t.Fatalf("closing balance is %v", statement["closing"])
	}
	if len(statement["lines"].([]any)) != 4 {
		t.Fatalf("the statement has %d lines", len(statement["lines"].([]any)))
	}
	// The wage check is not possible until the treasurer sets a floor, and it
	// says so rather than guessing one.
	wage := statement["wage"].(map[string]any)
	if wage["possible"].(bool) {
		t.Fatal("a wage check was made with no floor set")
	}

	rec, _ := call(t, s, "GET", "/api/statement", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("a statement with no artisan returned %d", rec.Code)
	}
	rec, _ = call(t, s, "GET", "/api/statement?artisan=ZZ-99", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("a statement for an unknown artisan returned %d", rec.Code)
	}
}

func TestSettingsRoundTripAndTheWageCheckThatFollows(t *testing.T) {
	s := testServer(t)
	seed(t, s)

	state := mustCall(t, s, "PUT", "/api/settings", `{
		"collective":"Kalamkari Makers' Collective","currency":"INR","writeUpDays":31,"matchWindowDays":3,
		"withholdingActive":true,"withholdingLabel":"TDS u/s 194C","withholdingRate":"1",
		"withholdingPerPayment":"0","withholdingYearThreshold":"0",
		"minimumWageDaily":"400.00","minimumWageSource":"state notification — check the current notification"}`)

	settings := state["settings"].(map[string]any)
	// A percentage is typed and held as basis points, so 1% is 100 and 2.5%
	// would be 250.
	if settings["withholding"].(map[string]any)["basisPoints"].(float64) != 100 {
		t.Fatalf("the rate was stored as %v basis points", settings["withholding"].(map[string]any)["basisPoints"])
	}
	if settings["minimumWage"].(map[string]any)["dailyRate"].(float64) != 40000 {
		t.Fatalf("the daily floor was stored as %v", settings["minimumWage"].(map[string]any)["dailyRate"])
	}

	if state["labelNotice"].(string) == "" || state["newLabel"].(string) != ledger.ContractorLabel2025 {
		t.Fatalf("a label naming section 194C raised no notice: %v", state["labelNotice"])
	}

	statement := mustCall(t, s, "GET", "/api/statement?artisan=LX-04", "")
	wage := statement["wage"].(map[string]any)
	if !wage["possible"].(bool) {
		t.Fatalf("the wage check is still not possible: %v", wage["why"])
	}
	if wage["meets"].(bool) {
		t.Fatal("₹377.94 a day was reported as meeting a ₹400.00 floor")
	}
	if wage["shortfall"].(float64) != 24262 {
		t.Fatalf("the shortfall is %v, want 24262", wage["shortfall"])
	}
}

func TestSettingsRejectsAnAbsurdRate(t *testing.T) {
	s := testServer(t)
	rec, payload := call(t, s, "PUT", "/api/settings", `{
		"collective":"","currency":"INR","writeUpDays":31,"matchWindowDays":3,
		"withholdingActive":true,"withholdingLabel":"TDS","withholdingRate":"90",
		"withholdingPerPayment":"0","withholdingYearThreshold":"0",
		"minimumWageDaily":"0","minimumWageSource":""}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("a 90%% withholding rate returned %d", rec.Code)
	}
	if payload["error"] == nil {
		t.Fatal("no error message was returned")
	}
}

func TestImportPayoutsAndReconcileEndToEnd(t *testing.T) {
	s := testServer(t)
	seed(t, s)
	today := ledger.Today().String()
	mustCall(t, s, "POST", "/api/entry",
		`{"artisan":"LX-04","kind":"payment","on":"`+today+`","amount":"907.38","channel":"upi","ref":"4123 5678 9012"}`)

	file := "Txn Date,Narration,UTR,Debit\n" + today + ",UPI/lakshmi@upi/payout,412356789012,907.38\n"
	imported := mustCall(t, s, "POST", "/api/payouts.csv?name=march.csv", file)
	if imported["rows"].(float64) != 1 {
		t.Fatalf("%v rows imported", imported["rows"])
	}
	rec := imported["reconciliation"].(map[string]any)
	if len(rec["matches"].([]any)) != 1 {
		t.Fatalf("%d matches: %v", len(rec["matches"].([]any)), rec)
	}
	if len(rec["exceptions"].([]any)) != 0 {
		t.Fatalf("a clean reconciliation produced exceptions: %v", rec["exceptions"])
	}

	// The statement now says the payment has been seen in the bank.
	statement := mustCall(t, s, "GET", "/api/statement?artisan=LX-04", "")
	lines := statement["lines"].([]any)
	last := lines[len(lines)-1].(map[string]any)
	if !last["matched"].(bool) {
		t.Fatalf("the payment is not marked as matched: %v", last)
	}

	// And forgetting the file puts it back to unreconciled, because the payout
	// file is never stored.
	mustCall(t, s, "DELETE", "/api/payouts", "")
	statement = mustCall(t, s, "GET", "/api/statement?artisan=LX-04", "")
	lines = statement["lines"].([]any)
	last = lines[len(lines)-1].(map[string]any)
	if last["matched"].(bool) {
		t.Fatal("the payment is still matched after the payout file was forgotten")
	}
}

func TestImportPayoutsRefusesAFileItCannotRead(t *testing.T) {
	s := testServer(t)
	rec, payload := call(t, s, "POST", "/api/payouts.csv", "nothing,useful\n1,2\n")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("an unreadable payout file returned %d", rec.Code)
	}
	if payload["error"] == nil {
		t.Fatal("no error message was returned")
	}
}

func TestReverseOverTheAPIAppendsAndChangesNothing(t *testing.T) {
	s := testServer(t)
	seed(t, s)

	reversal := mustCall(t, s, "POST", "/api/reverse", `{"seq":4,"reason":"measured before shrinking"}`)
	if reversal["corrects"].(float64) != 4 {
		t.Fatalf("the reversal points at line %v", reversal["corrects"])
	}
	if reversal["amount"].(float64) != -55738 {
		t.Fatalf("the reversal is %v, want -55738", reversal["amount"])
	}

	state := mustCall(t, s, "GET", "/api/state", "")
	if state["entries"].(float64) != 5 {
		t.Fatalf("the register holds %v lines, want 5 — nothing is removed", state["entries"])
	}

	rec, _ := call(t, s, "POST", "/api/reverse", `{"seq":4,"reason":"again"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("reversing the same line twice returned %d", rec.Code)
	}
	rec, _ = call(t, s, "POST", "/api/reverse", `{"seq":1,"reason":"   "}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("a reversal with no reason returned %d", rec.Code)
	}
}

func TestEntryErrorsComeBackAsReadableMessages(t *testing.T) {
	s := testServer(t)
	seed(t, s)
	today := ledger.Today().String()

	cases := []struct {
		name string
		body string
	}{
		{"an amount with three decimal places", `{"artisan":"LX-04","kind":"advance","on":"` + today + `","amount":"10.005"}`},
		{"a quantity with four decimal places", `{"artisan":"LX-04","kind":"piece","on":"` + today + `","item":"saree","unit":"piece","rate":"100","qty":"1.0001"}`},
		{"a payout with no reference", `{"artisan":"LX-04","kind":"payment","on":"` + today + `","amount":"100","channel":"gcash"}`},
		{"an unexplained deduction", `{"artisan":"LX-04","kind":"deduction","on":"` + today + `","amount":"100"}`},
		{"an artisan not on the panel", `{"artisan":"ZZ-99","kind":"advance","on":"` + today + `","amount":"100"}`},
		{"a kind that does not exist", `{"artisan":"LX-04","kind":"bribe","on":"` + today + `","amount":"100"}`},
		{"a field the interface does not send", `{"artisan":"LX-04","kind":"advance","on":"` + today + `","amount":"100","seq":9}`},
	}
	for _, c := range cases {
		rec, payload := call(t, s, "POST", "/api/entry", c.body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s returned %d", c.name, rec.Code)
			continue
		}
		if message, _ := payload["error"].(string); strings.TrimSpace(message) == "" {
			t.Errorf("%s returned no message", c.name)
		}
	}
}

func TestExportsAreCSVWithTheRightFilename(t *testing.T) {
	s := testServer(t)
	seed(t, s)

	for path, want := range map[string]string{
		"/api/ledger.csv":                  "artisan-ledger.csv",
		"/api/panel.csv":                   "artisan-panel.csv",
		"/api/statement.csv?artisan=LX-04": "statement-LX-04.csv",
		"/api/reconciliation.csv":          "reconciliation.csv",
	} {
		req := httptest.NewRequest("GET", path, nil)
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("%s returned %d", path, rec.Code)
			continue
		}
		if !strings.Contains(rec.Header().Get("Content-Type"), "text/csv") {
			t.Errorf("%s returned %q", path, rec.Header().Get("Content-Type"))
		}
		if !strings.Contains(rec.Header().Get("Content-Disposition"), want) {
			t.Errorf("%s is offered as %q, want %q", path, rec.Header().Get("Content-Disposition"), want)
		}
	}
}

func TestClassifyRefSaysItIsOnlyAShape(t *testing.T) {
	s := testServer(t)
	payload := mustCall(t, s, "GET", "/api/classify-ref?ref=4123+5678+9012", "")
	if payload["ref"] != "412356789012" {
		t.Fatalf("the reference normalised to %v", payload["ref"])
	}
	shape := payload["shape"].(map[string]any)
	if shape["code"] != "rrn12" {
		t.Fatalf("the shape reads %v", shape["code"])
	}
	if !strings.Contains(payload["disclaimer"].(string), "no network call") {
		t.Fatalf("the disclaimer does not say the tool cannot verify anything: %v", payload["disclaimer"])
	}
}

func TestEveryResponseCarriesTheHeadersThatKeepItLocal(t *testing.T) {
	s := testServer(t)
	rec, _ := call(t, s, "GET", "/api/state", "")
	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "no-referrer",
		"Cache-Control":          "no-store",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s is %q, want %q", header, got, want)
		}
	}
}

func TestTheInterfaceIsServedFromTheBinary(t *testing.T) {
	s := testServer(t)
	req := httptest.NewRequest("GET", "/", nil)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<!DOCTYPE html>") {
		t.Fatalf("the interface was not served: %d %s", rec.Code, rec.Body.String())
	}
}
