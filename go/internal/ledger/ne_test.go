package ledger

import (
	"bytes"
	"context"
	"testing"
	"time"

	"fribok/internal/money"
	"fribok/internal/sie"
)

// neBooks is an enskild firma's year on BAS 2026.
func neBooks(t *testing.T) (*Store, int64, FiscalYear) {
	return typedCompany(t, "E", 0,
		[]Line{{Account: "1930", Amount: 5000_00}, {Account: "2018", Amount: -5000_00}},                                     // owner's deposit
		[]Line{{Account: "1930", Amount: 1250_00}, {Account: "3001", Amount: -1000_00}, {Account: "2611", Amount: -250_00}}, // sale, 25 %
		[]Line{{Account: "1930", Amount: 500_00}, {Account: "3105", Amount: -500_00}},                                       // export
		[]Line{{Account: "1930", Amount: 100_00}, {Account: "3980", Amount: -100_00}},                                       // grant
		[]Line{{Account: "5410", Amount: 400_00}, {Account: "2641", Amount: 100_00}, {Account: "1930", Amount: -500_00}},    // purchase
		[]Line{{Account: "1930", Amount: 10_00}, {Account: "8310", Amount: -10_00}},                                         // interest
		[]Line{{Account: "8423", Amount: 5_00}, {Account: "1930", Amount: -5_00}},                                           // tax account interest
		[]Line{{Account: "1220", Amount: 1000_00}, {Account: "1930", Amount: -1000_00}},                                     // equipment
		[]Line{{Account: "7832", Amount: 200_00}, {Account: "1229", Amount: -200_00}},                                       // depreciation
		[]Line{{Account: "2013", Amount: 300_00}, {Account: "1930", Amount: -300_00}},                                       // withdrawal
	)
}

func neKronor(r NEReport) map[string]int64 {
	m := map[string]int64{}
	for _, l := range r.Lines {
		if l.Exact != 0 {
			m[l.Row] = l.Kronor
		}
	}
	return m
}

func wantRows(t *testing.T, label string, r NEReport, want map[string]int64) {
	t.Helper()
	got := neKronor(r)
	if len(got) != len(want) {
		t.Errorf("%s: rows %v, want %v", label, got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %s = %d, want %d", label, k, got[k], v)
		}
	}
}

func TestNEReport(t *testing.T) {
	ctx := context.Background()
	s, cid, fy := neBooks(t)
	r, err := s.NEReport(ctx, cid, fy.ID)
	if err != nil {
		t.Fatal(err)
	}
	if r.Simplified {
		t.Errorf("BAS 2026 should default to an ordinary year-end")
	}
	// The grant (3980, no VAT box) goes to R1 but is flagged; VAT liabilities
	// are other liabilities (B16); the year's result is not booked yet.
	wantRows(t, "ordinary", r, map[string]int64{
		"R1": 1100, "R2": 500, "R4": 10, "R6": 400, "R8": 5, "R10": 200, "R11": 1005,
		"B4": 800, "B9": 5055, "B10": 5705, "B16": 150,
	})
	if r.Result != 1005_00 || r.Unbooked != 1005_00 || r.Assets != r.EquityLiab || len(r.Unmapped) != 0 {
		t.Errorf("result %s, unbooked %s, assets %s, equity and liabilities %s, unmapped %v", r.Result, r.Unbooked, r.Assets, r.EquityLiab, r.Unmapped)
	}
	if len(r.Check) != 1 || r.Check[0].Account != "3980" {
		t.Errorf("check = %+v", r.Check)
	}
	if len(r.Section("Skulder")) != 3 { // B13, B15, B16
		t.Errorf("ordinary year-end shows B14")
	}

	// Simplified year-end: VAT is a tax liability (B14), the grant is
	// VAT-exempt (R2).
	if err := s.SetNESimplified(ctx, cid, true); err != nil {
		t.Fatal(err)
	}
	r, _ = s.NEReport(ctx, cid, fy.ID)
	wantRows(t, "simplified", r, map[string]int64{
		"R1": 1000, "R2": 600, "R4": 10, "R6": 400, "R8": 5, "R10": 200, "R11": 1005,
		"B4": 800, "B9": 5055, "B10": 5705, "B14": 150,
	})
	if len(r.Check) != 0 || len(r.Section("Obeskattade reserver")) != 0 {
		t.Errorf("simplified: check %+v", r.Check)
	}

	// After closing, the result is on 2019 and nothing is unbooked; the
	// figures stay the same.
	if _, err := s.CloseYear(ctx, cid, fy.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	r, _ = s.NEReport(ctx, cid, fy.ID)
	if r.Unbooked != 0 || r.Line("B10").Kronor != 5705 || r.Line("R11").Kronor != 1005 {
		t.Errorf("after closing: unbooked %s, B10 %d, R11 %d", r.Unbooked, r.Line("B10").Kronor, r.Line("R11").Kronor)
	}
}

func TestNEAccountSetting(t *testing.T) {
	ctx := context.Background()
	s, cid, fy := neBooks(t)
	if v, _ := s.AccountNERow(ctx, cid, "3980"); v.Explicit || v.Row != "R1" || !v.Check {
		t.Errorf("3980 = %+v", v)
	}
	if err := s.SetAccountNERow(ctx, cid, "3980", "R2"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAccountNERow(ctx, cid, "8423", "none"); err != nil {
		t.Fatal(err)
	}
	wantInvalid(t, s.SetAccountNERow(ctx, cid, "3980", "R11"), "Okänd rad")
	wantInvalid(t, s.SetAccountNERow(ctx, cid, "3980", "X1"), "Okänd rad")
	if v, _ := s.AccountNERow(ctx, cid, "3980"); !v.Explicit || v.Row != "R2" || v.Default != "R1" || v.Check {
		t.Errorf("3980 after = %+v", v)
	}
	r, _ := s.NEReport(ctx, cid, fy.ID)
	if r.Line("R2").Kronor != 600 || len(r.Unmapped) != 1 || r.Unmapped[0].Account != "8423" || r.Line("R11").Kronor != 1010 || r.Result != 1005_00 {
		t.Errorf("R2 %d, unmapped %+v, R11 %d", r.Line("R2").Kronor, r.Unmapped, r.Line("R11").Kronor)
	}

	// The codes go out as #SRU (3980 as R2's 7401, 1930 as B9's 7280,
	// 8423 without one) and come back on import.
	doc, err := s.Export(ctx, cid)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := sie.Write(&buf, doc, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"#SRU 3980 7401\r\n", "#SRU 1930 7280\r\n", "#SRU 8310 7403\r\n"} {
		if !bytes.Contains(buf.Bytes(), []byte(want)) {
			t.Errorf("export lacks %q", want)
		}
	}
	if bytes.Contains(buf.Bytes(), []byte("#SRU 8423")) {
		t.Errorf("8423 exported with a code")
	}
	doc2, err := sie.Parse(&buf)
	if err != nil {
		t.Fatal(err)
	}
	doc2.CompanyName += " (kopia)" // company names are unique
	cid2, err := s.ImportSIE(ctx, doc2)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := s.AccountNERow(ctx, cid2, "3980"); v.Row != "R2" {
		t.Errorf("imported 3980 = %+v", v)
	}
}

func TestNEDefaults(t *testing.T) {
	ordinary, simplified, k1 := neSettings{}, neSettings{Simplified: true}, neSettings{Simplified: true, ChartK1: true}
	for _, c := range []struct {
		num  string
		set  neSettings
		box  string
		bal  money.Ore
		want string
	}{
		{"1130", ordinary, "", 1, "B3"},
		{"1120", ordinary, "", 1, "B2"},
		{"1291", ordinary, "", 1, "B3"},
		{"1250", ordinary, "", 1, "B4"},
		{"1790", ordinary, "", 1, "B8"},
		{"2080", ordinary, "", -1, ""},
		{"2080", simplified, "", -1, "B10"},
		{"2120", ordinary, "", -1, "B11"},
		{"2440", ordinary, "", -1, "B15"},
		{"2650", ordinary, "", -1, "B16"},
		{"2650", simplified, "", -1, "B14"},
		{"3200", simplified, "", -1, "R1"},
		{"3200", k1, "", -1, "R3"},
		{"3305", ordinary, "40", -1, "R2"},
		{"3740", ordinary, "", -1, "R1"},
		{"7720", ordinary, "", 1, "R9"},
		{"7970", ordinary, "", 1, "R8"},
		{"7970", simplified, "", 1, "R6"},
		{"8330", ordinary, "", -1, "R4"},
		{"8330", ordinary, "", 1, "R8"},
		{"8999", ordinary, "", 1, "R11"},
		{"8910", ordinary, "", 1, "R8"},
		{"2510", ordinary, "", -1, ""},
		{"1930", neSettings{OldChart: true}, "", 1, ""},
	} {
		if got, _ := neDefault(c.num, c.set, c.box, c.bal); got != c.want {
			t.Errorf("neDefault(%s, %+v, %q, %d) = %q, want %q", c.num, c.set, c.box, c.bal, got, c.want)
		}
	}
}
