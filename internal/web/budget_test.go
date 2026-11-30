package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"fribok/internal/ledger"
)

func TestBudgetPage(t *testing.T) {
	c := newClient(t)
	ctx := context.Background()
	code, _, _ := c.post("/companies", url.Values{"name": {"Föreningen"}, "start": {"2026-01-01"}, "end": {"2026-12-31"},
		"ftyp": {"I"}, "template": {c.templateID("BAS 2026")}, "enable": {"all"}}, nil)
	if code != http.StatusSeeOther {
		t.Fatalf("create: %d", code)
	}
	ys, _ := c.store.Years(ctx, 1)
	for _, v := range []ledger.NewVoucher{
		{Series: "A", Date: "2026-02-01", Text: "Avgifter", Lines: []ledger.Line{{Account: "1930", Amount: 900_00}, {Account: "3001", Amount: -900_00}}},
		{Series: "A", Date: "2026-02-02", Text: "Hyra", Lines: []ledger.Line{{Account: "5010", Amount: 300_00}, {Account: "1930", Amount: -300_00}}},
	} {
		if _, err := c.store.AddVoucher(ctx, 1, ys[0].ID, v); err != nil {
			t.Fatal(err)
		}
	}
	if _, b := c.get("/c/1/income"); strings.Contains(b, "<th class=\"n\">Budget</th>") || !strings.Contains(b, "Lägg upp en budget") {
		t.Errorf("income statement without a budget")
	}
	code, b := c.get("/c/1/budget")
	if code != 200 || !strings.Contains(b, `name="account" value="3001"`) || !strings.Contains(b, `name="new_account"`) || strings.Contains(b, "Förslaget") {
		t.Fatalf("budget page: %d", code)
	}

	// Both income and costs are typed as positive amounts.
	form := url.Values{"account": {"3001", "5010"}, "amount": {"1 000", "400"},
		"new_account": {"6110", "", "1930"}, "new_amount": {"50", "", ""}}
	if code, b, _ := c.post("/c/1/budget", form, nil); code != http.StatusSeeOther {
		t.Fatalf("save: %d %s", code, b)
	}
	tot, _ := c.store.BudgetTotals(ctx, ys[0].ID)
	if tot["3001"] != -1000_00 || tot["5010"] != 400_00 || tot["6110"] != 50_00 || len(tot) != 3 {
		t.Errorf("stored %v", tot)
	}
	if _, b := c.get("/c/1/budget"); !strings.Contains(b, `value="1`+" "+`000"`) || !strings.Contains(b, `value="6110"`) {
		t.Errorf("saved budget not shown")
	}

	// Errors keep what was typed.
	form = url.Values{"account": {"3001", "5010", "6110"}, "amount": {"1000", "4x0", "50"}, "new_account": {"1930"}, "new_amount": {"5"}}
	if code, b, _ := c.post("/c/1/budget", form, nil); code != 422 || !strings.Contains(b, "ogiltigt belopp") || !strings.Contains(b, `value="4x0"`) {
		t.Errorf("bad amount: %d", code)
	}
	form.Set("amount", "400")
	form["amount"] = []string{"1000", "400", "50"}
	if code, b, _ := c.post("/c/1/budget", form, nil); code != 422 || !strings.Contains(b, "balanskonto") || !strings.Contains(b, `name="new_account" value="1930"`) {
		t.Errorf("balance account: %d", code)
	}

	// The income statement gets the budget columns: 900 of 1 000 is 90 %.
	_, b = c.get("/c/1/income")
	for _, want := range []string{"<th class=\"n\">Budget</th>", "<td class=\"n\">90 %</td>", "<td class=\"n\">-100,00</td>", "Kontorsmateriel"} {
		if !strings.Contains(b, want) {
			t.Errorf("income statement lacks %q", want)
		}
	}

	// After closing, next year's form suggests this year's figures.
	if _, err := c.store.CloseYear(ctx, 1, ys[0].ID, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, b := c.get("/c/1/budget"); !strings.Contains(b, "Förslaget") || !strings.Contains(b, `name="amount" value="900"`) || !strings.Contains(b, "Föregående år") {
		t.Errorf("next year's suggestion missing")
	}
}
