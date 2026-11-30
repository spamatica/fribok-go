package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"fribok/internal/ledger"
)

func TestVATPages(t *testing.T) {
	c := newClient(t)
	ctx := context.Background()
	code, _, h := c.post("/companies", url.Values{"name": {"Moms AB"}, "start": {"2026-01-01"}, "end": {"2026-12-31"},
		"template": {c.templateID("BAS 2026")}, "enable": {"none"}}, nil)
	if code != http.StatusSeeOther || h.Get("Location") != "/c/1/" {
		t.Fatalf("create company: %d %q", code, h.Get("Location"))
	}
	if err := c.store.EnableAccounts(ctx, 1, []string{"1930", "3001", "2611", "5410", "2641"}); err != nil {
		t.Fatal(err)
	}
	ys, _ := c.store.Years(ctx, 1)
	for _, nv := range []ledger.NewVoucher{
		{Series: "V", Date: "2026-02-01", Text: "Försäljning", Lines: []ledger.Line{{Account: "1930", Amount: 12500_00}, {Account: "3001", Amount: -10000_00}, {Account: "2611", Amount: -2500_00}}},
		{Series: "V", Date: "2026-02-02", Text: "Inköp", Lines: []ledger.Line{{Account: "5410", Amount: 400_00}, {Account: "2641", Amount: 100_00}, {Account: "1930", Amount: -500_00}}},
	} {
		if _, err := c.store.AddVoucher(ctx, 1, ys[0].ID, nv); err != nil {
			t.Fatal(err)
		}
	}

	// The whole year by default; the quarter and month links are offered.
	code, b := c.get("/c/1/vat")
	if code != 200 || !strings.Contains(b, "Momsdeklaration 2026-01-01 – 2026-12-31") || !strings.Contains(b, "<strong>Helår</strong>") ||
		!strings.Contains(b, "Kv 1 2026") || !strings.Contains(b, "feb 2026") || !strings.Contains(b, "10\u00a0000") ||
		!strings.Contains(b, "Moms att betala</td><td class=\"n\">2\u00a0400</td>") {
		t.Fatalf("vat page: %d\n%s", code, b)
	}
	// The settlement is previewed, and 2650 and 3740 come from the template.
	if !strings.Contains(b, "Bokför momsavräkning") {
		t.Errorf("no settlement form:\n%s", b)
	}
	if code, b := c.get("/c/1/vat?from=2026-03-01&to=2026-02-01"); code != 422 || !strings.Contains(b, "efter dess slut") {
		t.Errorf("bad period: %d", code)
	}

	q1 := url.Values{"from": {"2026-01-01"}, "to": {"2026-03-31"}, "date": {"2026-03-31"}}
	code, _, h = c.post("/c/1/vat/settle", q1, nil)
	if code != http.StatusSeeOther || !strings.Contains(h.Get("Location"), "notice=") {
		t.Fatalf("settle: %d %q", code, h.Get("Location"))
	}
	_, b = c.get(h.Get("Location"))
	if !strings.Contains(b, "bokfördes som V3") || !strings.Contains(b, "redan bokförd momsavräkning (V3)") || !strings.Contains(b, "2\u00a0400") {
		t.Errorf("after settlement:\n%s", b)
	}
	if code, b, _ := c.post("/c/1/vat/settle", q1, nil); code != 422 || !strings.Contains(b, "redan bokförd") {
		t.Errorf("second settlement: %d", code)
	}

	// The account page sets the box; "none" takes 3001 out of box 05.
	if code, b := c.get("/c/1/accounts/3001"); code != 200 || !strings.Contains(b, "Standard (ruta 05)") {
		t.Errorf("account page: %d\n%s", code, b)
	}
	if code, _, _ := c.post("/c/1/accounts/3001", url.Values{"name": {"Försäljning"}, "type": {"I"}, "vat_box": {"none"}}, nil); code != http.StatusSeeOther {
		t.Fatalf("set box: %d", code)
	}
	if code, b, _ := c.post("/c/1/accounts/3001", url.Values{"name": {"Försäljning"}, "type": {"I"}, "vat_box": {"77"}}, nil); code != 422 || !strings.Contains(b, "Okänd momsruta") {
		t.Errorf("bad box: %d", code)
	}
	if _, b := c.get("/c/1/accounts/3001"); !strings.Contains(b, `<option value="none" selected>`) {
		t.Errorf("box not saved:\n%s", b)
	}
	if _, b := c.get("/c/1/vat"); strings.Contains(b, "10\u00a0000") {
		t.Errorf("3001 still reported")
	}
}
