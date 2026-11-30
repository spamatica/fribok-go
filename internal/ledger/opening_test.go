package ledger

import (
	"context"
	"testing"
)

func TestOpeningBalances(t *testing.T) {
	ctx := context.Background()
	s, cid, fy := typedCompany(t, "I", 0)
	st, err := s.OpeningBalances(ctx, cid, fy.ID)
	if err != nil || !st.Editable || len(st.Lines) != 0 {
		t.Fatalf("first year: %+v, %v", st, err)
	}

	wantInvalid(t, s.SetOpeningBalances(ctx, cid, fy.ID, []Line{{Account: "1930", Amount: 100_00}, {Account: "2068", Amount: -90_00}}), "balanserar inte")
	wantInvalid(t, s.SetOpeningBalances(ctx, cid, fy.ID, []Line{{Account: "1930", Amount: 100_00}, {Account: "3001", Amount: -100_00}}), "resultatkonto")
	wantInvalid(t, s.SetOpeningBalances(ctx, cid, fy.ID, []Line{{Account: "1930", Amount: 100_00}, {Account: "1930", Amount: -100_00}}), "flera rader")
	wantInvalid(t, s.SetOpeningBalances(ctx, cid, fy.ID, []Line{{Account: "9999", Amount: 100_00}}), "finns inte")
	wantInvalid(t, s.SetOpeningBalances(ctx, cid, fy.ID, []Line{{Amount: 100_00}}), "saknar konto")

	// Bank 1200 and cash 300 against 1500 of equity; empty rows are dropped.
	lines := []Line{{Account: "1930", Amount: 1200_00}, {Account: "1910", Amount: 300_00}, {}, {Account: "2068", Amount: -1500_00}}
	if err := s.SetOpeningBalances(ctx, cid, fy.ID, lines); err != nil {
		t.Fatal(err)
	}
	st, _ = s.OpeningBalances(ctx, cid, fy.ID)
	if len(st.Lines) != 3 || st.Lines[0].Account != "1910" || st.Lines[0].Name == "" || st.Lines[2].Amount != -1500_00 {
		t.Errorf("stored: %+v", st.Lines)
	}
	// The balances show in the trial balance and carry into the closing.
	if _, err := s.AddVoucher(ctx, cid, fy.ID, NewVoucher{Series: "A", Date: "2026-02-01", Text: "Medlemsavgift",
		Lines: []Line{{Account: "1930", Amount: 200_00}, {Account: "3001", Amount: -200_00}}}); err != nil {
		t.Fatal(err)
	}
	rows, _ := s.TrialBalance(ctx, cid, fy.ID)
	for _, r := range rows {
		if r.Account == "1930" && (r.Opening != 1200_00 || r.Closing != 1400_00) {
			t.Errorf("1930 in trial balance: %+v", r)
		}
	}
	// Saving again replaces the set.
	if err := s.SetOpeningBalances(ctx, cid, fy.ID, []Line{{Account: "1930", Amount: 1000_00}, {Account: "2068", Amount: -1000_00}}); err != nil {
		t.Fatal(err)
	}
	if st, _ = s.OpeningBalances(ctx, cid, fy.ID); len(st.Lines) != 2 {
		t.Errorf("after replacing: %+v", st.Lines)
	}

	plan, err := s.CloseYear(ctx, cid, fy.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := openingMap(plan); got["1930"] != 1200_00 || got["2068"] != -1200_00 {
		t.Errorf("next year's opening: %v", got)
	}
	// The closed year is locked, and the next year's balances come from the
	// closing.
	st, _ = s.OpeningBalances(ctx, cid, fy.ID)
	if st.Editable {
		t.Errorf("closed year still editable")
	}
	ys, _ := s.Years(ctx, cid)
	st, _ = s.OpeningBalances(ctx, cid, ys[0].ID)
	if st.Editable || len(st.Lines) != 2 {
		t.Errorf("next year: %+v", st)
	}
	wantInvalid(t, s.SetOpeningBalances(ctx, cid, ys[0].ID, nil), "föregående räkenskapsår")
}
