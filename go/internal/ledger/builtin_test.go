package ledger

import (
	"context"
	"io/fs"
	"path/filepath"
	"testing"
)

func TestEveryChartFileIsBuiltin(t *testing.T) {
	files, _ := fs.Glob(chartFS, "charts/*.tsv")
	listed := map[string]bool{}
	for _, f := range builtinCharts {
		listed[f] = true
	}
	for _, f := range files {
		if !listed[filepath.Base(f)] {
			t.Errorf("%s is not in builtinCharts", f)
		}
	}
	if len(files) != len(builtinCharts) {
		t.Errorf("%d chart files, %d listed", len(files), len(builtinCharts))
	}
}

func TestBuiltinTemplates(t *testing.T) {
	ctx := context.Background()
	s := mustOpen(t)
	ts, err := s.Templates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(ts) != len(builtinCharts) {
		t.Fatalf("%d templates, want %d", len(ts), len(builtinCharts))
	}
	want := map[string]struct {
		kp       string
		accounts int
	}{
		"BAS 2026":            {"EUBAS97", 1282},
		"BAS 2018 K1":         {"EUBAS97", 151},
		"BAS 2018 K1 Mini":    {"EUBAS97", 39},
		"BAS96(07)-AB & EF":   {"BAS96", 363},
		"Bas2006(07)-AB & EF": {"EUBAS97", 772},
	}
	for _, ti := range ts {
		if !ti.Builtin {
			t.Errorf("%s not marked built-in", ti.Name)
		}
		if w, ok := want[ti.Name]; ok && (ti.KPType != w.kp || ti.Accounts != w.accounts) {
			t.Errorf("%s: %s with %d accounts, want %s with %d", ti.Name, ti.KPType, ti.Accounts, w.kp, w.accounts)
		}
	}
	if ts[0].Name != "BAS 2026" {
		t.Errorf("first template %q, want the current BAS", ts[0].Name)
	}
	wantInvalid(t, s.DeleteTemplate(ctx, ts[0].ID), "Inbyggda")

	// Types follow the account class; VAT and SRU codes come along where the chart has them.
	var typ, vat, sru string
	if err := s.db.QueryRowContext(ctx, `
SELECT a.type, a.vat_code, a.sru FROM template_account a JOIN chart_template t ON t.id = a.template_id
 WHERE t.name = 'Bas2006(07)-AB & EF' AND a.number = '2611'`).Scan(&typ, &vat, &sru); err != nil {
		t.Fatal(err)
	}
	if typ != "S" || vat != "U1" || sru != "307" {
		t.Errorf("2611 = %s %q %q", typ, vat, sru)
	}
}

func TestBuiltinTemplatesSeededOnce(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "f.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	first, _ := s.Templates(ctx)
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	again, _ := s.Templates(ctx)
	if len(again) != len(first) || again[0].ID != first[0].ID {
		t.Errorf("reopening changed the templates: %d -> %d", len(first), len(again))
	}
}

// A company started from BAS 2026 can book and close its year with the
// template's own accounts.
func TestCompanyFromBAS2026(t *testing.T) {
	ctx := context.Background()
	s := mustOpen(t)
	ts, _ := s.Templates(ctx)
	cid, err := s.CreateCompany(ctx, "Ny AB", "559000-0000", "2026-01-01", "2026-12-31", ts[0].ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := s.Company(ctx, cid); c.KPType != "EUBAS97" || c.TemplateName != "BAS 2026" {
		t.Errorf("company = %+v", c)
	}
	if err := s.EnableAccounts(ctx, cid, []string{"1930", "3001", "2611"}); err != nil {
		t.Fatal(err)
	}
	ys, _ := s.Years(ctx, cid)
	if _, err := s.AddVoucher(ctx, cid, ys[0].ID, NewVoucher{Series: "V", Date: "2026-03-01", Text: "Försäljning", Lines: []Line{
		{Account: "1930", Amount: 125_00}, {Account: "3001", Amount: -100_00}, {Account: "2611", Amount: -25_00}}}); err != nil {
		t.Fatal(err)
	}
	plan, err := s.CloseYear(ctx, cid, ys[0].ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if plan.ResultAccount != "2099" || plan.Result != 100_00 {
		t.Errorf("plan = %+v", plan)
	}
}
