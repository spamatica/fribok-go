package web

import (
	"fmt"
	"net/http"

	"fribok/internal/ledger"
	"fribok/internal/money"
)

type openingRow struct{ Account, Debit, Credit string }

type openingPage struct {
	P        page
	Path     string
	St       ledger.OpeningState
	Rows     []openingRow
	Accounts []ledger.Account // balance sheet accounts, for the account list
	Debit    money.Ore
	Credit   money.Ore
	Error    string
}

// emptyOpeningRows is how many blank rows the form offers after the stored
// ones; saving gives a fresh set.
const emptyOpeningRows = 10

// opening shows a year's opening balances, and for a company's first year
// a form to enter them.
func (s *Server) opening(w http.ResponseWriter, r *http.Request) {
	p, ok := s.load(w, r, true)
	if !ok {
		return
	}
	if len(p.Years) == 0 {
		http.NotFound(w, r)
		return
	}
	pg, err := s.openingPage(r, p)
	if err != nil {
		s.fail(w, err)
		return
	}
	for _, o := range pg.St.Lines {
		row := openingRow{Account: o.Account}
		if o.Amount > 0 {
			row.Debit = o.Amount.Format()
		} else {
			row.Credit = (-o.Amount).Format()
		}
		pg.Rows = append(pg.Rows, row)
	}
	pg.Rows = append(pg.Rows, make([]openingRow, emptyOpeningRows)...)
	s.render(w, "opening.html", pg)
}

func (s *Server) openingPage(r *http.Request, p page) (openingPage, error) {
	pg := openingPage{P: p, Path: "opening"}
	var err error
	if pg.St, err = s.store.OpeningBalances(r.Context(), p.Company.ID, p.Year.ID); err != nil {
		return pg, err
	}
	for _, o := range pg.St.Lines {
		if o.Amount > 0 {
			pg.Debit += o.Amount
		} else {
			pg.Credit -= o.Amount
		}
	}
	accts, err := s.store.Accounts(r.Context(), p.Company.ID)
	for _, a := range accts {
		if a.Type == "T" || a.Type == "S" {
			pg.Accounts = append(pg.Accounts, a)
		}
	}
	return pg, err
}

func (s *Server) saveOpening(w http.ResponseWriter, r *http.Request) {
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
	accts, debits, credits := r.PostForm["account"], r.PostForm["debit"], r.PostForm["credit"]
	if len(debits) != len(accts) || len(credits) != len(accts) {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	var lines []ledger.Line
	var rows []openingRow
	var msg string
	for i := range accts {
		rows = append(rows, openingRow{accts[i], debits[i], credits[i]})
		d, err1 := parseAmount(debits[i])
		c, err2 := parseAmount(credits[i])
		switch {
		case msg != "":
		case err1 != nil || err2 != nil:
			msg = fmt.Sprintf("Rad %d: ogiltigt belopp", i+1)
		case d != 0 && c != 0:
			msg = fmt.Sprintf("Rad %d: ange antingen debet eller kredit", i+1)
		}
		lines = append(lines, ledger.Line{Account: accts[i], Amount: d - c})
	}
	if msg == "" {
		err := s.store.SetOpeningBalances(r.Context(), p.Company.ID, p.Year.ID, lines)
		if err == nil {
			http.Redirect(w, r, fmt.Sprintf("/c/%d/opening?year=%d", p.Company.ID, p.Year.ID), http.StatusSeeOther)
			return
		}
		var isMsg bool
		if msg, isMsg = validationMsg(err); !isMsg {
			s.fail(w, err)
			return
		}
	}
	pg, err := s.openingPage(r, p)
	if err != nil {
		s.fail(w, err)
		return
	}
	pg.Rows, pg.Error = rows, msg
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusUnprocessableEntity)
	s.render(w, "opening.html", pg)
}
