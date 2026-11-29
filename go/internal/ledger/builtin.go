package ledger

import (
	"bufio"
	"context"
	"embed"
	"fmt"
	"strings"
)

// Built-in chart templates, embedded from charts/*.tsv (see charts/README.md
// for where they come from and how they were converted). They are created on
// startup when missing and cannot be deleted.

//go:embed charts/*.tsv
var chartFS embed.FS

// builtinCharts lists the embedded files in the order they are shown: the
// current BAS chart first, then the K1 charts, then the old charts that the
// Java application shipped with.
var builtinCharts = []string{
	"bas2026.tsv",
	"bas2018-k1.tsv",
	"bas2018-k1-mini.tsv",
	"bas2007-k1-enskild.tsv",
	"bas2006-ab-ef.tsv",
	"bas2006-enskild.tsv",
	"bas2006-hb-kb.tsv",
	"bas96-ab-ef.tsv",
	"bas96-enskild.tsv",
	"bas96-hb-kb.tsv",
}

type chartAccount struct {
	Number, Name, VATCode, SRU string
}

type builtinChart struct {
	Name, KPType, Source string
	Accounts             []chartAccount
}

// parseChart reads a chart file: "# key<TAB>value" header lines (namn, typ,
// källa), then one account per line: number, name, VAT code, SRU code.
func parseChart(file string) (builtinChart, error) {
	var c builtinChart
	f, err := chartFS.Open("charts/" + file)
	if err != nil {
		return c, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if strings.HasPrefix(line, "#") {
			if len(fields) < 2 {
				continue
			}
			switch strings.TrimSpace(strings.TrimPrefix(fields[0], "#")) {
			case "namn":
				c.Name = fields[1]
			case "typ":
				c.KPType = fields[1]
			case "källa":
				c.Source = fields[1]
			}
			continue
		}
		if len(fields) != 4 || fields[0] == "" || fields[1] == "" {
			return c, fmt.Errorf("%s:%d: want number, name, VAT code and SRU", file, n)
		}
		c.Accounts = append(c.Accounts, chartAccount{fields[0], fields[1], fields[2], fields[3]})
	}
	if err := sc.Err(); err != nil {
		return c, err
	}
	if c.Name == "" || len(c.Accounts) == 0 {
		return c, fmt.Errorf("%s: no name or no accounts", file)
	}
	return c, nil
}

// seedBuiltinTemplates creates the built-in templates that do not exist yet.
// A template is matched by name; if the user already has a template of that
// name that is not built in, the built-in one is skipped.
func (s *Store) seedBuiltinTemplates(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, file := range builtinCharts {
		c, err := parseChart(file)
		if err != nil {
			return err
		}
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM chart_template WHERE name=?`, c.Name).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			continue
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO chart_template (name, kp_type, builtin) VALUES (?,?,?)`,
			c.Name, c.KPType, i+1)
		if err != nil {
			return err
		}
		id, _ := res.LastInsertId()
		stmt, err := tx.PrepareContext(ctx,
			`INSERT INTO template_account (template_id, number, name, type, vat_code, sru) VALUES (?,?,?,?,?,?)`)
		if err != nil {
			return err
		}
		for _, a := range c.Accounts {
			typ := accountTypeOf(a.Number, "")
			if _, err := stmt.ExecContext(ctx, id, a.Number, a.Name, typ, a.VATCode, a.SRU); err != nil {
				stmt.Close()
				return fmt.Errorf("%s: account %s: %w", file, a.Number, err)
			}
		}
		stmt.Close()
	}
	return tx.Commit()
}
