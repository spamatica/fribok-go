package ledger

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"time"

	"fribok/internal/money"
)

// BudgetRow is one result account's budget for a year, with the actual
// figures of the year and the year before. Amounts are debit positive, as
// stored; BudgetSign turns them into the figures people expect.
type BudgetRow struct {
	Account, Name, Type  string
	Budget, Actual, Prev money.Ore
}

// BudgetPlan is a year's budget.
type BudgetPlan struct {
	Rows      []BudgetRow // accounts with a budget or an actual amount in either year
	HasBudget bool        // the year has a budget at all
	Prev      FiscalYear  // the year before, if HasPrev
	HasPrev   bool
	Months    int // the months the year's budget is spread over
}

// BudgetSign is 1 for cost accounts and -1 for income accounts: multiplied
// with a stored amount it gives income and costs as positive figures.
func BudgetSign(accountType string) money.Ore {
	if accountType == "I" {
		return -1
	}
	return 1
}

// budgetMonths lists the months (YYYYMM) of a fiscal year.
func budgetMonths(fy FiscalYear) ([]string, error) {
	start, err := time.Parse("2006-01-02", fy.Start)
	if err != nil {
		return nil, err
	}
	end, err := time.Parse("2006-01-02", fy.End)
	if err != nil {
		return nil, err
	}
	var out []string
	for m := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC); !m.After(end); m = m.AddDate(0, 1, 0) {
		out = append(out, m.Format("200601"))
	}
	return out, nil
}

// previousYear is the company's year that ends before fy starts, if any.
func previousYear(ctx context.Context, q dbtx, companyID int64, fy FiscalYear) (FiscalYear, bool, error) {
	var p FiscalYear
	err := q.QueryRowContext(ctx, `
SELECT id, idx, start_date, end_date, locked_until FROM fiscal_year
 WHERE company_id=? AND end_date < ? ORDER BY end_date DESC LIMIT 1`, companyID, fy.Start).
		Scan(&p.ID, &p.Index, &p.Start, &p.End, &p.LockedUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return p, false, nil
	}
	return p, err == nil, err
}

// BudgetTotals returns each account's budget for the whole year.
func (s *Store) BudgetTotals(ctx context.Context, yearID int64) (map[string]money.Ore, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT account, SUM(amount) FROM budget WHERE fiscal_year_id=? GROUP BY account HAVING SUM(amount) <> 0`, yearID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]money.Ore{}
	for rows.Next() {
		var a string
		var v int64
		if err := rows.Scan(&a, &v); err != nil {
			return nil, err
		}
		out[a] = money.Ore(v)
	}
	return out, rows.Err()
}

// Budget returns the year's budget next to the actual figures.
func (s *Store) Budget(ctx context.Context, companyID, yearID int64) (BudgetPlan, error) {
	var plan BudgetPlan
	fy, err := fiscalYear(ctx, s.db, companyID, yearID)
	if err != nil {
		return plan, err
	}
	months, err := budgetMonths(fy)
	if err != nil {
		return plan, err
	}
	plan.Months = len(months)
	bud, err := s.BudgetTotals(ctx, yearID)
	if err != nil {
		return plan, err
	}
	plan.HasBudget = len(bud) > 0
	actual := map[string]money.Ore{}
	cur, err := trialBalance(ctx, s.db, companyID, yearID)
	if err != nil {
		return plan, err
	}
	for _, r := range cur {
		actual[r.Account] = r.Closing
	}
	prev := map[string]money.Ore{}
	if plan.Prev, plan.HasPrev, err = previousYear(ctx, s.db, companyID, fy); err != nil {
		return plan, err
	}
	if plan.HasPrev {
		rows, err := trialBalance(ctx, s.db, companyID, plan.Prev.ID)
		if err != nil {
			return plan, err
		}
		for _, r := range rows {
			prev[r.Account] = r.Closing
		}
	}
	accts, err := s.Accounts(ctx, companyID)
	if err != nil {
		return plan, err
	}
	for _, a := range accts {
		if a.Type != "K" && a.Type != "I" || a.Number == "8999" {
			continue
		}
		r := BudgetRow{Account: a.Number, Name: a.Name, Type: a.Type, Budget: bud[a.Number], Actual: actual[a.Number], Prev: prev[a.Number]}
		if r.Budget != 0 || r.Actual != 0 || r.Prev != 0 {
			plan.Rows = append(plan.Rows, r)
		}
	}
	return plan, nil
}

// SetBudget replaces the year's budget with the given yearly amounts per
// account (debit positive). Each amount is spread evenly over the months of
// the year, with the remaining öre in the last month. An account whose
// amount is unchanged keeps its monthly figures (an imported distribution,
// say); accounts left out or set to zero lose their budget.
func (s *Store) SetBudget(ctx context.Context, companyID, yearID int64, totals map[string]money.Ore) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	fy, err := fiscalYear(ctx, tx, companyID, yearID)
	if err != nil {
		return err
	}
	months, err := budgetMonths(fy)
	if err != nil {
		return err
	}
	accts := make([]string, 0, len(totals))
	for a := range totals {
		accts = append(accts, a)
	}
	sort.Strings(accts)
	for _, a := range accts {
		if totals[a] == 0 {
			continue // nothing to check: a zero removes the account's budget
		}
		var typ string
		err := tx.QueryRowContext(ctx, `SELECT type FROM account WHERE company_id=? AND number=?`, companyID, a).Scan(&typ)
		if errors.Is(err, sql.ErrNoRows) {
			return invalid("Kontot %s finns inte i kontoplanen (aktivera det under Kontoplan)", a)
		}
		if err != nil {
			return err
		}
		if typ != "K" && typ != "I" {
			return invalid("Kontot %s är ett balanskonto; budget görs på intäkts- och kostnadskonton", a)
		}
	}
	old := map[string]money.Ore{}
	rows, err := tx.QueryContext(ctx, `SELECT account, SUM(amount) FROM budget WHERE fiscal_year_id=? GROUP BY account`, yearID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var a string
		var v int64
		if err := rows.Scan(&a, &v); err != nil {
			rows.Close()
			return err
		}
		old[a] = money.Ore(v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for a := range old {
		if totals[a] == 0 {
			if _, err := tx.ExecContext(ctx, `DELETE FROM budget WHERE fiscal_year_id=? AND account=?`, yearID, a); err != nil {
				return err
			}
		}
	}
	n := money.Ore(len(months))
	for _, a := range accts {
		total := totals[a]
		if total == 0 {
			continue
		}
		if o, ok := old[a]; ok && o == total {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM budget WHERE fiscal_year_id=? AND account=?`, yearID, a); err != nil {
			return err
		}
		per := total / n
		for i, m := range months {
			v := per
			if i == len(months)-1 {
				v = total - per*(n-1)
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO budget (fiscal_year_id, account, period, amount) VALUES (?,?,?,?)`,
				yearID, a, m, int64(v)); err != nil {
				return fmt.Errorf("budget %s %s: %w", a, m, err)
			}
		}
	}
	return tx.Commit()
}
