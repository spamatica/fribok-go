package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"fribok/internal/ledger"
)

func TestNEPage(t *testing.T) {
	c := newClient(t)
	ctx := context.Background()
	code, _, _ := c.post("/companies", url.Values{"name": {"Firma"}, "start": {"2026-01-01"}, "end": {"2026-12-31"},
		"ftyp": {"E"}, "template": {c.templateID("BAS 2026")}, "enable": {"none"}}, nil)
	if code != http.StatusSeeOther {
		t.Fatalf("create: %d", code)
	}
	if err := c.store.EnableAccounts(ctx, 1, []string{"1930", "3001", "2611", "3980", "2018"}); err != nil {
		t.Fatal(err)
	}
	ys, _ := c.store.Years(ctx, 1)
	for _, nv := range []ledger.NewVoucher{
		{Series: "A", Date: "2026-01-02", Text: "Insättning", Lines: []ledger.Line{{Account: "1930", Amount: 2000_00}, {Account: "2018", Amount: -2000_00}}},
		{Series: "A", Date: "2026-02-01", Text: "Försäljning", Lines: []ledger.Line{{Account: "1930", Amount: 1250_00}, {Account: "3001", Amount: -1000_00}, {Account: "2611", Amount: -250_00}}},
		{Series: "A", Date: "2026-03-01", Text: "Bidrag", Lines: []ledger.Line{{Account: "1930", Amount: 300_00}, {Account: "3980", Amount: -300_00}}},
	} {
		if _, err := c.store.AddVoucher(ctx, 1, ys[0].ID, nv); err != nil {
			t.Fatal(err)
		}
	}
	if _, b := c.get("/c/1/"); !strings.Contains(b, `href="/c/1/ne"`) {
		t.Errorf("no NE link for an enskild firma")
	}
	code, b := c.get("/c/1/ne")
	if code != 200 || !strings.Contains(b, "<h1>NE-bilaga</h1>") || !strings.Contains(b, "<td>R1</td><td>Försäljning och utfört arbete samt övriga momspliktiga intäkter</td><td class=\"muted\">7400</td><td class=\"n\">1 300</td>") ||
		!strings.Contains(b, "Kontrollera kopplingen") || !strings.Contains(b, "<td>B9</td>") || !strings.Contains(b, "3 550") || strings.Contains(b, "Underskrift") {
		t.Fatalf("NE page: %d\n%s", code, b)
	}

	// Simplified year-end: titled and signed as year-end accounts; the grant is VAT-exempt.
	if code, _, _ := c.post("/c/1/ne/simplified", url.Values{"simplified": {"1"}}, nil); code != http.StatusSeeOther {
		t.Fatalf("toggle: %d", code)
	}
	_, b = c.get("/c/1/ne")
	if !strings.Contains(b, "Förenklat årsbokslut och NE-bilaga") || !strings.Contains(b, "Underskrift") || strings.Contains(b, "Kontrollera kopplingen") ||
		!strings.Contains(b, "<td>B14</td>") {
		t.Errorf("simplified page:\n%s", b)
	}

	// The account page sets the row.
	if _, b := c.get("/c/1/accounts/3980"); !strings.Contains(b, "Standard (R2)") {
		t.Errorf("account page:\n%s", b)
	}
	if code, b, _ := c.post("/c/1/accounts/3980", url.Values{"name": {"Bidrag"}, "type": {"I"}, "ne_row": {"Q7"}}, nil); code != 422 || !strings.Contains(b, "Okänd rad") {
		t.Errorf("bad row: %d", code)
	}
	if code, _, _ := c.post("/c/1/accounts/3980", url.Values{"name": {"Bidrag"}, "type": {"I"}, "ne_row": {"R1"}}, nil); code != http.StatusSeeOther {
		t.Fatalf("set row: %d", code)
	}
	if _, b := c.get("/c/1/accounts/3980"); !strings.Contains(b, `<option value="R1" selected>`) {
		t.Errorf("row not saved")
	}

	// Not shown for other company forms.
	if code, _, _ := c.post("/c/1/type", url.Values{"ftyp": {"AB"}}, nil); code != http.StatusSeeOther {
		t.Fatal("set type")
	}
	if _, b := c.get("/c/1/accounts/3980"); strings.Contains(b, "NE-bilagan") {
		t.Errorf("NE row shown for an aktiebolag")
	}
}
