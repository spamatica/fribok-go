# Handover: Fribok Go rewrite

Status as of 2026-11-30, after merging the `go-improvements` branch and
extending its SIE merge. Read `README.md` first for how the app works and
which rules it enforces. This document covers what is left to do and in
which order.

## Goal
The first goal is a program you can use to keep the books of a **förening**
(ideell förening) or an **enskild firma**. Matching everything the Java
version does (`legacy-java/src/main/java`) is a possible later goal, but nobody has
decided on it yet. Most of the Java version's size is invoicing, purchasing
and stock (see "Matching the Java version" below), and plain bookkeeping
doesn't need any of that.

## What works today
- Companies created from a chart template or imported from SIE 4, with a
  company form (SIE `#FTYP`). There are ten built-in BAS charts: BAS 2026,
  K1 2018, K1 Mini and the old Java charts. Company names are unique, and an
  import with a name that is taken asks for a new one. A company can be
  deleted after a confirmation page.
- Later years merged into an existing company from further SIE files.
- Chart of accounts: enable accounts from the template, add custom accounts,
  rename accounts, set an account's VAT box and NE row.
- Vouchers: entry form with keyboard handling, correction vouchers, deleting
  the latest voucher (nothing is kept of it), gap-free numbering per series,
  and period locks.
- Reports: vouchers in date order (grundbok), general ledger (huvudbok),
  trial balance, and income statement and balance sheet with the previous
  year alongside (the income statement also with the budget). These four
  have a PDF download; the other pages are printed from the browser.
- VAT: the VAT return boxes per period, and booking the VAT settlement
  against 2650.
- NE appendix and simplified year-end for an enskild firma.
- Budget per year, and opening balances for the first year.
- Year-end closing by company form with a preview, opening balances for the
  next year, and a lock on the closed year.
- SIE 4 export, backup download, keyboard shortcuts in the menu, and
  `start.sh` for desktop use.

## Part 1: usable for a förening and an enskild firma
In priority order.

### 1. Year-end closing by company type (done)
Done after this document was first written: the company form (SIE `#FTYP`)
is set on the company page and decides the proposed closing accounts. For an
enskild firma, the withdrawals and deposits are moved into 2010. See
"Bookkeeping rules enforced" in `README.md` and `internal/ledger/companytype.go`.
Still open: handelsbolag and kommanditbolag, where the result has to be
divided between the partners (2019, 2029 …). Today the user books that
division by hand and enters the accounts.

### 2. NE-bilaga for an enskild firma (mostly done)
Done: the NE page (`/c/{id}/ne`), an NE row per account (stored as the SRU
code), and SIE `#SRU` import and export. See the NE section in `README.md`
and `internal/ledger/ne.go`. The mapping follows BAS's two tables, which
were fetched from bas.se as PDFs: `NE_K1-201002.pdf` (simplified year-end)
and `NE_EJ_K1-Intervall-231002.pdf` (ordinary year-end). Check for newer
versions on bas.se now and then.

Still open: the SRU upload file (`INFO.SRU` and `BLANKETTER.SRU`, described
in Skatteverket's SKV 269). It was left out because the form block names
change every year and couldn't be checked here. Most people type the NE
amounts into Skatteverket's e-service instead.

### 3. Simplified year-end accounts (done)
The NE page doubles as the simplified year-end accounts (förenklat
årsbokslut) when that is chosen on the page. It is the default on the K1
charts, and the page then has the U1–U4 disclosures and a signature line.

### 4. Backup (done)
"Ladda ner säkerhetskopia" on the start page downloads a copy of the whole
database, written with `VACUUM INTO`. See "Backup" in `README.md`.

### 5. Budget (done)
A yearly budget per account, spread evenly over the months, with budget,
difference and percentage columns on the income statement and SIE
`#PBUDGET`. See "Budget" in `README.md`. Still open from the Java version:
editing single months, the printed budget report per month
(`SSBudgetPrinter`), and a budget for part of the year (which needs an
income statement for a date range first).

### 6. Opening balances for the first year (done)
`/c/{id}/opening` takes the opening balances of a company's first year until
any part of it is locked. See "Opening balances" in `README.md`.

With items 1–6 done, the program is usable for a förening and for an
enskild firma (the NE amounts are typed into Skatteverket's e-service).

## Part 2: other open items in the bookkeeping part
`README.md`'s "Not done yet" has the shorter list of these.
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
- **Smaller items**: copying the enabled accounts from another company, and
  PDFs of the VAT, NE, budget and opening balance pages (only the four
  reports have one; the rest use the browser's print function).
- **Authentication**: there is none, so keep the server on localhost. The
  Java version is a desktop app and never had a login, but a web app needs
  one before it listens anywhere else.

## Desktop application (prototype on branch `desktop-webview`)
A standalone Linux window around the web UI, in `cmd/fribok-desktop`
(see "Desktop window" in `README.md`). Tested by hand: the window, SIE
upload, keyboard shortcuts, the save dialog for downloads and the print
dialog all work. Not tested: dark mode and the print stylesheet in the
webview.

Still open:
- `webview_go` is unmaintained and hardcodes WebKitGTK 4.0; it builds here
  only with a `pkg-config` shim to 4.1. Replace it with a maintained fork or
  our own thin cgo wrapper before a release.
- Take an automatic backup before migrations run, since an installed app
  makes in-place upgrades matter (see "Working conventions").
- Packaging (AppImage or `.deb`), icon and desktop entry.
- Windows and macOS: the same approach works, but needs code signing and
  per-platform download and print handling (`native_linux.go` is Linux-only).
- Pages without a PDF (VAT, NE, budget, opening balances) rely on the print
  dialog's "Print to File".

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
  data. Placing real SIE files in `test_files/` (git-ignored) adds them to
  the test run.
- **BAS charts**: bas.se publishes them without a stated license for
  redistribution. Consider asking info@bas.se before a public release.
- **Databases from the `go-improvements` branch alone**: that branch added
  its migration (dropping `deleted_voucher`) at the position where this
  branch's migrations now start. A database created by a build of that
  branch before the merge would skip the template, VAT, company form, NE and
  budget migrations. None existed when the branches were merged. If one
  turns up, export it as SIE and import it into a fresh database (see the
  note on old databases under "Working conventions").
- **SIE merge**: accounts the company already has keep their NE row even
  when the merged file has another `#SRU`, and a year that has a budget
  keeps it even when the file's budget differs.

## Working conventions
- Schema changes go in `migrations` in `internal/ledger/ledger.go`. Never
  edit `schema.sql`.
- Until the first versioned release, keeping old databases working is not a
  requirement while development is this active. Data is moved between
  versions by exporting and importing SIE. Migrations still have to work
  from an empty database. Upgrading databases in place starts to matter with
  the first release.
- Amounts are integer öre (`internal/money`), debit positive.
  `money.Format` uses U+00A0 (non-breaking space) as the thousands separator,
  so tests write it as ` `.
- Validation errors are Swedish user messages, returned as invalid errors.
  In tests, check them with `wantInvalid`; the web layer shows them with
  status 422.
- Tests: `go vet ./... && go test ./...`. Web tests use `newClient`,
  `c.get`, `c.post`, `c.store`, `c.templateID(name)`, `c.importSmall()`,
  `c.postSIE(path, file)` and `c.pdf(path)`. In PDF bytes the non-breaking
  space is the WinAnsi byte `\xa0`.
- Company names are unique, so a test that exports a company and imports it
  again into the same store has to rename it first.
- Commit subjects start with "Go rewrite: ", followed by a blank line and a
  wrapped body.
