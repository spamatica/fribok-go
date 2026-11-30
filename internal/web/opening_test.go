package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestOpeningBalancesPage(t *testing.T) {
	c := newClient(t)
	code, _, h := c.post("/companies", url.Values{"name": {"Föreningen"}, "start": {"2026-01-01"}, "end": {"2026-12-31"},
		"ftyp": {"I"}, "template": {c.templateID("BAS 2026")}, "enable": {"all"}}, nil)
	if code != http.StatusSeeOther {
		t.Fatalf("create: %d", code)
	}
	base := h.Get("Location") + "opening"
	if code, b := c.get(base); code != 200 || !strings.Contains(b, `name="debit"`) || !strings.Contains(b, `<option value="1930">`) {
		t.Fatalf("form: %d", code)
	}
	form := func(rows ...[3]string) url.Values {
		f := url.Values{}
		for _, r := range rows {
			f.Add("account", r[0])
			f.Add("debit", r[1])
			f.Add("credit", r[2])
		}
		return f
	}
	if code, b, _ := c.post(base, form([3]string{"1930", "1 200,00", ""}, [3]string{"2068", "", "1000"}), nil); code != 422 || !strings.Contains(b, "balanserar inte") || !strings.Contains(b, `value="1 200,00"`) {
		t.Errorf("unbalanced: %d", code)
	}
	if code, b, _ := c.post(base, form([3]string{"1930", "5", "5"}), nil); code != 422 || !strings.Contains(b, "antingen debet eller kredit") {
		t.Errorf("both sides: %d", code)
	}
	if code, b, _ := c.post(base, form([3]string{"1930", "1 200,00", ""}, [3]string{"", "", ""}, [3]string{"2068", "", "1200"}), nil); code != http.StatusSeeOther {
		t.Fatalf("save: %d %s", code, b)
	}
	if _, b := c.get(base); !strings.Contains(b, "value=\"1\u00a0200,00\"") || !strings.Contains(b, "Sparat") {
		t.Errorf("saved values not shown")
	}

	// Once the year is locked, the page only lists the balances.
	ys, _ := c.store.Years(context.Background(), 1)
	if err := c.store.LockYear(context.Background(), 1, ys[0].ID, "2026-01-31"); err != nil {
		t.Fatal(err)
	}
	if _, b := c.get(base); strings.Contains(b, `name="debit"`) || !strings.Contains(b, "låst") || !strings.Contains(b, "Summa") {
		t.Errorf("locked year still shows the form")
	}
	if code, _, _ := c.post(base, form([3]string{"1930", "1", ""}, [3]string{"2068", "", "1"}), nil); code != 422 {
		t.Errorf("save on locked year: %d", code)
	}
}
