package ledger

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"fribok/internal/money"
)

// OpeningState is a year's opening balances and whether they can be entered
// by hand.
type OpeningState struct {
	Lines []Opening
	// Editable is set for a company's first year while nothing of it is
	// locked. Later years get their opening balances from the closing.
	Editable bool
	Reason   string // why not, when not Editable
}

// OpeningBalances returns the year's opening balances in account order.
func (s *Store) OpeningBalances(ctx context.Context, companyID, yearID int64) (OpeningState, error) {
	var st OpeningState
	fy, err := fiscalYear(ctx, s.db, companyID, yearID)
	if err != nil {
		return st, err
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT o.account, COALESCE(a.name, ''), o.amount
  FROM opening_balance o LEFT JOIN account a ON a.company_id = ? AND a.number = o.account
 WHERE o.fiscal_year_id = ? ORDER BY o.account`, companyID, yearID)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var o Opening
		if err := rows.Scan(&o.Account, &o.Name, &o.Amount); err != nil {
			return st, err
		}
		st.Lines = append(st.Lines, o)
	}
	if err := rows.Err(); err != nil {
		return st, err
	}
	st.Reason, err = openingReadOnly(ctx, s.db, companyID, fy)
	st.Editable = st.Reason == "" && err == nil
	return st, err
}

// openingReadOnly says why a year's opening balances cannot be entered by
// hand, or returns "" when they can.
func openingReadOnly(ctx context.Context, q dbtx, companyID int64, fy FiscalYear) (string, error) {
	var prev int
	if err := q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM fiscal_year WHERE company_id=? AND end_date < ?`, companyID, fy.Start).Scan(&prev); err != nil {
		return "", err
	}
	if prev > 0 {
		return "Ingående balanser kommer från bokslutet av föregående räkenskapsår.", nil
	}
	if fy.LockedUntil != "" {
		return "Året är låst till och med " + fy.LockedUntil + ", så de ingående balanserna kan inte längre ändras.", nil
	}
	if imp, err := hasImportedSummary(ctx, q, fy.ID); err != nil || imp {
		return "Räkenskapsåret består av importerade slutsaldon.", err
	}
	return "", nil
}

// SetOpeningBalances replaces the opening balances of a company's first
// year, for books that move over from paper or another program. Lines with
// a zero amount are dropped; the rest must be balance sheet accounts, each
// at most once, and sum to zero.
func (s *Store) SetOpeningBalances(ctx context.Context, companyID, yearID int64, lines []Line) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	fy, err := fiscalYear(ctx, tx, companyID, yearID)
	if err != nil {
		return err
	}
	if why, err := openingReadOnly(ctx, tx, companyID, fy); err != nil {
		return err
	} else if why != "" {
		return invalid("%s", why)
	}
	seen := map[string]bool{}
	var sum money.Ore
	var keep []Line
	for _, l := range lines {
		l.Account = strings.TrimSpace(l.Account)
		if l.Account == "" && l.Amount == 0 {
			continue
		}
		if l.Account == "" {
			return invalid("Ett belopp på %s saknar konto", l.Amount.Format())
		}
		var typ string
		err := tx.QueryRowContext(ctx, `SELECT type FROM account WHERE company_id=? AND number=?`, companyID, l.Account).Scan(&typ)
		if errors.Is(err, sql.ErrNoRows) {
			return invalid("Kontot %s finns inte i kontoplanen (aktivera det under Kontoplan)", l.Account)
		}
		if err != nil {
			return err
		}
		if typ != "T" && typ != "S" {
			return invalid("Kontot %s är ett resultatkonto; ingående balans finns bara på balanskonton", l.Account)
		}
		if seen[l.Account] {
			return invalid("Kontot %s står på flera rader", l.Account)
		}
		seen[l.Account] = true
		if l.Amount != 0 {
			sum += l.Amount
			keep = append(keep, l)
		}
	}
	if sum != 0 {
		return invalid("De ingående balanserna balanserar inte: differens %s (debet minus kredit)", sum.Format())
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM opening_balance WHERE fiscal_year_id=?`, yearID); err != nil {
		return err
	}
	for _, l := range keep {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO opening_balance (fiscal_year_id, account, amount) VALUES (?,?,?)`,
			yearID, l.Account, int64(l.Amount)); err != nil {
			return err
		}
	}
	return tx.Commit()
}
