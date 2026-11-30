package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"fribok/internal/ledger"
)

func TestCompanyTypeAndClosing(t *testing.T) {
	c := newClient(t)
	ctx := context.Background()
	if code, b, _ := c.post("/companies", url.Values{"name": {"X"}, "start": {"2026-01-01"}, "end": {"2026-12-31"}, "ftyp": {"Q"}}, nil); code != 422 || !strings.Contains(b, "Okänd företagsform") {
		t.Fatalf("bad type: %d", code)
	}
	code, _, h := c.post("/companies", url.Values{"name": {"Firma"}, "start": {"2026-01-01"}, "end": {"2026-12-31"},
		"ftyp": {"E"}, "template": {c.templateID("BAS 2026")}, "enable": {"none"}}, nil)
	if code != http.StatusSeeOther || h.Get("Location") != "/c/1/" {
		t.Fatalf("create: %d", code)
	}
	if _, b := c.get("/c/1/"); !strings.Contains(b, "Enskild näringsidkare (enskild firma)") || !strings.Contains(b, `<option value="E" selected>`) {
		t.Errorf("company page:\n%s", b)
	}
	if err := c.store.EnableAccounts(ctx, 1, []string{"1930", "3001", "2013"}); err != nil {
		t.Fatal(err)
	}
	ys, _ := c.store.Years(ctx, 1)
	for _, nv := range []ledger.NewVoucher{
		{Series: "A", Date: "2026-02-01", Text: "Försäljning", Lines: []ledger.Line{{Account: "1930", Amount: 1000_00}, {Account: "3001", Amount: -1000_00}}},
		{Series: "A", Date: "2026-02-02", Text: "Uttag", Lines: []ledger.Line{{Account: "2013", Amount: 200_00}, {Account: "1930", Amount: -200_00}}},
	} {
		if _, err := c.store.AddVoucher(ctx, 1, ys[0].ID, nv); err != nil {
			t.Fatal(err)
		}
	}
	code, b := c.get("/c/1/close?year=" + strconv.FormatInt(ys[0].ID, 10))
	if code != 200 || !strings.Contains(b, `name="result" value="2019"`) || !strings.Contains(b, `name="carry" value="2010"`) ||
		!strings.Contains(b, "Även saldona på 2013") || strings.Contains(b, "Ingen företagsform") {
		t.Errorf("close page: %d\n%s", code, b)
	}

	// Changing the form on the company page changes the proposal.
	if code, _, _ := c.post("/c/1/type", url.Values{"ftyp": {"I"}}, nil); code != http.StatusSeeOther {
		t.Fatalf("set type: %d", code)
	}
	if code, _, _ := c.post("/c/1/type", url.Values{"ftyp": {"Q"}}, nil); code != 422 {
		t.Errorf("bad type accepted: %d", code)
	}
	if _, b := c.get("/c/1/close?year=" + strconv.FormatInt(ys[0].ID, 10)); !strings.Contains(b, `name="result" value="2069"`) || !strings.Contains(b, `name="carry" value="2068"`) {
		t.Errorf("close page as förening:\n%s", b)
	}
	if code, _, _ := c.post("/c/1/type", url.Values{"ftyp": {""}}, nil); code != http.StatusSeeOther {
		t.Fatalf("clear type: %d", code)
	}
	if _, b := c.get("/c/1/close?year=" + strconv.FormatInt(ys[0].ID, 10)); !strings.Contains(b, "Ingen företagsform") {
		t.Errorf("no hint without a type")
	}
}
