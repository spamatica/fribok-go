package web

import (
	"fmt"
	"net/http"

	"fribok/internal/ledger"
)

type nePage struct {
	P        page
	Path     string
	R        ledger.NEReport
	Sections []string
}

// ne shows the NE appendix, which for a simplified year-end is also the
// year-end accounts (förenklat årsbokslut).
func (s *Server) ne(w http.ResponseWriter, r *http.Request) {
	p, ok := s.load(w, r, true)
	if !ok {
		return
	}
	pg := nePage{P: p, Path: "ne", Sections: ledger.NESections}
	if len(p.Years) > 0 {
		rep, err := s.store.NEReport(r.Context(), p.Company.ID, p.Year.ID)
		if err != nil {
			s.fail(w, err)
			return
		}
		pg.R = rep
	}
	s.render(w, "ne.html", pg)
}

func (s *Server) setNESimplified(w http.ResponseWriter, r *http.Request) {
	p, ok := s.load(w, r, true)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if err := s.store.SetNESimplified(r.Context(), p.Company.ID, r.PostForm.Get("simplified") == "1"); err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/c/%d/ne?year=%d", p.Company.ID, p.Year.ID), http.StatusSeeOther)
}
