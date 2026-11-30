package ledger

import (
	"bytes"
	"context"
	"testing"
	"time"

	"fribok/internal/money"
	"fribok/internal/sie"
)

// typedCompany creates a company of the given form on the n:th built-in
// chart (0 is BAS 2026) and books a year with income, a cost and, for an
// enskild firma, the owner's withdrawals and deposits.
func typedCompany(t *testing.T, ftyp string, chart int, lines ...[]Line) (*Store, int64, FiscalYear) {
	t.Helper()
	ctx := context.Background()
	s := mustOpen(t)
	ts, _ := s.Templates(ctx)
	cid, err := s.CreateCompany(ctx, "Test", "", "2026-01-01", "2026-12-31", ts[chart].ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetCompanyType(ctx, cid, ftyp); err != nil {
		t.Fatal(err)
	}
	ys, _ := s.Years(ctx, cid)
	for i, l := range lines {
		if _, err := s.AddVoucher(ctx, cid, ys[0].ID, NewVoucher{Series: "A", Date: "2026-03-01", Text: "v" + string(rune('1'+i)), Lines: l}); err != nil {
			t.Fatal(err)
		}
	}
	return s, cid, ys[0]
}

func openingMap(p ClosePlan) map[string]money.Ore {
	m := map[string]money.Ore{}
	for _, o := range p.Opening {
		m[o.Account] = o.Amount
	}
	return m
}

func TestCloseByCompanyType(t *testing.T) {
	ctx := context.Background()
	// Income 1000, cost 400: a profit of 600.
	sale := []Line{{Account: "1930", Amount: 1000_00}, {Account: "3001", Amount: -1000_00}}
	cost := []Line{{Account: "5410", Amount: 400_00}, {Account: "1930", Amount: -400_00}}
	// The owner takes out 150 and puts in 50.
	out := []Line{{Account: "2013", Amount: 150_00}, {Account: "1930", Amount: -150_00}}
	in := []Line{{Account: "1930", Amount: 50_00}, {Account: "2018", Amount: -50_00}}

	for _, c := range []struct {
		ftyp, result, carry string
		lines               [][]Line
		want                map[string]money.Ore
		merged              int
	}{
		{"AB", "2099", "2098", [][]Line{sale, cost}, map[string]money.Ore{"1930": 600_00, "2098": -600_00}, 0},
		{"EK", "2099", "2098", [][]Line{sale, cost}, map[string]money.Ore{"1930": 600_00, "2098": -600_00}, 0},
		{"I", "2069", "2068", [][]Line{sale, cost}, map[string]money.Ore{"1930": 600_00, "2068": -600_00}, 0},
		{"S", "2069", "2068", [][]Line{sale, cost}, map[string]money.Ore{"1930": 600_00, "2068": -600_00}, 0},
		// 600 profit - 150 out + 50 in = 500 on 2010.
		{"E", "2019", "2010", [][]Line{sale, cost, out, in}, map[string]money.Ore{"1930": 500_00, "2010": -500_00}, 2},
		{"", "2099", "2098", [][]Line{sale, cost}, map[string]money.Ore{"1930": 600_00, "2098": -600_00}, 0},
	} {
		s, cid, fy := typedCompany(t, c.ftyp, 0, c.lines...)
		r, cr, err := s.DefaultCloseAccounts(ctx, cid)
		if err != nil || r != c.result || cr != c.carry {
			t.Errorf("%q: defaults %s, %s, %v; want %s, %s", c.ftyp, r, cr, err, c.result, c.carry)
			continue
		}
		plan, err := s.CloseYear(ctx, cid, fy.ID, "", "")
		if err != nil {
			t.Errorf("%q: %v", c.ftyp, err)
			continue
		}
		got := openingMap(plan)
		if len(got) != len(c.want) || len(plan.Merged) != c.merged {
			t.Errorf("%q: opening %v, merged %v", c.ftyp, got, plan.Merged)
		}
		for k, v := range c.want {
			if got[k] != v {
				t.Errorf("%q: opening %s = %s, want %s", c.ftyp, k, got[k], v)
			}
		}
	}

	// Handelsbolag: the result is divided by hand, so nothing is proposed.
	s, cid, _ := typedCompany(t, "HB", 0)
	if r, cr, err := s.DefaultCloseAccounts(ctx, cid); err != nil || r != "" || cr != "" {
		t.Errorf("HB defaults %q %q %v", r, cr, err)
	}
}

// K1 Mini has only 2010, which then takes the result directly; BAS96 uses
// 2919 and 2910, with the withdrawals on 2911.
func TestCloseEnskildOldCharts(t *testing.T) {
	ctx := context.Background()
	sale := []Line{{Account: "1920", Amount: 1000_00}, {Account: "3000", Amount: -1000_00}}
	s, cid, fy := typedCompany(t, "E", 2, sale)
	plan, err := s.CloseYear(ctx, cid, fy.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if plan.ResultAccount != "2010" || plan.CarryAccount != "2010" || openingMap(plan)["2010"] != -1000_00 {
		t.Errorf("K1 Mini: %+v", plan)
	}

	s, cid, fy = typedCompany(t, "E", 8,
		[]Line{{Account: "1050", Amount: 1000_00}, {Account: "3041", Amount: -1000_00}},
		[]Line{{Account: "2911", Amount: 300_00}, {Account: "1050", Amount: -300_00}})
	plan, err = s.CloseYear(ctx, cid, fy.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := openingMap(plan); plan.ResultAccount != "2919" || plan.CarryAccount != "2910" || got["2910"] != -700_00 || got["2911"] != 0 {
		t.Errorf("BAS96: %s → %s, %v", plan.ResultAccount, plan.CarryAccount, got)
	}
}

func TestCompanyTypeSettingAndSIE(t *testing.T) {
	ctx := context.Background()
	s, cid, _ := typedCompany(t, "I", 0)
	wantInvalid(t, s.SetCompanyType(ctx, cid, "XYZ"), "Okänd företagsform")
	if c, _ := s.Company(ctx, cid); c.Type != "I" {
		t.Errorf("type = %q", c.Type)
	}
	// The type goes out as #FTYP and comes back on import.
	doc, err := s.Export(ctx, cid)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := sie.Write(&buf, doc, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(buf.Bytes(), []byte("#FTYP I\r\n")) {
		t.Errorf("no #FTYP in export")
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
	if c, _ := s.Company(ctx, cid2); c.Type != "I" {
		t.Errorf("imported type = %q", c.Type)
	}
}
