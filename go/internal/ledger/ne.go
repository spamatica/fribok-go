package ledger

import (
	"context"
	"database/sql"
	"math"
	"sort"
	"strconv"
	"strings"

	"fribok/internal/money"
)

// The NE appendix (Inkomst av näringsverksamhet) of an enskild firma's
// income tax return: the balance sheet B1–B16 and the income statement
// R1–R11 of the books, by SRU field code. The same layout is the
// simplified year-end accounts (förenklat årsbokslut, K1).
//
// The account mapping follows BAS's two tables (bas.se, 2023):
// NE_EJ_K1-Intervall-231002.pdf for companies that make an ordinary
// year-end, by account intervals, and NE_K1-201002.pdf for the simplified
// year-end, which differs in a few places (see neSimplifiedRules).

// NERow is one field of the NE appendix.
type NERow struct {
	Row     string // B1 … B16, R1 … R11
	Code    string // SRU field code, e.g. 7200
	Section string
	Label   string
	// Credit: reported with credit balances positive (equity, liabilities and
	// income); otherwise debit balances are positive (assets and costs).
	Credit bool
}

// NERows lists the fields in form order.
var NERows = []NERow{
	{"B1", "7200", "Anläggningstillgångar", "Immateriella anläggningstillgångar", false},
	{"B2", "7210", "Anläggningstillgångar", "Byggnader och markanläggningar", false},
	{"B3", "7211", "Anläggningstillgångar", "Mark och andra tillgångar som inte får skrivas av", false},
	{"B4", "7212", "Anläggningstillgångar", "Maskiner och inventarier", false},
	{"B5", "7213", "Anläggningstillgångar", "Övriga anläggningstillgångar", false},
	{"B6", "7240", "Omsättningstillgångar", "Varulager", false},
	{"B7", "7250", "Omsättningstillgångar", "Kundfordringar", false},
	{"B8", "7260", "Omsättningstillgångar", "Övriga fordringar", false},
	{"B9", "7280", "Omsättningstillgångar", "Kassa och bank", false},
	{"B10", "7300", "Eget kapital", "Eget kapital", true},
	{"B11", "7320", "Obeskattade reserver", "Obeskattade reserver", true},
	{"B12", "7330", "Avsättningar", "Avsättningar", true},
	{"B13", "7380", "Skulder", "Låneskulder", true},
	{"B14", "7381", "Skulder", "Skatteskulder", true},
	{"B15", "7382", "Skulder", "Leverantörsskulder", true},
	{"B16", "7383", "Skulder", "Övriga skulder", true},
	{"R1", "7400", "Intäkter", "Försäljning och utfört arbete samt övriga momspliktiga intäkter", true},
	{"R2", "7401", "Intäkter", "Momsfria intäkter", true},
	{"R3", "7402", "Intäkter", "Bil- och bostadsförmån m.m.", true},
	{"R4", "7403", "Intäkter", "Ränteintäkter m.m.", true},
	{"R5", "7500", "Kostnader", "Varor, material och tjänster", false},
	{"R6", "7501", "Kostnader", "Övriga externa kostnader", false},
	{"R7", "7502", "Kostnader", "Anställd personal", false},
	{"R8", "7503", "Kostnader", "Räntekostnader m.m.", false},
	{"R9", "7504", "Avskrivningar", "Avskrivningar och nedskrivningar byggnader och markanläggningar", false},
	{"R10", "7505", "Avskrivningar", "Avskrivningar och nedskrivningar maskiner och inventarier och immateriella tillgångar", false},
	{"R11", "7440", "Årets resultat", "Bokfört resultat", true},
}

// NESections lists the sections in form order.
var NESections = func() []string {
	var out []string
	for _, r := range NERows {
		if len(out) == 0 || out[len(out)-1] != r.Section {
			out = append(out, r.Section)
		}
	}
	return out
}()

func neRow(row string) (NERow, bool) {
	for _, r := range NERows {
		if r.Row == row {
			return r, true
		}
	}
	return NERow{}, false
}

func neRowByCode(code string) (NERow, bool) {
	for _, r := range NERows {
		if r.Code == code {
			return r, true
		}
	}
	return NERow{}, false
}

// neRule maps the accounts lo–hi to a row. Some targets depend on the
// account: "R1/R2" on its VAT box (taxed sales or VAT-exempt), "R4/R8" on
// whether the balance is an income or a cost, and "R9/R10" is a choice the
// user has to check (R10 is proposed).
type neRule struct {
	lo, hi int
	row    string
}

// neRules is BAS's interval table for an ordinary year-end. The first
// matching rule applies, so exceptions come before their range.
var neRules = []neRule{
	{1000, 1099, "B1"},
	{1130, 1149, "B3"}, {1180, 1189, "B3"}, {1291, 1291, "B3"},
	{1100, 1199, "B2"},
	{1200, 1299, "B4"},
	{1300, 1399, "B5"},
	{1400, 1499, "B6"},
	{1500, 1599, "B7"},
	{1600, 1899, "B8"},
	{1900, 1999, "B9"},
	{2010, 2019, "B10"}, {2050, 2059, "B10"},
	{2100, 2199, "B11"},
	{2200, 2299, "B12"},
	{2300, 2399, "B13"}, {2410, 2419, "B13"}, {2480, 2489, "B13"},
	{2440, 2449, "B15"}, {2460, 2479, "B15"},
	{2420, 2439, "B16"}, {2450, 2459, "B16"}, {2490, 2499, "B16"}, {2600, 2999, "B16"},
	{3000, 3799, "R1/R2"}, {3800, 3899, "R4"}, {3900, 3999, "R1/R2"},
	{4000, 4999, "R5"},
	{5000, 6999, "R6"},
	{7000, 7699, "R7"},
	{7710, 7719, "R10"}, {7720, 7729, "R9"}, {7730, 7739, "R10"}, {7740, 7749, "R8"},
	{7760, 7769, "R10"}, {7770, 7779, "R9"}, {7780, 7789, "R10"}, {7790, 7799, "R8"},
	{7810, 7819, "R10"}, {7820, 7829, "R9"}, {7830, 7839, "R10"}, {7840, 7849, "R9"},
	{7900, 7999, "R8"},
	{8010, 8019, "R4"}, {8020, 8039, "R4/R8"}, {8070, 8089, "R8"},
	{8110, 8119, "R4"}, {8120, 8139, "R4/R8"}, {8170, 8189, "R8"},
	{8200, 8219, "R4"}, {8220, 8249, "R4/R8"}, {8250, 8269, "R4"}, {8270, 8289, "R8"}, {8290, 8299, "R4/R8"},
	{8300, 8319, "R4"}, {8320, 8339, "R4/R8"}, {8340, 8349, "R4"}, {8350, 8359, "R4/R8"},
	{8360, 8369, "R4"}, {8370, 8389, "R8"}, {8390, 8399, "R4"},
	{8400, 8429, "R8"}, {8430, 8439, "R4/R8"}, {8440, 8449, "R4"}, {8450, 8459, "R4/R8"},
	{8460, 8469, "R8"}, {8480, 8489, "R8"}, {8490, 8499, "R4/R8"},
	{8810, 8819, "R4/R8"}, {8850, 8859, "R9/R10"}, {8860, 8869, "R4/R8"}, {8880, 8899, "R4/R8"},
	{8990, 8999, "R11"},
	{8900, 8989, "R8"},
}

// neSimplifiedRules are where BAS's table for the simplified year-end
// differs: the reserves are only disclosed (U1–U4) and stay in equity, tax
// liabilities have their own row, gains and grants are VAT-exempt, a loss on
// disposals is an external cost and the replacement fund is a depreciation.
var neSimplifiedRules = []neRule{
	{2000, 2099, "B10"},
	{2600, 2699, "B14"}, {2710, 2719, "B14"}, {2730, 2739, "B14"},
	{3970, 3989, "R2"},
	{7970, 7979, "R6"},
	{7980, 7989, "R9/R10"},
}

// neK1ChartRules apply to the K1 charts only, where 32xx is the private use
// of a car or home (in the full BAS chart it is sales).
var neK1ChartRules = []neRule{{3200, 3299, "R3"}}

// neDisclosures are the simplified year-end's disclosures U1–U4 (amounts
// that are part of B10).
var neDisclosures = []struct {
	Row, Label string
	lo, hi     int
}{
	{"U1", "Periodiseringsfonder", 2080, 2089},
	{"U2", "Expansionsfond", 2050, 2059},
	{"U3", "Ersättningsfonder", 2060, 2069},
	{"U4", "Insatsemissioner, skogskonto, upphovsmannakonto, avbetalningsplan på skog o.d.", 2070, 2079},
}

// neSettings is what the default mapping depends on, per company.
type neSettings struct {
	Simplified bool
	ChartK1    bool
	OldChart   bool // BAS95/96 numbering: no defaults
}

// neDefault returns the proposed row for an account, or "" for none, and
// whether the user should check it (ambiguous in BAS's table). balance is
// the account's balance (debit positive), vatBox its VAT box.
func neDefault(number string, set neSettings, vatBox string, balance money.Ore) (row string, check bool) {
	if set.OldChart || len(number) != 4 {
		return "", false
	}
	n, err := strconv.Atoi(number)
	if err != nil {
		return "", false
	}
	var rules [][]neRule
	if set.ChartK1 {
		rules = append(rules, neK1ChartRules)
	}
	if set.Simplified {
		rules = append(rules, neSimplifiedRules)
	}
	rules = append(rules, neRules)
	for _, rs := range rules {
		for _, r := range rs {
			if n < r.lo || n > r.hi {
				continue
			}
			switch r.row {
			case "R1/R2":
				switch {
				case vatBox >= "05" && vatBox <= "08":
					return "R1", false
				case vatBox >= "35" && vatBox <= "42":
					return "R2", false
				case n == 3740:
					return "R1", false // öres- och kronutjämning
				}
				return "R1", true
			case "R4/R8":
				if balance < 0 {
					return "R4", false
				}
				return "R8", false
			case "R9/R10":
				return "R10", true
			}
			return r.row, false
		}
	}
	return "", false
}

// neSettingsFor reads the company's NE settings.
func neSettingsFor(ctx context.Context, q dbtx, companyID int64) (neSettings, error) {
	var simplified sql.NullBool
	var tname, kp string
	err := q.QueryRowContext(ctx, `
SELECT c.ne_simplified, COALESCE(t.name, ''), c.kp_type
  FROM company c LEFT JOIN chart_template t ON t.id = c.template_id WHERE c.id = ?`, companyID).
		Scan(&simplified, &tname, &kp)
	if err != nil {
		return neSettings{}, err
	}
	set := neSettings{ChartK1: strings.Contains(strings.ToUpper(tname), "K1"), OldChart: oldNumbering(kp)}
	set.Simplified = set.ChartK1
	if simplified.Valid {
		set.Simplified = simplified.Bool
	}
	return set, nil
}

// SetNESimplified records whether the company makes a simplified year-end.
func (s *Store) SetNESimplified(ctx context.Context, companyID int64, simplified bool) error {
	_, err := s.db.ExecContext(ctx, `UPDATE company SET ne_simplified=? WHERE id=?`, simplified, companyID)
	return err
}

// neAccount is an account's SRU setting.
type neAccount struct {
	Name     string
	Explicit sql.NullString // account.sru
	Template string         // template_account.sru
	VATBox   string
}

func neAccounts(ctx context.Context, q dbtx, companyID int64) (map[string]neAccount, error) {
	vat, err := vatAccounts(ctx, q, companyID)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `
SELECT a.number, a.name, a.sru, COALESCE(t.sru, '')
  FROM account a JOIN company c ON c.id = a.company_id
  LEFT JOIN template_account t ON t.template_id = c.template_id AND t.number = a.number
 WHERE a.company_id = ?`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]neAccount{}
	for rows.Next() {
		var num string
		var a neAccount
		if err := rows.Scan(&num, &a.Name, &a.Explicit, &a.Template); err != nil {
			return nil, err
		}
		a.VATBox = vat[num].Box
		out[num] = a
	}
	return out, rows.Err()
}

// rowFor decides an account's NE row: an explicit NE code on the account
// ("" for none), else an NE code from the template, else the default.
// Explicit or template codes that are not NE codes (e.g. INK2 codes from an
// imported file) are passed over.
func (a neAccount) rowFor(number string, set neSettings, balance money.Ore) (row string, check, explicit bool) {
	if a.Explicit.Valid {
		if a.Explicit.String == "" {
			return "", false, true
		}
		if r, ok := neRowByCode(a.Explicit.String); ok {
			return r.Row, false, true
		}
	}
	if r, ok := neRowByCode(a.Template); ok {
		return r.Row, false, false
	}
	row, check = neDefault(number, set, a.VATBox, balance)
	return row, check, false
}

// NEAccountAmount is one account behind an NE row.
type NEAccountAmount struct {
	Account, Name string
	Amount        money.Ore // in the row's direction
	Check         bool      // the mapping is ambiguous: check it
}

// NELine is one row of the NE appendix with its amount.
type NELine struct {
	NERow
	Exact    money.Ore
	Kronor   int64 // rounded to whole kronor
	Accounts []NEAccountAmount
}

// NEDisclosure is one of U1–U4 (simplified year-end only).
type NEDisclosure struct {
	Row, Label string
	Kronor     int64
}

// NEReport is the NE appendix for a fiscal year.
type NEReport struct {
	Year       FiscalYear
	Simplified bool
	ChartK1    bool
	OldChart   bool
	Lines      []NELine
	U          []NEDisclosure
	// Result is the year's result according to the books (all result
	// accounts except 899x); Unbooked is the part not yet booked to equity
	// (added to B10).
	Result, Unbooked money.Ore
	// Unmapped are accounts with a balance but no row.
	Unmapped []NEAccountAmount
	// Assets (B1–B9) and EquityLiab (B10–B16), exact.
	Assets, EquityLiab money.Ore
	Check              []NEAccountAmount // accounts whose row should be checked
}

// Line returns the line of a row.
func (r NEReport) Line(row string) NELine {
	for _, l := range r.Lines {
		if l.Row == row {
			return l
		}
	}
	return NELine{}
}

// Section returns the lines of a section, leaving out B11/B12 for a
// simplified year-end and B14 for an ordinary one (BAS reports nothing there).
func (r NEReport) Section(name string) []NELine {
	var out []NELine
	for _, l := range r.Lines {
		if l.Section != name {
			continue
		}
		if r.Simplified && (l.Row == "B11" || l.Row == "B12") || !r.Simplified && l.Row == "B14" {
			continue
		}
		out = append(out, l)
	}
	return out
}

func roundKronor(o money.Ore) int64 { return int64(math.Round(float64(o) / 100)) }

// NEReport computes the NE appendix for a fiscal year from its closing
// balances.
func (s *Store) NEReport(ctx context.Context, companyID, yearID int64) (NEReport, error) {
	var rep NEReport
	fy, err := fiscalYear(ctx, s.db, companyID, yearID)
	if err != nil {
		return rep, err
	}
	rep.Year = fy
	set, err := neSettingsFor(ctx, s.db, companyID)
	if err != nil {
		return rep, err
	}
	rep.Simplified, rep.ChartK1, rep.OldChart = set.Simplified, set.ChartK1, set.OldChart
	accts, err := neAccounts(ctx, s.db, companyID)
	if err != nil {
		return rep, err
	}
	tb, err := trialBalance(ctx, s.db, companyID, yearID)
	if err != nil {
		return rep, err
	}
	lines := map[string]*NELine{}
	for _, r := range NERows {
		rep.Lines = append(rep.Lines, NELine{NERow: r})
	}
	for i := range rep.Lines {
		lines[rep.Lines[i].Row] = &rep.Lines[i]
	}
	var allResult money.Ore // every result account, 8999 included
	for _, t := range tb {
		if t.Type == "K" || t.Type == "I" {
			allResult += t.Closing
			if !strings.HasPrefix(t.Account, "899") {
				rep.Result -= t.Closing
			}
		}
		if t.Closing == 0 {
			continue
		}
		if n, err := strconv.Atoi(t.Account); err == nil && rep.Simplified {
			for _, d := range neDisclosures {
				if n >= d.lo && n <= d.hi {
					rep.U = append(rep.U, NEDisclosure{Row: d.Row, Label: d.Label, Kronor: roundKronor(-t.Closing)})
				}
			}
		}
		row, check, _ := accts[t.Account].rowFor(t.Account, set, t.Closing)
		if row == "R11" {
			continue // the result is computed below
		}
		l := lines[row]
		if l == nil {
			rep.Unmapped = append(rep.Unmapped, NEAccountAmount{Account: t.Account, Name: t.Name, Amount: t.Closing})
			continue
		}
		amt := t.Closing
		if l.Credit {
			amt = -amt
		}
		a := NEAccountAmount{Account: t.Account, Name: t.Name, Amount: amt, Check: check}
		l.Accounts = append(l.Accounts, a)
		l.Exact += amt
		if check {
			rep.Check = append(rep.Check, a)
		}
	}
	// The result not yet booked against equity belongs to B10.
	rep.Unbooked = -allResult
	if rep.Unbooked != 0 {
		b10 := lines["B10"]
		b10.Accounts = append(b10.Accounts, NEAccountAmount{Name: "Årets resultat, ej bokfört mot eget kapital", Amount: rep.Unbooked})
		b10.Exact += rep.Unbooked
	}
	r11 := lines["R11"]
	for _, r := range []string{"R1", "R2", "R3", "R4"} {
		r11.Exact += lines[r].Exact
	}
	for _, r := range []string{"R5", "R6", "R7", "R8", "R9", "R10"} {
		r11.Exact -= lines[r].Exact
	}
	for i := range rep.Lines {
		l := &rep.Lines[i]
		l.Kronor = roundKronor(l.Exact)
		if l.Row[0] == 'B' {
			if n, _ := strconv.Atoi(l.Row[1:]); n <= 9 {
				rep.Assets += l.Exact
			} else {
				rep.EquityLiab += l.Exact
			}
		}
	}
	sort.Slice(rep.U, func(i, j int) bool { return rep.U[i].Row < rep.U[j].Row })
	// Merge disclosures of the same row.
	var u []NEDisclosure
	for _, d := range rep.U {
		if len(u) > 0 && u[len(u)-1].Row == d.Row {
			u[len(u)-1].Kronor += d.Kronor
			continue
		}
		u = append(u, d)
	}
	rep.U = u
	return rep, nil
}

// AccountNE is an account's NE row setting, for the account page.
type AccountNE struct {
	Explicit bool   // set on the account
	Row      string // effective row, "" for none
	Default  string // the row without the account's own setting
	Check    bool   // the default is ambiguous
}

// AccountNERow returns an account's NE row setting. The default for
// accounts that depend on the balance (R4/R8) is shown as for an income.
func (s *Store) AccountNERow(ctx context.Context, companyID int64, number string) (AccountNE, error) {
	set, err := neSettingsFor(ctx, s.db, companyID)
	if err != nil {
		return AccountNE{}, err
	}
	accts, err := neAccounts(ctx, s.db, companyID)
	if err != nil {
		return AccountNE{}, err
	}
	a, ok := accts[number]
	if !ok {
		return AccountNE{}, invalid("Konto %s finns inte", number)
	}
	var v AccountNE
	v.Row, _, v.Explicit = a.rowFor(number, set, -1)
	a.Explicit = sql.NullString{}
	v.Default, v.Check, _ = a.rowFor(number, set, -1)
	if v.Explicit {
		v.Check = false
	}
	return v, nil
}

// ValidNEChoice reports whether choice is a valid NE row setting.
func ValidNEChoice(choice string) bool {
	_, ok := neRow(choice)
	return ok && choice != "R11" || choice == "default" || choice == "none" || choice == ""
}

// SetAccountNERow sets an account's NE row: "default", "none" or a row such
// as B9. It is stored as the row's SRU code.
func (s *Store) SetAccountNERow(ctx context.Context, companyID int64, number, choice string) error {
	var v any
	switch choice {
	case "default", "":
		v = nil
	case "none":
		v = ""
	default:
		r, ok := neRow(choice)
		if !ok || choice == "R11" {
			return invalid("Okänd rad i NE-bilagan %q", choice)
		}
		v = r.Code
	}
	res, err := s.db.ExecContext(ctx, `UPDATE account SET sru=? WHERE company_id=? AND number=?`, v, companyID, number)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return invalid("Konto %s finns inte", number)
	}
	return nil
}

// accountSRUs returns the SRU code to export for each enabled account: the
// account's own code, else the template's, else for an enskild firma the NE
// default.
func accountSRUs(ctx context.Context, q dbtx, companyID int64, ftyp string) (map[string]string, error) {
	set, err := neSettingsFor(ctx, q, companyID)
	if err != nil {
		return nil, err
	}
	accts, err := neAccounts(ctx, q, companyID)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for num, a := range accts {
		switch {
		case a.Explicit.Valid:
			out[num] = a.Explicit.String
		case a.Template != "":
			out[num] = a.Template
		case ftyp == "E":
			// Balance-dependent rows (R4/R8) are exported as for an income.
			if row, _ := neDefault(num, set, a.VATBox, -1); row != "" && row != "R11" {
				r, _ := neRow(row)
				out[num] = r.Code
			}
		}
	}
	return out, nil
}
