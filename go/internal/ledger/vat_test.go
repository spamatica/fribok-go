package ledger

import (
	"context"
	"testing"

	"fribok/internal/money"
)

func TestDefaultVATBox(t *testing.T) {
	for _, c := range []struct{ num, code, kp, want string }{
		{"2611", "", "EUBAS97", "10"},
		{"2641", "", "", "48"},
		{"2648", "", "EUBAS97", ""}, // vilande ingående moms
		{"3001", "", "EUBAS97", "05"},
		{"4535", "", "EUBAS97", "21"},
		{"3000", "", "EUBAS97", ""}, // group account
		{"2611", "", "BAS96", ""},   // other numbering
		{"1234", "U2", "BAS96", "11"},
		{"3010", "mp1", "EUBAS97", "05"},
		{"2650", "R2", "EUBAS97", ""},
	} {
		if got := DefaultVATBox(c.num, c.code, c.kp); got != c.want {
			t.Errorf("DefaultVATBox(%s, %q, %s) = %q, want %q", c.num, c.code, c.kp, got, c.want)
		}
	}
}

// vatCompany is a company on BAS 2026 with the usual VAT accounts enabled.
func vatCompany(t *testing.T) (*Store, int64, FiscalYear) {
	t.Helper()
	ctx := context.Background()
	s := mustOpen(t)
	ts, _ := s.Templates(ctx)
	cid, err := s.CreateCompany(ctx, "Moms AB", "", "2026-01-01", "2026-12-31", ts[0].ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.EnableAccounts(ctx, cid, []string{"1930", "3001", "3002", "3305", "2611", "2621", "2641", "2614", "2645", "4535", "5410", "2650", "1630"}); err != nil {
		t.Fatal(err)
	}
	ys, _ := s.Years(ctx, cid)
	return s, cid, ys[0]
}

func book(t *testing.T, s *Store, cid int64, fy FiscalYear, date, text string, lines ...Line) Voucher {
	t.Helper()
	v, err := s.AddVoucher(context.Background(), cid, fy.ID, NewVoucher{Series: "V", Date: date, Text: text, Lines: lines})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func boxes(r VATReport) map[string]int64 {
	m := map[string]int64{}
	for _, b := range r.Boxes {
		if b.Exact != 0 {
			m[b.Code] = b.Kronor
		}
	}
	return m
}

func TestVATReportAndSettlement(t *testing.T) {
	ctx := context.Background()
	s, cid, fy := vatCompany(t)
	// Sales 25 % and 12 %, an export of services, a purchase with 25 % input
	// VAT, and a service bought from another EU country (reverse charge).
	book(t, s, cid, fy, "2026-01-10", "Försäljning", Line{Account: "1930", Amount: 1250_50}, Line{Account: "3001", Amount: -1000_40}, Line{Account: "2611", Amount: -250_10})
	book(t, s, cid, fy, "2026-02-10", "Försäljning mat", Line{Account: "1930", Amount: 112_00}, Line{Account: "3002", Amount: -100_00}, Line{Account: "2621", Amount: -12_00})
	book(t, s, cid, fy, "2026-02-11", "Konsulttjänst USA", Line{Account: "1930", Amount: 500_00}, Line{Account: "3305", Amount: -500_00})
	book(t, s, cid, fy, "2026-02-20", "Förbrukning", Line{Account: "5410", Amount: 400_00}, Line{Account: "2641", Amount: 100_00}, Line{Account: "1930", Amount: -500_00})
	book(t, s, cid, fy, "2026-03-05", "Tjänst från Tyskland", Line{Account: "4535", Amount: 200_00}, Line{Account: "1930", Amount: -200_00},
		Line{Account: "2645", Amount: 50_00}, Line{Account: "2614", Amount: -50_00})
	// Outside the quarter: not counted.
	book(t, s, cid, fy, "2026-04-01", "April", Line{Account: "1930", Amount: 125_00}, Line{Account: "3001", Amount: -100_00}, Line{Account: "2611", Amount: -25_00})

	r, err := s.VATReport(ctx, cid, fy.ID, "2026-01-01", "2026-03-31")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{"05": 1100, "10": 250, "11": 12, "21": 200, "30": 50, "40": 500, "48": 150}
	got := boxes(r)
	if len(got) != len(want) {
		t.Errorf("boxes = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("box %s = %d, want %d", k, got[k], v)
		}
	}
	// 250 + 12 + 50 - 150 kronor; the 0.10 öre of box 10 is dropped.
	if r.Box49 != 162 {
		t.Errorf("box 49 = %d", r.Box49)
	}
	if r.SettleErr != "" {
		t.Fatalf("settle error: %s", r.SettleErr)
	}

	v, err := s.BookVATSettlement(ctx, cid, fy.ID, "2026-01-01", "2026-03-31", "2026-03-31")
	if err != nil {
		t.Fatal(err)
	}
	lines := map[string]money.Ore{}
	for _, l := range v.Lines {
		lines[l.Account] = l.Amount
	}
	wantLines := map[string]money.Ore{"2611": 250_10, "2621": 12_00, "2614": 50_00, "2641": -100_00, "2645": -50_00, "2650": -162_00, "3740": -10}
	if len(lines) != len(wantLines) {
		t.Errorf("settlement lines = %v", lines)
	}
	for k, w := range wantLines {
		if lines[k] != w {
			t.Errorf("settlement %s = %d, want %d", k, lines[k], w)
		}
	}

	// The settlement is left out of the report, which stays the same, and
	// the period cannot be settled twice.
	r2, err := s.VATReport(ctx, cid, fy.ID, "2026-01-01", "2026-03-31")
	if err != nil {
		t.Fatal(err)
	}
	if r2.Box49 != 162 || len(r2.Excluded) != 1 || r2.Excluded[0].ID != v.ID || len(r2.Settled) != 1 {
		t.Errorf("after settlement: box 49 %d, excluded %+v, settled %+v", r2.Box49, r2.Excluded, r2.Settled)
	}
	_, err = s.BookVATSettlement(ctx, cid, fy.ID, "2026-03-01", "2026-03-31", "2026-03-31")
	wantInvalid(t, err, "redan bokförd")

	// After correcting the settlement, the period can be settled again, and
	// neither the settlement nor its correction counts.
	if _, err := s.CorrectVoucher(ctx, cid, v.ID, "2026-04-02", "fel datum"); err != nil {
		t.Fatal(err)
	}
	r3, _ := s.VATReport(ctx, cid, fy.ID, "2026-01-01", "2026-06-30")
	if r3.Box49 != 162+25 || len(r3.Excluded) != 2 || r3.SettleErr != "" {
		t.Errorf("after correction: box 49 %d, excluded %+v, err %q", r3.Box49, r3.Excluded, r3.SettleErr)
	}
	_, err = s.BookVATSettlement(ctx, cid, fy.ID, "2026-01-01", "2026-06-30", "2026-06-15")
	wantInvalid(t, err, "före periodens slut")
	v2, err := s.BookVATSettlement(ctx, cid, fy.ID, "2026-01-01", "2026-06-30", "2026-07-12")
	if err != nil {
		t.Fatal(err)
	}
	// Deleting the latest voucher, the settlement, frees the period again.
	if _, err := s.DeleteLastVoucher(ctx, cid, v2.ID, "fel period"); err != nil {
		t.Fatal(err)
	}
	if r4, _ := s.VATReport(ctx, cid, fy.ID, "2026-01-01", "2026-06-30"); r4.SettleErr != "" || len(r4.Settled) != 0 {
		t.Errorf("after deleting the settlement: %q %+v", r4.SettleErr, r4.Settled)
	}
}

// A settlement booked by hand or imported (only VAT accounts against 2650)
// is recognised and left out; paying the VAT is not a settlement.
func TestVATReportRecognisesManualSettlement(t *testing.T) {
	ctx := context.Background()
	s, cid, fy := vatCompany(t)
	book(t, s, cid, fy, "2026-01-10", "Försäljning", Line{Account: "1930", Amount: 125_00}, Line{Account: "3001", Amount: -100_00}, Line{Account: "2611", Amount: -25_00})
	book(t, s, cid, fy, "2026-01-31", "Momsavräkning", Line{Account: "2611", Amount: 25_00}, Line{Account: "2650", Amount: -25_00})
	book(t, s, cid, fy, "2026-01-31", "Betalning", Line{Account: "2650", Amount: 25_00}, Line{Account: "1630", Amount: -25_00})
	r, err := s.VATReport(ctx, cid, fy.ID, "2026-01-01", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	if r.Box49 != 25 || len(r.Excluded) != 1 || r.Excluded[0].Text != "Momsavräkning" {
		t.Errorf("box 49 %d, excluded %+v", r.Box49, r.Excluded)
	}
}

func TestAccountVATBoxSetting(t *testing.T) {
	ctx := context.Background()
	s, cid, fy := vatCompany(t)
	if v, _ := s.AccountVATBox(ctx, cid, "3305"); v.Explicit || v.Box != "40" || v.Default != "40" {
		t.Errorf("3305 = %+v", v)
	}
	// 3305 is moved to box 39, 5410 gets no box (it has none anyway), 3001 none.
	if err := s.SetAccountVATBox(ctx, cid, "3305", "39"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAccountVATBox(ctx, cid, "3001", "none"); err != nil {
		t.Fatal(err)
	}
	wantInvalid(t, s.SetAccountVATBox(ctx, cid, "3001", "99"), "Okänd momsruta")
	wantInvalid(t, s.SetAccountVATBox(ctx, cid, "9999", "05"), "finns inte")
	if v, _ := s.AccountVATBox(ctx, cid, "3001"); !v.Explicit || v.Box != "" || v.Default != "05" {
		t.Errorf("3001 = %+v", v)
	}
	book(t, s, cid, fy, "2026-01-10", "Försäljning", Line{Account: "1930", Amount: 625_00}, Line{Account: "3001", Amount: -100_00}, Line{Account: "2611", Amount: -25_00}, Line{Account: "3305", Amount: -500_00})
	r, _ := s.VATReport(ctx, cid, fy.ID, "2026-01-01", "2026-12-31")
	if got := boxes(r); len(got) != 2 || got["39"] != 500 || got["10"] != 25 {
		t.Errorf("boxes = %v", got)
	}
	if err := s.SetAccountVATBox(ctx, cid, "3001", "default"); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.AccountVATBox(ctx, cid, "3001"); v.Explicit || v.Box != "05" {
		t.Errorf("3001 back to default = %+v", v)
	}
}

func TestVATReportValidation(t *testing.T) {
	ctx := context.Background()
	s, cid, fy := vatCompany(t)
	_, err := s.VATReport(ctx, cid, fy.ID, "2026-03-01", "2026-02-01")
	wantInvalid(t, err, "efter")
	_, err = s.VATReport(ctx, cid, fy.ID, "2025-12-01", "2026-01-31")
	wantInvalid(t, err, "utanför")
	r, err := s.VATReport(ctx, cid, fy.ID, "2026-01-01", "2026-01-31")
	if err != nil || r.SettleErr == "" || r.Box49 != 0 {
		t.Errorf("empty period: %+v %v", r, err)
	}
	_, err = s.BookVATSettlement(ctx, cid, fy.ID, "2026-01-01", "2026-01-31", "2026-01-31")
	wantInvalid(t, err, "ingen moms")
}
