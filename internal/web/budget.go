package web

import (
	"fmt"
	"net/http"
	"strings"

	"fribok/internal/ledger"
	"fribok/internal/money"
)

// budgetRow is one line of the budget form. Amounts are shown with income
// and costs both positive.
type budgetRow struct {
	Account, Name, Type string
	Value               string // the budget as typed or stored
	Actual, Prev        money.Ore
	New                 bool // a blank row for adding an account
}

type budgetSum struct{ Budget, Actual, Prev money.Ore }

type budgetPage struct {
	P                          page
	Path                       string
	Plan                       ledger.BudgetPlan
	Income, Costs              []budgetRow
	New                        []budgetRow
	IncomeSum, CostSum, Result budgetSum
	Accounts                   []ledger.Account // result accounts, for the account list
	Suggested                  bool             // the values are last year's figures, not saved
	Error                      string
}

const emptyBudgetRows = 5

// kronorValue formats an amount for a form field, without öre when there
// are none.
func kronorValue(o money.Ore) string {
	if o == 0 {
		return ""
	}
	return strings.TrimSuffix(o.Format(), ",00")
}

// roundKronor rounds to whole kronor, halves away from zero.
func roundKronor(o money.Ore) money.Ore {
	if o < 0 {
		return -roundKronor(-o)
	}
	return (o + 50) / 100 * 100
}

func (s *Server) budgetPage(r *http.Request, p page, posted map[string]string, extra []budgetRow) (budgetPage, error) {
	pg := budgetPage{P: p, Path: "budget"}
	var err error
	if pg.Plan, err = s.store.Budget(r.Context(), p.Company.ID, p.Year.ID); err != nil {
		return pg, err
	}
	accts, err := s.store.Accounts(r.Context(), p.Company.ID)
	if err != nil {
		return pg, err
	}
	for _, a := range accts {
		if (a.Type == "K" || a.Type == "I") && a.Number != "8999" {
			pg.Accounts = append(pg.Accounts, a)
		}
	}
	pg.Suggested = posted == nil && !pg.Plan.HasBudget && pg.Plan.HasPrev
	for _, pr := range pg.Plan.Rows {
		sign := ledger.BudgetSign(pr.Type)
		row := budgetRow{Account: pr.Account, Name: pr.Name, Type: pr.Type, Actual: sign * pr.Actual, Prev: sign * pr.Prev}
		switch {
		case posted != nil:
			row.Value = posted[pr.Account]
		case pg.Suggested:
			row.Value = kronorValue(roundKronor(sign * pr.Prev))
		default:
			row.Value = kronorValue(sign * pr.Budget)
		}
		sum := budgetSum{sign * pr.Budget, row.Actual, row.Prev}
		if pr.Type == "I" {
			pg.Income = append(pg.Income, row)
			pg.IncomeSum = budgetSum{pg.IncomeSum.Budget + sum.Budget, pg.IncomeSum.Actual + sum.Actual, pg.IncomeSum.Prev + sum.Prev}
		} else {
			pg.Costs = append(pg.Costs, row)
			pg.CostSum = budgetSum{pg.CostSum.Budget + sum.Budget, pg.CostSum.Actual + sum.Actual, pg.CostSum.Prev + sum.Prev}
		}
	}
	pg.Result = budgetSum{pg.IncomeSum.Budget - pg.CostSum.Budget, pg.IncomeSum.Actual - pg.CostSum.Actual, pg.IncomeSum.Prev - pg.CostSum.Prev}
	pg.New = extra
	for len(pg.New) < len(extra)+emptyBudgetRows {
		pg.New = append(pg.New, budgetRow{New: true})
	}
	return pg, nil
}

// budget shows the year's budget as a form, next to this year's and last
// year's actual figures.
func (s *Server) budget(w http.ResponseWriter, r *http.Request) {
	p, ok := s.load(w, r, true)
	if !ok {
		return
	}
	if len(p.Years) == 0 {
		http.NotFound(w, r)
		return
	}
	pg, err := s.budgetPage(r, p, nil, nil)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.render(w, "budget.html", pg)
}

func (s *Server) saveBudget(w http.ResponseWriter, r *http.Request) {
	p, ok := s.load(w, r, true)
	if !ok {
		return
	}
	if len(p.Years) == 0 {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	// Listed accounts post account/amount, the blank rows new_account/new_amount.
	accts, values := r.PostForm["account"], r.PostForm["amount"]
	newAccts, newValues := r.PostForm["new_account"], r.PostForm["new_amount"]
	if len(values) != len(accts) || len(newValues) != len(newAccts) {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	all, err := s.store.Accounts(r.Context(), p.Company.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	types := map[string]string{}
	for _, a := range all {
		types[a.Number] = a.Type
	}
	posted := map[string]string{}
	totals := map[string]money.Ore{}
	var extra []budgetRow // filled in blank rows, kept if the form comes back
	var msg string
	add := func(acct, val string) {
		acct, val = strings.TrimSpace(acct), strings.TrimSpace(val)
		if acct == "" && val == "" {
			return
		}
		if _, dup := posted[acct]; dup && acct != "" && msg == "" {
			msg = fmt.Sprintf("Kontot %s står på flera rader", acct)
		}
		posted[acct] = val
		var v money.Ore
		if val != "" {
			var err error
			v, err = money.Parse(strings.NewReplacer(" ", "", "\u00a0", "").Replace(val))
			if err != nil && msg == "" {
				msg = fmt.Sprintf("Konto %s: ogiltigt belopp %q", acct, val)
			}
		}
		if acct == "" && msg == "" {
			msg = fmt.Sprintf("Beloppet %s saknar konto", val)
		}
		totals[acct] = ledger.BudgetSign(types[acct]) * v
	}
	for i := range accts {
		add(accts[i], values[i])
	}
	for i := range newAccts {
		if strings.TrimSpace(newAccts[i]+newValues[i]) != "" {
			extra = append(extra, budgetRow{Account: newAccts[i], Value: newValues[i], New: true})
		}
		add(newAccts[i], newValues[i])
	}
	if msg == "" {
		err := s.store.SetBudget(r.Context(), p.Company.ID, p.Year.ID, totals)
		if err == nil {
			http.Redirect(w, r, fmt.Sprintf("/c/%d/budget?year=%d", p.Company.ID, p.Year.ID), http.StatusSeeOther)
			return
		}
		var isMsg bool
		if msg, isMsg = validationMsg(err); !isMsg {
			s.fail(w, err)
			return
		}
	}
	pg, err := s.budgetPage(r, p, posted, extra)
	if err != nil {
		s.fail(w, err)
		return
	}
	pg.Error = msg
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusUnprocessableEntity)
	s.render(w, "budget.html", pg)
}
