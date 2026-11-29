package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"fribok/internal/ledger"
)

// vatPeriod is a period offered on the VAT report page.
type vatPeriod struct {
	Label, From, To string
}

// vatPeriods lists the whole year, then the calendar quarters and months
// that overlap the fiscal year, clipped to it.
func vatPeriods(fy ledger.FiscalYear) (whole vatPeriod, quarters, months []vatPeriod) {
	whole = vatPeriod{"Helår", fy.Start, fy.End}
	start, err1 := time.Parse("2006-01-02", fy.Start)
	end, err2 := time.Parse("2006-01-02", fy.End)
	if err1 != nil || err2 != nil {
		return
	}
	clip := func(label string, a, b time.Time) vatPeriod {
		if a.Before(start) {
			a = start
		}
		if b.After(end) {
			b = end
		}
		return vatPeriod{label, a.Format("2006-01-02"), b.Format("2006-01-02")}
	}
	names := []string{"jan", "feb", "mar", "apr", "maj", "jun", "jul", "aug", "sep", "okt", "nov", "dec"}
	for m := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC); !m.After(end); m = m.AddDate(0, 1, 0) {
		months = append(months, clip(fmt.Sprintf("%s %d", names[m.Month()-1], m.Year()), m, m.AddDate(0, 1, -1)))
		if (m.Month()-1)%3 == 0 || len(quarters) == 0 {
			q := time.Date(m.Year(), m.Month()-(m.Month()-1)%3, 1, 0, 0, 0, 0, time.UTC)
			quarters = append(quarters, clip(fmt.Sprintf("Kv %d %d", (q.Month()-1)/3+1, q.Year()), q, q.AddDate(0, 3, -1)))
		}
	}
	return
}

type vatPage struct {
	P                page
	Path             string
	R                ledger.VATReport
	Whole            vatPeriod
	Quarters, Months []vatPeriod
	Sections         any
	Date             string // settlement date
	Error, Notice    string
}

func (s *Server) vat(w http.ResponseWriter, r *http.Request) {
	p, ok := s.load(w, r, true)
	if !ok {
		return
	}
	q := r.URL.Query()
	s.showVAT(w, r, p, q.Get("from"), q.Get("to"), q.Get("date"), "", http.StatusOK)
}

func (s *Server) showVAT(w http.ResponseWriter, r *http.Request, p page, from, to, date, errMsg string, status int) {
	pg := vatPage{P: p, Path: "vat", Sections: ledger.VATSections, Error: errMsg, Notice: r.URL.Query().Get("notice")}
	if len(p.Years) == 0 {
		s.render(w, "vat.html", pg)
		return
	}
	pg.Whole, pg.Quarters, pg.Months = vatPeriods(p.Year)
	if from == "" && to == "" {
		from, to = pg.Whole.From, pg.Whole.To
	}
	rep, err := s.store.VATReport(r.Context(), p.Company.ID, p.Year.ID, from, to)
	if err != nil {
		msg, ok := validationMsg(err)
		if !ok {
			s.fail(w, err)
			return
		}
		if pg.Error == "" {
			pg.Error = msg
		}
		status = http.StatusUnprocessableEntity
		rep, err = s.store.VATReport(r.Context(), p.Company.ID, p.Year.ID, pg.Whole.From, pg.Whole.To)
		if err != nil {
			s.fail(w, err)
			return
		}
	}
	pg.R = rep
	pg.Date = date
	if pg.Date == "" {
		pg.Date = rep.To
	}
	w.WriteHeader(status)
	s.render(w, "vat.html", pg)
}

func (s *Server) settleVAT(w http.ResponseWriter, r *http.Request) {
	p, ok := s.load(w, r, true)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	from, to, date := r.PostForm.Get("from"), r.PostForm.Get("to"), r.PostForm.Get("date")
	v, err := s.store.BookVATSettlement(r.Context(), p.Company.ID, p.Year.ID, from, to, date)
	if err != nil {
		msg, ok := validationMsg(err)
		if !ok {
			s.fail(w, err)
			return
		}
		s.showVAT(w, r, p, from, to, date, msg, http.StatusUnprocessableEntity)
		return
	}
	q := url.Values{"year": {strconv.FormatInt(p.Year.ID, 10)}, "from": {from}, "to": {to},
		"notice": {fmt.Sprintf("Momsavräkningen bokfördes som %s.", v.Label())}}
	http.Redirect(w, r, fmt.Sprintf("/c/%d/vat?%s", p.Company.ID, q.Encode()), http.StatusSeeOther)
}
