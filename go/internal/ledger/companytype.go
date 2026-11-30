package ledger

import (
	"context"
	"strings"
)

// CompanyType is a company form, by its SIE #FTYP code.
type CompanyType struct {
	Code, Label string
}

// CompanyTypes are the company forms offered in the forms. Imported files may
// carry other #FTYP codes; those are kept as they are.
var CompanyTypes = []CompanyType{
	{"AB", "Aktiebolag"},
	{"E", "Enskild näringsidkare (enskild firma)"},
	{"HB", "Handelsbolag"},
	{"KB", "Kommanditbolag"},
	{"EK", "Ekonomisk förening"},
	{"BRF", "Bostadsrättsförening"},
	{"I", "Ideell förening"},
	{"S", "Stiftelse"},
	{"TSF", "Registrerat trossamfund"},
}

// CompanyTypeLabel names a company form; unknown codes are returned as they are.
func CompanyTypeLabel(code string) string {
	for _, t := range CompanyTypes {
		if t.Code == code {
			return t.Label
		}
	}
	return code
}

// ValidCompanyType reports whether code may be chosen in a form ("" is
// "not set").
func ValidCompanyType(code string) bool {
	if code == "" {
		return true
	}
	for _, t := range CompanyTypes {
		if t.Code == code {
			return true
		}
	}
	return false
}

// SetCompanyType sets the company form (a code from CompanyTypes, or "").
func (s *Store) SetCompanyType(ctx context.Context, companyID int64, code string) error {
	code = strings.TrimSpace(code)
	if !ValidCompanyType(code) {
		return invalid("Okänd företagsform %q", code)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE company SET ftyp=? WHERE id=?`, code, companyID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return invalid("Företaget finns inte")
	}
	return nil
}

// closeScheme gives the candidate accounts for closing a year, most preferred
// first, for each company form.
type closeScheme struct {
	result, carry []string
	// merge: the owner's equity accounts (those in the carry account's group
	// of ten, such as 2011–2019 for 2010) are moved into the carry account
	// in the new year's opening balances, as for an enskild firma.
	merge bool
	// manual: the result has to be divided between partners by hand, so
	// nothing is proposed.
	manual bool
}

func closeSchemeFor(ftyp string) closeScheme {
	switch ftyp {
	case "":
		// Not set: what earlier versions proposed.
		return closeScheme{result: []string{"2099", "2069"}, carry: []string{"2098", "2091"}}
	case "E":
		// 2019 → 2010 (BAS), 2919 → 2910 (BAS96); K1 Mini has only 2010.
		return closeScheme{result: []string{"2019", "2919", "2010"}, carry: []string{"2010", "2910"}, merge: true}
	case "I", "S", "TSF":
		return closeScheme{result: []string{"2069"}, carry: []string{"2068", "2067"}}
	case "HB", "KB":
		return closeScheme{manual: true}
	default:
		// Aktiebolag, ekonomisk förening and the like; 2999/2997 in BAS96.
		return closeScheme{result: []string{"2099", "2999"}, carry: []string{"2098", "2091", "2997"}}
	}
}

// mergedInto reports whether the balance account acct is moved into carry in
// the opening balances (same group of ten, e.g. 2013 into 2010).
func mergedInto(acct, carry string) bool {
	return len(acct) == 4 && len(carry) == 4 && acct != carry && acct[:3] == carry[:3]
}
