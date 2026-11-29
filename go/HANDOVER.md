# Handover: Fribok Go rewrite

Status as of 2026-11-29 (last commit `0518740`, VAT report and settlement).
Read `README.md` first for how the app works and which rules it enforces.
This document covers what is left to do and in which order.

## Goal
The first goal is a program you can use to keep the books of a **förening**
(ideell förening) or an **enskild firma**. Matching everything the Java
version does (`../src/main/java`) is a possible later goal, but nobody has
decided on it yet. Most of the Java version's size is invoicing, purchasing
and stock (see "Matching the Java version" below), and plain bookkeeping
doesn't need any of that.

## What works today
- Companies created from a chart template or imported from SIE 4. There are
  ten built-in BAS charts: BAS 2026, K1 2018, K1 Mini and the old Java charts.
- Chart of accounts: enable accounts from the template, add custom accounts,
  rename accounts, set an account's VAT box.
- Vouchers: entry form with keyboard handling, correction vouchers, deleting
  the latest voucher (kept in a log), gap-free numbering per series, and
  period locks.
- Reports: vouchers in date order (grundbok), general ledger (huvudbok),
  trial balance, and income statement and balance sheet with the previous
  year alongside. Print them from the browser; print styles are included.
- VAT: the VAT return boxes per period, and booking the VAT settlement
  against 2650.
- Year-end closing with a preview, opening balances for the next year, and a
  lock on the closed year.
- SIE 4 export.

## Part 1: usable for a förening and an enskild firma
In priority order.

### 1. Year-end closing by company type (most important, small)
`DefaultCloseAccounts` in `internal/ledger/close.go` (lines 80–83) chooses
the result account from `2099, 2069` and the carry-forward account from
`2098, 2091`, independently and in that order. On BAS 2026 all four accounts
exist, so a company that hasn't used 2069 gets the AB accounts 2099 → 2098.
The user can type other accounts on the closing page, but has to know which
ones are right.

| Type | Result account | Carried forward to |
|---|---|---|
| Aktiebolag | 2099 | 2098 (later moved to 2091 when the AGM decides) |
| Förening | 2069 Årets resultat | 2068 Överskott från föregående år, or 2067 Balanserat överskott |
| Enskild firma | 2019 Årets resultat | 2010 Eget kapital, see below |

Closing an enskild firma takes one more step: in the new year's opening
balances, 2019 and the year's withdrawals and deposits (2011, 2013, 2017,
2018) are moved into 2010. The Go version doesn't do this today.

Suggested approach: add a company type column (migration in
`internal/ledger/ledger.go`) and a choice on the company forms. Have the
closing defaults and the opening balance move depend on it. Old charts use
other numbers: BAS96 uses 2999/2919/2929…, and K1 enskild uses 2019/2010.
Detect those from the template, or let the user set them once per company.

### 2. NE-bilaga for an enskild firma (moderate)
The income tax return of an enskild firma needs the NE appendix: the totals
of the income statement and balance sheet per NE field (R1–R48, B1–B16). The
chart templates already store SRU codes (`template_account.sru`), so this
needs:
- a page that sums the year per SRU code, laid out like the NE form;
- an SRU file export (`INFO.SRU` and `BLANKETTER.SRU`) that can be uploaded
  to Skatteverket;
- an editable SRU code per account, like the VAT box (see
  `SetAccountVATBox` in `internal/ledger/vat.go` for the pattern).

Also missing for parity: the Go SIE parser skips `#SRU` on import and the
export doesn't write it (`internal/sie/sie.go:254`). The Java version does
both (`SIEEntrySRU.java`).

### 3. Simplified year-end accounts (förenklat årsbokslut, K1)
An enskild firma with a turnover under 3 million kronor may close with
simplified year-end accounts. The layout is close to the NE fields, so it
can probably share the page from item 2. The Java version has
`SSSimpleStatementPrinter.java`, which can serve as a reference.

### 4. Backup
All data is one SQLite file (`fribok.db`), and it has to be kept for seven
years. Add a "Ladda ner säkerhetskopia" link, using `VACUUM INTO` to write a
consistent copy, plus a short note in the README.

### 5. Budget for a förening (nice to have)
Many föreningar present a budget at the annual meeting and compare it with
the result. A budget per account per year, plus a budget column on the
income statement, covers most of this. The Java version has
`gui/budget` and `SSBudgetPrinter.java`.

### 6. Opening balances for the first year (small)
A company that moves over from paper has no way to enter opening balances,
except as an ordinary voucher. The Java version has
`gui/accountingyear/SSStartingAmountFrame.java`. A form that writes the
opening balances of a year that has no previous year would cover it.

After item 1, the program is usable for a förening. After items 1–3 it is
usable for an enskild firma.

## Part 2: other open items in the bookkeeping part
These are also listed under "Not done yet" in `README.md`.
- **Journal report**: a printable list of vouchers (`SSVoucherListPrinter`).
  The Verifikationer page covers most of it today.
- **VAT control report**: output VAT checked against the sales in boxes
  05–08, and VAT accounts that have no box (`SSVATControl2015Printer`).
- **VAT upload file (eSKD XML)** for Skatteverket. The Java version doesn't
  have this.
- **Result units and projects**, which are SIE dimensions and objects
  (`#DIM`, `#OBJEKT`): tags on voucher lines and a result per unit or
  project (`gui/resultunit`, `gui/project`, `SSResultUnitResultPrinter`,
  `SSProjectResultPrinter`).
- **Quarter report**: the income statement per period
  (`SSQuarterReportPrinter`).
- **Voucher templates** (`gui/vouchertemplate`) and **automatic
  distribution** (`gui/autodist`), which splits one amount by fixed shares.
- **Own report layouts** (`gui/ownreport`).
- **Excel import and export** of the chart of accounts, vouchers and voucher
  templates (`importexport/excel`).
- **Smaller items**: copying the enabled accounts from another company,
  merging a second SIE file into an existing company, and PDF output (the
  browser's print function works for now).
- **Authentication**: there is none, so keep the server on localhost. The
  Java version is a desktop app and never had a login, but a web app needs
  one before it listens anywhere else.

## Part 3: matching the Java version (invoicing, purchasing, stock)
These are large modules that a förening or a small enskild firma usually
handles with a separate invoicing tool, or by hand. Decide whether
Fribok-Go should cover them before starting on any.

- **Sales**: customers, quotes, orders, invoices, credit invoices, periodic
  invoices, outgoing deliveries, incoming payments, customer claims and
  accounts receivable, the invoice and payment journals, sales reports, and
  Bankgiro BgMax import (`gui/customer`, `tender`, `order`, `invoice`,
  `creditinvoice`, `periodicinvoice`, `outdelivery`, `inpayment`,
  `importexport/bgmax`, `print/report/journals`).
- **Purchasing**: suppliers, purchase orders, purchase suggestions,
  incoming deliveries, supplier invoices and credit invoices, outgoing
  payments, supplier debt and accounts payable, the supplier journals, and
  Bankgiro supplier payment files (`gui/supplier*`, `purchaseorder`,
  `purchasesuggestion`, `indelivery`, `outpayment`,
  `importexport/supplierpayments`).
- **Products and stock**: products, inventory counts, stock value and stock
  account reports, purchase and sales value (`gui/product`, `inventory`),
  and XML import and export of orders (`importexport/xml`).

A rough estimate: these modules would make the Go codebase two to three
times its current size.

## Caveats
- **VAT box mapping**: the BAS-number-to-box defaults (`basVATBoxes` in
  `internal/ledger/vat.go`) are my own reading of the BAS 2026 account names
  and the current VAT return. There is no official table. Check them against
  one real VAT return before relying on them.
- **Imported settlements**: a VAT settlement in imported books is recognised
  by its shape: a settlement account (2650 or 1650), and otherwise only VAT
  accounts and the rounding account. This works for normal settlements but is
  a heuristic.
- **Testing on real books**: the VAT report and closing are tested on made-up
  data. Placing real SIE files in `../test_files/` (git-ignored) adds them to
  the test run.
- **BAS charts**: bas.se publishes them without a stated license for
  redistribution. Consider asking info@bas.se before a public release.

## Working conventions
- Schema changes go in `migrations` in `internal/ledger/ledger.go`. Never
  edit `schema.sql`.
- Amounts are integer öre (`internal/money`), debit positive.
  `money.Format` uses U+00A0 (non-breaking space) as the thousands separator,
  so tests write it as ` `.
- Validation errors are Swedish user messages, returned as invalid errors.
  In tests, check them with `wantInvalid`; the web layer shows them with
  status 422.
- Tests: `go vet ./... && go test ./...`. Web tests use `newClient`,
  `c.get`, `c.post`, `c.store` and `c.templateID(name)`.
- Commit subjects start with "Go rewrite: ", followed by a blank line and a
  wrapped body.
