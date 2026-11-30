package ledger

import (
	"bytes"
	"context"
	"testing"
	"time"

	"fribok/internal/money"
	"fribok/internal/sie"
)

func TestBudget(t *testing.T) {
	ctx := context.Background()
	s, cid, fy := typedCompany(t, "I", 0,
		[]Line{{Account: "1930", Amount: 900_00}, {Account: "3001", Amount: -900_00}},
		[]Line{{Account: "5410", Amount: 250_00}, {Account: "1930", Amount: -250_00}})

	plan, err := s.Budget(ctx, cid, fy.ID)
	if err != nil || plan.HasBudget || plan.HasPrev || plan.Months != 12 || len(plan.Rows) != 2 {
		t.Fatalf("empty budget: %+v, %v", plan, err)
	}
	wantInvalid(t, s.SetBudget(ctx, cid, fy.ID, map[string]money.Ore{"1930": 1}), "balanskonto")
	wantInvalid(t, s.SetBudget(ctx, cid, fy.ID, map[string]money.Ore{"9999": 1}), "finns inte")

	// Income 1000 (stored as credit), costs 100 and 6010 öre that do not
	// divide by twelve.
	if err := s.SetBudget(ctx, cid, fy.ID, map[string]money.Ore{"3001": -1000_00, "5410": 100_00, "6110": 60_10}); err != nil {
		t.Fatal(err)
	}
	tot, _ := s.BudgetTotals(ctx, fy.ID)
	if len(tot) != 3 || tot["3001"] != -1000_00 || tot["6110"] != 60_10 {
		t.Errorf("totals %v", tot)
	}
	var first, last int64
	s.db.QueryRow(`SELECT amount FROM budget WHERE fiscal_year_id=? AND account='6110' AND period='202601'`, fy.ID).Scan(&first)
	s.db.QueryRow(`SELECT amount FROM budget WHERE fiscal_year_id=? AND account='6110' AND period='202612'`, fy.ID).Scan(&last)
	if first != 500 || last != 6010-11*500 {
		t.Errorf("6110 spread: first %d, last %d", first, last)
	}
	plan, _ = s.Budget(ctx, cid, fy.ID)
	if !plan.HasBudget || len(plan.Rows) != 3 || plan.Rows[0].Account != "3001" || plan.Rows[0].Actual != -900_00 || plan.Rows[2].Budget != 60_10 {
		t.Errorf("plan rows %+v", plan.Rows)
	}

	// A changed month survives saving the same yearly amount; a changed
	// amount is spread again, and a left out account loses its budget.
	s.db.Exec(`UPDATE budget SET amount = amount - 100 WHERE fiscal_year_id=? AND account='5410' AND period='202601'`, fy.ID)
	s.db.Exec(`UPDATE budget SET amount = amount + 100 WHERE fiscal_year_id=? AND account='5410' AND period='202602'`, fy.ID)
	if err := s.SetBudget(ctx, cid, fy.ID, map[string]money.Ore{"3001": -1200_00, "5410": 100_00}); err != nil {
		t.Fatal(err)
	}
	var jan int64
	s.db.QueryRow(`SELECT amount FROM budget WHERE fiscal_year_id=? AND account='5410' AND period='202601'`, fy.ID).Scan(&jan)
	tot, _ = s.BudgetTotals(ctx, fy.ID)
	if jan != 833-100 || len(tot) != 2 || tot["3001"] != -1200_00 {
		t.Errorf("after second save: jan %d, totals %v", jan, tot)
	}

	// The budget goes out as #PBUDGET per month and comes back on import.
	doc, err := s.Export(ctx, cid)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := sie.Write(&buf, doc, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(buf.Bytes(), []byte("#PBUDGET 0 202601 3001 {} -100.00\r\n")) {
		t.Errorf("export lacks the January budget for 3001")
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
	ys, _ := s.Years(ctx, cid2)
	if tot2, _ := s.BudgetTotals(ctx, ys[0].ID); tot2["3001"] != -1200_00 || tot2["5410"] != 100_00 {
		t.Errorf("imported budget %v", tot2)
	}

	// The next year sees this one as its previous year.
	if _, err := s.CloseYear(ctx, cid, fy.ID, "", ""); err != nil {
		t.Fatal(err)
	}
	ys, _ = s.Years(ctx, cid)
	plan, _ = s.Budget(ctx, cid, ys[0].ID)
	if !plan.HasPrev || plan.Prev.ID != fy.ID || plan.HasBudget || len(plan.Rows) != 2 || plan.Rows[0].Prev != -900_00 {
		t.Errorf("next year: %+v", plan)
	}
}
