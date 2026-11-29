package ledger

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"fribok/internal/money"
)

// VAT report (momsdeklaration) and VAT settlement (momsavräkning).
//
// Every account can be mapped to a box (ruta) of the VAT return. The mapping
// is stored per company account in account.vat_box: NULL means "the default",
// which comes from the VAT code of the template account (the old Java charts
// have them) or else from the BAS account number; "" means no box.

// VATBox is one box of the VAT return.
type VATBox struct {
	Code    string // "05" … "62"
	Section string // A … I
	Label   string
	// Debit: the amount is debit minus credit (purchases and input VAT);
	// otherwise credit minus debit (sales and output VAT).
	Debit bool
	// Tax: the box holds VAT (output or input), which is settled against
	// the VAT settlement account. The other boxes hold taxable amounts.
	Tax bool
}

// VATSections names the sections of the return, in the order of the form.
var VATSections = []struct{ Code, Label string }{
	{"A", "Momspliktig försäljning eller uttag exklusive moms"},
	{"B", "Utgående moms på försäljning eller uttag i ruta 05–08"},
	{"C", "Momspliktiga inköp vid omvänd betalningsskyldighet"},
	{"D", "Utgående moms på inköp i ruta 20–24"},
	{"H", "Import"},
	{"I", "Utgående moms på import i ruta 50"},
	{"E", "Försäljning m.m. som är undantagen från moms"},
	{"F", "Ingående moms"},
}

// VATBoxes are the boxes of the VAT return (Skatteverket SKV 4700) that
// accounts can be mapped to; box 49 is computed.
var VATBoxes = []VATBox{
	{"05", "A", "Momspliktig försäljning som inte ingår i ruta 06, 07 eller 08", false, false},
	{"06", "A", "Momspliktiga uttag", false, false},
	{"07", "A", "Beskattningsunderlag vid vinstmarginalbeskattning", false, false},
	{"08", "A", "Hyresinkomster vid frivillig betalningsskyldighet", false, false},
	{"10", "B", "Utgående moms 25 %", false, true},
	{"11", "B", "Utgående moms 12 %", false, true},
	{"12", "B", "Utgående moms 6 %", false, true},
	{"20", "C", "Inköp av varor från ett annat EU-land", true, false},
	{"21", "C", "Inköp av tjänster från ett annat EU-land enligt huvudregeln", true, false},
	{"22", "C", "Inköp av tjänster från ett land utanför EU", true, false},
	{"23", "C", "Inköp av varor i Sverige", true, false},
	{"24", "C", "Övriga inköp av tjänster", true, false},
	{"30", "D", "Utgående moms 25 %", false, true},
	{"31", "D", "Utgående moms 12 %", false, true},
	{"32", "D", "Utgående moms 6 %", false, true},
	{"50", "H", "Beskattningsunderlag vid import", true, false},
	{"60", "I", "Utgående moms 25 %", false, true},
	{"61", "I", "Utgående moms 12 %", false, true},
	{"62", "I", "Utgående moms 6 %", false, true},
	{"35", "E", "Försäljning av varor till ett annat EU-land", false, false},
	{"36", "E", "Försäljning av varor utanför EU", false, false},
	{"37", "E", "Mellanmans inköp av varor vid trepartshandel", true, false},
	{"38", "E", "Mellanmans försäljning av varor vid trepartshandel", false, false},
	{"39", "E", "Försäljning av tjänster till en näringsidkare i ett annat EU-land enligt huvudregeln", false, false},
	{"40", "E", "Övrig försäljning av tjänster omsatta utanför Sverige", false, false},
	{"41", "E", "Försäljning när köparen är betalningsskyldig i Sverige", false, false},
	{"42", "E", "Övrig försäljning m.m.", false, false},
	{"48", "F", "Ingående moms att dra av", true, true},
}

func vatBox(code string) (VATBox, bool) {
	for _, b := range VATBoxes {
		if b.Code == code {
			return b, true
		}
	}
	return VATBox{}, false
}

// javaVATCodes maps the VAT codes of the old Java charts to boxes (from
// SSVATReport2015Printer). R1/R2 mark the settlement accounts and A the
// rounding account; they have no box.
var javaVATCodes = map[string]string{
	"MP1": "05", "MP2": "05", "MP3": "05", "PTOG": "05",
	"MU1": "06", "MU2": "06", "MU3": "06",
	"MBBU": "07", "MPFF": "08",
	"U1": "10", "UVL": "10", "U2": "11", "U3": "12",
	"VFEU": "20", "TFEU": "21", "TFFU": "22", "IVIS": "23", "ITIS": "24",
	"U1MI": "30", "UEU": "30", "UTFU": "30", "U2MI": "31", "U3MI": "32",
	"VTEU": "35", "ÖVEU": "35", "E": "36", "3VEU": "37", "3FEU": "38",
	"FTEU": "39", "OTTU": "40", "OMSS": "41", "MF": "42",
	"I": "48", "IVL": "48",
	"IBU": "50", "IBU1": "50", "IBU2": "50", "IBU3": "50",
	"UI1": "60", "UI2": "61", "UI3": "62",
}

// basVATBoxes maps BAS account numbers (BAS 2026 and the EUBAS97 line before
// it) to boxes. Group accounts that mix rates or kinds (3000, 4500, ...) are
// left out on purpose.
var basVATBoxes = func() map[string]string {
	m := map[string]string{}
	set := func(box string, nums ...string) {
		for _, n := range nums {
			m[n] = box
		}
	}
	set("05", "3001", "3002", "3003", "3106")
	set("06", "3401", "3402", "3403")
	set("07", "3211", "3212")
	set("08", "3913")
	set("10", "2610", "2611", "2612", "2613", "2616")
	set("11", "2620", "2621", "2622", "2623", "2626")
	set("12", "2630", "2631", "2632", "2633", "2636")
	set("20", "4515", "4516", "4517")
	set("21", "4535", "4536", "4537")
	set("22", "4531", "4532", "4533")
	set("23", "4415", "4416", "4417")
	set("24", "4425", "4426", "4427")
	set("30", "2614")
	set("31", "2624")
	set("32", "2634")
	set("50", "4545", "4546", "4547")
	set("60", "2615")
	set("61", "2625")
	set("62", "2635")
	set("35", "3108")
	set("36", "3105")
	set("39", "3308")
	set("40", "3305")
	set("41", "3231")
	set("42", "3004")
	set("48", "2640", "2641", "2642", "2645", "2646", "2647", "2649")
	return m
}()

// oldNumbering reports whether a chart type numbers its accounts differently
// from BAS 2026 (BAS95/BAS96), so the BAS number rules do not apply.
func oldNumbering(kpType string) bool {
	t := strings.ToUpper(strings.TrimSpace(kpType))
	return t == "BAS95" || t == "BAS96"
}

// DefaultVATBox is the box an account gets unless it is set explicitly: from
// the template's VAT code if there is one, else from the BAS number.
func DefaultVATBox(number, templateCode, kpType string) string {
	if templateCode != "" {
		return javaVATCodes[strings.ToUpper(templateCode)]
	}
	if oldNumbering(kpType) {
		return ""
	}
	return basVATBoxes[number]
}

// vatAccount is what the report needs to know about an account.
type vatAccount struct {
	Name, Box  string
	Settlement bool // VAT settlement account (2650 or the like)
	Rounding   bool // öres- och kronutjämning
}

// vatAccounts returns the company's accounts with their effective VAT box
// and role: the enabled ones, and the template's (which have no postings,
// but may be enabled for the settlement voucher).
func vatAccounts(ctx context.Context, q dbtx, companyID int64) (map[string]vatAccount, error) {
	rows, err := q.QueryContext(ctx, `
SELECT a.number, a.name, a.vat_box, COALESCE(t.vat_code, ''), c.kp_type
  FROM account a JOIN company c ON c.id = a.company_id
  LEFT JOIN template_account t ON t.template_id = c.template_id AND t.number = a.number
 WHERE a.company_id = ?1
UNION ALL
SELECT t.number, t.name, NULL, t.vat_code, c.kp_type
  FROM template_account t JOIN company c ON c.template_id = t.template_id
 WHERE c.id = ?1 AND NOT EXISTS (SELECT 1 FROM account a WHERE a.company_id = ?1 AND a.number = t.number)`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]vatAccount{}
	for rows.Next() {
		var num, name, code, kp string
		var box sql.NullString
		if err := rows.Scan(&num, &name, &box, &code, &kp); err != nil {
			return nil, err
		}
		a := vatAccount{Name: name, Box: DefaultVATBox(num, code, kp)}
		if box.Valid {
			a.Box = box.String
		}
		code = strings.ToUpper(code)
		switch {
		case code == "R1" || code == "R2":
			a.Settlement = true
		case code == "A":
			a.Rounding = true
		case code == "" && !oldNumbering(kp):
			a.Settlement = num == "2650" || num == "1650"
			a.Rounding = num == "3740"
		}
		out[num] = a
	}
	return out, rows.Err()
}

// AccountVAT is an account's VAT box setting, for the account page.
type AccountVAT struct {
	Explicit bool   // set on the account; otherwise the default applies
	Box      string // effective box, "" for none
	Default  string // the default box, "" for none
}

// AccountVATBox returns an account's VAT box setting.
func (s *Store) AccountVATBox(ctx context.Context, companyID int64, number string) (AccountVAT, error) {
	var box sql.NullString
	var code, kp string
	err := s.db.QueryRowContext(ctx, `
SELECT a.vat_box, COALESCE(t.vat_code, ''), c.kp_type
  FROM account a JOIN company c ON c.id = a.company_id
  LEFT JOIN template_account t ON t.template_id = c.template_id AND t.number = a.number
 WHERE a.company_id = ? AND a.number = ?`, companyID, number).Scan(&box, &code, &kp)
	if err != nil {
		return AccountVAT{}, err
	}
	v := AccountVAT{Default: DefaultVATBox(number, code, kp)}
	v.Box, v.Explicit = v.Default, box.Valid
	if box.Valid {
		v.Box = box.String
	}
	return v, nil
}

// ValidVATChoice reports whether SetAccountVATBox accepts the value.
func ValidVATChoice(box string) bool {
	_, ok := vatBox(box)
	return ok || box == "default" || box == "none" || box == ""
}

// SetAccountVATBox sets an account's VAT box: "default" to use the default,
// "none" for no box, or a box code.
func (s *Store) SetAccountVATBox(ctx context.Context, companyID int64, number, box string) error {
	var v any
	switch box {
	case "default", "":
		v = nil
	case "none":
		v = ""
	default:
		if _, ok := vatBox(box); !ok {
			return invalid("Okänd momsruta %q", box)
		}
		v = box
	}
	res, err := s.db.ExecContext(ctx, `UPDATE account SET vat_box=? WHERE company_id=? AND number=?`, v, companyID, number)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return invalid("Konto %s finns inte", number)
	}
	return nil
}

// VATAccountAmount is one account's contribution to a box.
type VATAccountAmount struct {
	Account, Name string
	Amount        money.Ore // in the box's direction
}

// VATBoxAmount is one box of the report.
type VATBoxAmount struct {
	VATBox
	Exact    money.Ore // sum of the accounts, in öre
	Kronor   int64     // as reported: whole kronor, öre dropped
	Accounts []VATAccountAmount
}

// VATLine is a line of the settlement voucher that the report proposes.
type VATLine struct {
	Account, Name string
	Amount        money.Ore // debit positive
}

// ExcludedVoucher is a voucher of the period that the report leaves out.
type ExcludedVoucher struct {
	ID          int64
	Label, Date string
	Text        string
}

// VATReport is the VAT return for a period.
type VATReport struct {
	Year     FiscalYear
	From, To string
	Boxes    []VATBoxAmount // in form order, all boxes
	// Box49 is the VAT to pay (positive) or to get back (negative), whole
	// kronor: the output VAT boxes minus box 48.
	Box49 int64
	// Excluded are VAT settlements in the period: their reversal of the VAT
	// accounts must not count.
	Excluded []ExcludedVoucher
	// Settlement is the voucher that would settle the period (empty if there
	// is nothing to settle); SettleErr says why it cannot be booked.
	Settlement []VATLine
	SettleErr  string
	Settled    []ExcludedVoucher // settlements already booked for an overlapping period
}

// Section returns the boxes of one section, for the template.
func (r VATReport) Section(code string) []VATBoxAmount {
	var out []VATBoxAmount
	for _, b := range r.Boxes {
		if b.Section == code {
			out = append(out, b)
		}
	}
	return out
}

func validPeriod(fy FiscalYear, from, to string) error {
	for _, d := range []string{from, to} {
		if _, err := time.Parse("2006-01-02", d); err != nil {
			return invalid("Ogiltigt datum %q", d)
		}
	}
	if from > to {
		return invalid("Periodens början ligger efter dess slut")
	}
	if from < fy.Start || to > fy.End {
		return invalid("Perioden %s – %s ligger utanför räkenskapsåret %s – %s", from, to, fy.Start, fy.End)
	}
	return nil
}

// VATReport computes the VAT return for from..to (inclusive) in a fiscal year.
func (s *Store) VATReport(ctx context.Context, companyID, yearID int64, from, to string) (VATReport, error) {
	return vatReport(ctx, s.db, companyID, yearID, from, to)
}

func vatReport(ctx context.Context, q dbtx, companyID, yearID int64, from, to string) (VATReport, error) {
	r := VATReport{From: from, To: to}
	fy, err := fiscalYear(ctx, q, companyID, yearID)
	if err != nil {
		return r, err
	}
	r.Year = fy
	if err := validPeriod(fy, from, to); err != nil {
		return r, err
	}
	accts, err := vatAccounts(ctx, q, companyID)
	if err != nil {
		return r, err
	}

	// Vouchers booked as settlements here, and corrections of them.
	registered := map[int64]bool{}
	rows, err := q.QueryContext(ctx, `
SELECT s.voucher_id FROM vat_settlement s WHERE s.company_id = ?1
UNION SELECT v.id FROM voucher v JOIN vat_settlement s ON s.voucher_id = v.corrects_id WHERE s.company_id = ?1`, companyID)
	if err != nil {
		return r, err
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return r, err
		}
		registered[id] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return r, err
	}

	type vline struct {
		account string
		amount  money.Ore
	}
	type voucher struct {
		ExcludedVoucher
		lines []vline
	}
	rows, err = q.QueryContext(ctx, `
SELECT v.id, v.series || v.number, v.date, v.text, l.account, l.amount
  FROM voucher v JOIN voucher_line l ON l.voucher_id = v.id
 WHERE v.fiscal_year_id = ? AND v.date BETWEEN ? AND ?
 ORDER BY v.date, v.series, v.number, l.seq`, yearID, from, to)
	if err != nil {
		return r, err
	}
	var vs []*voucher
	byID := map[int64]*voucher{}
	for rows.Next() {
		var ev ExcludedVoucher
		var acct string
		var amt int64
		if err := rows.Scan(&ev.ID, &ev.Label, &ev.Date, &ev.Text, &acct, &amt); err != nil {
			rows.Close()
			return r, err
		}
		v := byID[ev.ID]
		if v == nil {
			v = &voucher{ExcludedVoucher: ev}
			byID[ev.ID] = v
			vs = append(vs, v)
		}
		v.lines = append(v.lines, vline{acct, money.Ore(amt)})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return r, err
	}

	// isSettlement: booked here as one, or shaped like one (a settlement
	// account plus only VAT and rounding accounts), as in imported books.
	isSettlement := func(v *voucher) bool {
		if registered[v.ID] {
			return true
		}
		settle, other := false, false
		for _, l := range v.lines {
			a := accts[l.account]
			switch {
			case a.Settlement:
				settle = true
			case a.Rounding:
			case a.Box != "":
				if b, _ := vatBox(a.Box); !b.Tax {
					other = true
				}
			default:
				other = true
			}
		}
		return settle && !other
	}

	sums := map[string]money.Ore{} // per account, debit positive
	for _, v := range vs {
		if isSettlement(v) {
			r.Excluded = append(r.Excluded, v.ExcludedVoucher)
			continue
		}
		for _, l := range v.lines {
			if accts[l.account].Box != "" {
				sums[l.account] += l.amount
			}
		}
	}

	byBox := map[string][]string{}
	for num := range sums {
		box := accts[num].Box
		byBox[box] = append(byBox[box], num)
	}
	var out, in int64
	for _, b := range VATBoxes {
		ba := VATBoxAmount{VATBox: b}
		nums := byBox[b.Code]
		sort.Strings(nums)
		for _, num := range nums {
			amt := sums[num]
			if !b.Debit {
				amt = -amt
			}
			if amt == 0 {
				continue
			}
			ba.Exact += amt
			ba.Accounts = append(ba.Accounts, VATAccountAmount{num, accts[num].Name, amt})
		}
		ba.Kronor = int64(ba.Exact) / 100 // öre are dropped, towards zero
		switch {
		case b.Code == "48":
			in += ba.Kronor
		case b.Tax:
			out += ba.Kronor
		}
		r.Boxes = append(r.Boxes, ba)
	}
	r.Box49 = out - in

	r.Settlement, r.SettleErr = settlementLines(r, accts, sums)

	srows, err := q.QueryContext(ctx, `
SELECT v.id, v.series || v.number, v.date, v.text
  FROM vat_settlement s JOIN voucher v ON v.id = s.voucher_id
 WHERE s.company_id = ? AND s.start_date <= ? AND s.end_date >= ?
   AND NOT EXISTS (SELECT 1 FROM voucher c WHERE c.corrects_id = v.id)
 ORDER BY v.date`, companyID, to, from)
	if err != nil {
		return r, err
	}
	defer srows.Close()
	for srows.Next() {
		var ev ExcludedVoucher
		if err := srows.Scan(&ev.ID, &ev.Label, &ev.Date, &ev.Text); err != nil {
			return r, err
		}
		r.Settled = append(r.Settled, ev)
	}
	if len(r.Settled) > 0 && r.SettleErr == "" {
		r.SettleErr = fmt.Sprintf("Perioden överlappar en redan bokförd momsavräkning (%s)", r.Settled[0].Label)
	}
	return r, srows.Err()
}

// settlementLines builds the settlement voucher: every VAT account (the
// boxes that hold tax) is zeroed for the period, and the net goes to the
// settlement account (2650). The settlement account gets the reported whole
// kronor of box 49; the öre difference goes to the rounding account (3740)
// if there is one, else to the settlement account too.
func settlementLines(r VATReport, accts map[string]vatAccount, sums map[string]money.Ore) ([]VATLine, string) {
	var lines []VATLine
	var total money.Ore
	nums := make([]string, 0, len(sums))
	for n := range sums {
		nums = append(nums, n)
	}
	sort.Strings(nums)
	for _, n := range nums {
		b, _ := vatBox(accts[n].Box)
		if !b.Tax || sums[n] == 0 {
			continue
		}
		lines = append(lines, VATLine{n, accts[n].Name, -sums[n]})
		total += sums[n]
	}
	if len(lines) == 0 {
		return nil, "Det finns ingen moms att avräkna för perioden"
	}
	settle, round := settlementAccount(accts), roundingAccount(accts)
	if settle == "" {
		return nil, "Redovisningskontot för moms (2650) finns varken i kontoplanen eller mallen"
	}
	payable := money.Ore(-r.Box49 * 100) // credit when VAT is to be paid
	diff := total - payable
	if round == "" {
		payable, diff = total, 0
	}
	if payable != 0 {
		lines = append(lines, VATLine{settle, accts[settle].Name, payable})
	}
	if diff != 0 {
		lines = append(lines, VATLine{round, accts[round].Name, diff})
	}
	return lines, ""
}

// settlementAccount picks the enabled VAT settlement account: 2650 in BAS,
// else one marked R2 in the template.
func settlementAccount(accts map[string]vatAccount) string {
	if a, ok := accts["2650"]; ok && a.Settlement {
		return "2650"
	}
	var cands []string
	for n, a := range accts {
		if a.Settlement && n != "1650" {
			cands = append(cands, n)
		}
	}
	sort.Strings(cands)
	if len(cands) > 0 {
		return cands[len(cands)-1] // R2 (liability) sorts after R1 (receivable)
	}
	return ""
}

func roundingAccount(accts map[string]vatAccount) string {
	if a, ok := accts["3740"]; ok && a.Rounding {
		return "3740"
	}
	for n, a := range accts {
		if a.Rounding {
			return n
		}
	}
	return ""
}

// BookVATSettlement books the settlement voucher of the period on the given
// date and records it, so that later reports leave it out.
func (s *Store) BookVATSettlement(ctx context.Context, companyID, yearID int64, from, to, date string) (Voucher, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Voucher{}, err
	}
	defer tx.Rollback()
	r, err := vatReport(ctx, tx, companyID, yearID, from, to)
	if err != nil {
		return Voucher{}, err
	}
	if r.SettleErr != "" {
		return Voucher{}, invalid("%s", r.SettleErr)
	}
	if date < to {
		return Voucher{}, invalid("Avräkningen kan inte dateras före periodens slut (%s)", to)
	}
	nv := NewVoucher{Series: "V", Date: date, Text: fmt.Sprintf("Momsavräkning %s – %s", from, to)}
	for _, l := range r.Settlement {
		// 2650 and 3740 may still be only in the template.
		if _, err := enableAccount(ctx, tx, companyID, l.Account); err != nil {
			return Voucher{}, err
		}
		nv.Lines = append(nv.Lines, Line{Account: l.Account, Amount: l.Amount})
	}
	v, err := addVoucher(ctx, tx, companyID, yearID, nv, 0)
	if err != nil {
		return Voucher{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO vat_settlement (voucher_id, company_id, start_date, end_date) VALUES (?,?,?,?)`,
		v.ID, companyID, from, to); err != nil {
		return Voucher{}, err
	}
	return v, tx.Commit()
}
