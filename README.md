# Fribok-go (Go rewrite of Fribok, work in progress)

A small web UI for bookkeeping, built on SQLite. The original Java application
lives in `legacy-java/` and is the reference implementation.

    go test ./...
    go run ./cmd/fribok            # http://127.0.0.1:8080, database in ./fribok.db
    ./start.sh                     # start and open the browser (desktop use)
    go build -tags desktop -o fribok-desktop ./cmd/fribok-desktop   # native window (Linux)

There is no authentication yet: keep it listening on localhost.

## Starting
`./start.sh` builds `fribok` if the binary is missing, starts it on
`127.0.0.1:8080`, waits until it responds and opens the default browser. Logs
go to `fribok.log`; Ctrl+C stops the server. Environment variables:

- `FRIBOK_PORT` (default 8080) and `FRIBOK_HOST` (default 127.0.0.1)
- `FRIBOK_DB` (default `fribok.db` next to the script) and `FRIBOK_LOG`
  (default `fribok.log` next to the script)
- `FRIBOK_NO_BROWSER=1` to skip opening a browser
- `FRIBOK_BROWSER` to choose the browser command; it receives the URL

The script works from any directory and only ever starts one server per port.
When companies already exist, the start page shows them as prominent cards;
the create/import forms are collapsed under "Lägg till företag".

## Desktop window (prototype, Linux)
`cmd/fribok-desktop` wraps the same web UI in a native window (WebKitGTK
through `webview_go`), so no browser is needed. It builds only with
`-tags desktop`, so `go vet ./...` and `go test ./...` do not need GTK.

    sudo apt install libwebkit2gtk-4.1-dev libgtk-3-dev gcc pkg-config
    go build -tags desktop -o fribok-desktop ./cmd/fribok-desktop
    ./fribok-desktop [-db file] [-debug]

- The server listens on a random port on 127.0.0.1. The first request carries
  a per-launch token and gets a cookie; any other request gets 403, so other
  local processes cannot use it.
- The database is `$XDG_DATA_HOME/fribok/fribok.db` (default
  `~/.local/share/fribok/fribok.db`) unless `-db` is given. A lock file next to
  it (`fribok.db.lock`) allows one running instance per database.
- Downloads (SIE export, PDFs, backup) open a native "Spara som" dialog, and
  Ctrl+P / `window.print()` open the native print dialog. Both are in
  `native_linux.go`, because the bare webview does neither.
- `webview_go` is unmaintained and asks for `webkit2gtk-4.0`, which newer
  distributions no longer ship. Work around it with a `webkit2gtk-4.0.pc` that
  is a copy of `webkit2gtk-4.1.pc`, in a directory on `PKG_CONFIG_PATH`.
- Not done: automatic backup before migrations, packaging (AppImage, `.deb`),
  an icon, and Windows or macOS builds (the extra work there is mostly code
  signing and per-platform download and print handling).

## Layout
- `internal/money`  amounts as integer öre (debit positive, credit negative)
- `internal/sie`    SIE 4 parser (CP437 or UTF-8) and writer (CP437)
- `internal/ledger` SQLite schema and migrations, SIE import/export and merge,
  chart templates (built-in BAS charts in `charts/`), trial balance, posting,
  correcting and locking vouchers
- `internal/report` income statement and balance sheet (BAS number ranges)
- `internal/pdf`    small A4 PDF writer (Helvetica text, tables and page breaks)
- `internal/web`    server-rendered pages (html/template), `static/` holds the
  stylesheet (light, dark and print) and the form scripts
- `cmd/fribok`, `cmd/fribok-desktop`  the web server and the native-window
  prototype

## Importing SIE files
`/` imports a SIE file as a new company. Later years are added to an existing
company with "Lägg till räkenskapsår" on its page (`POST /c/{id}/import`):

- Fiscal years the company does not have yet are added.
- A year that already has vouchers is left alone; the file's `#UB`/`#RES` for
  that year (a newer export normally repeats the previous year's closing
  balances) are ignored.
- A year that only has imported closing balances is replaced by the file's
  actual vouchers, so files can be imported in any order.
- Accounts the file uses are enabled (existing names are kept). A newly
  enabled account keeps the file's `#SRU` code; accounts the company already
  has keep their NE row.
- A year without a budget gets the file's `#PBUDGET`, also a year that is
  otherwise left alone. A year that has a budget keeps it.
- The company form (`#FTYP`), organisation number and chart type are filled
  in only when the company has none.
- Fiscal-year indexes are renumbered by date: the newest year is 0, the one
  before it -1, and so on.

An import that would duplicate vouchers in a year, or whose year boundaries
overlap an existing year, is refused as a whole. The first file must therefore
be imported from `/` (which creates the company); the rest can be added from the
company page.

Imported years are not locked automatically. To make a historical year
read-only without recalculating the next year's opening balances, use "Lås
period" instead of "Avsluta året". Closing is for the year you are actually
finishing; its preview explains that it writes the next year's opening balances
and cannot be undone.

The closing page explains in plain language how a year is customarily closed
for the company's form (aktiebolag, enskild firma, förening, handelsbolag) and
proposes the result and carry accounts for it. If the proposed accounts are not
in the company's chart (small charts such as K1 Mini lack 2068/2069 and
2098/2099) the page first asks whether to add them as equity accounts; nothing
is closed until the accounts exist and the preview has been confirmed.

Company names are unique, ignoring case and extra whitespace. Creating a
company with an existing name reopens the form with an error. Importing a SIE
file whose `#FNAMN` is already used opens a rename step with a suggestion such
as "Name (2)", so the parsed file does not have to be uploaded again.

## Chart of accounts
A chart *template* (kontoplansmall, e.g. BAS or EUBAS97) is a shared reference
list of accounts. A company enables the accounts it actually uses; only
enabled accounts can be posted to and appear in reports and SIE export. An
enabled account that is not in the template is a *custom* account.

- Built-in templates are created on startup and cannot be deleted: BAS 2026,
  BAS 2018 K1 and K1 Mini from <https://www.bas.se/kontoplaner/>, and the old
  charts the Java version shipped with (BAS96, Bas2006, Bas2007 K1, with their
  VAT and SRU codes). New companies get BAS 2026 preselected. See
  `internal/ledger/charts/README.md`.
- A SIE import turns the file's `#KONTO` list into a template (named after
  `#KPTYP`, reused if it exists) and enables only the accounts the file uses
  (postings or `#IB`/`#UB`/`#RES`).
- Templates can also be imported on their own from a SIE file (`/templates`).
- On the chart page, tick accounts to enable them; "only enabled" and search
  filters narrow the list, and "Aktivera alla som visas" enables the filtered
  set. An account with postings or balances cannot be disabled.
- Closing a year enables the result accounts and 8999 from the template when
  it needs them, preferring the accounts the company already uses. A chart
  without 8999 (K1 Mini) gets it as a custom account.
- Databases from before templates are migrated: each company gets a template
  made from its existing accounts, all enabled.

## VAT (moms)
`/c/{id}/vat` shows the VAT return (momsdeklaration, boxes 05–62) for the whole
fiscal year, a quarter, a month or any dates inside the year, in whole kronor
with the accounts behind each box. Box 49 is the output VAT boxes minus box 48.

- Each account has a VAT box, set on the account page. By default it comes
  from the template's VAT code (the old Java charts carry them) or else from
  the BAS number (2611 → 10, 2641 → 48, 3001 → 05, 4535 → 21, …; see
  `basVATBoxes` in `internal/ledger/vat.go`). BAS95/BAS96 charts get no
  number-based defaults.
- "Bokför momsavräkning" books the settlement for the period: it zeroes the
  period's VAT accounts against 2650, with box 49's whole kronor on 2650 and
  the öre difference on 3740 (both enabled from the template if needed). The
  date must be on or after the period end, and a period can only be settled
  once (unless the settlement is corrected or deleted).
- Settlements are left out of the report: those booked here, their
  corrections, and vouchers shaped like one (a settlement account such as
  2650 or 1650 with only VAT and rounding accounts), as in imported books.

## NE appendix and simplified year-end (enskild firma)
`/c/{id}/ne` (in the top bar for an enskild firma) shows the NE appendix of
the income tax return for a fiscal year: balance sheet B1–B16 and income
statement R1–R11 in whole kronor, with each row's SRU code and the accounts
behind it. For a simplified year-end (förenklat årsbokslut, K1) the same page
is the year-end accounts, with disclosures U1–U4 and a signature line for
printing.

- Accounts are mapped by BAS's two tables (bas.se, 2023): the interval
  table for an ordinary year-end, and the K1 table for a simplified one (tax
  liabilities on B14, all of 20xx in equity, grants VAT-exempt). The
  simplified one is the default on the K1 charts and can be switched on the
  page. See `internal/ledger/ne.go`.
- Where BAS leaves a choice, the page asks for a check: 30xx–37xx and 39xx
  go to R1 or R2 by the account's VAT box (05–08 taxed, 35–42 exempt; R1
  without a box), and some write-downs to R9 or R10. Financial accounts such
  as 833x go to R4 or R8 by whether the balance is an income or a cost.
- An account's row can be set on the account page. It is stored as the SRU
  code, read from and written to SIE (`#SRU`); for an enskild firma the
  export also writes the default codes. Old BAS95/96 charts get no defaults.
- The result not yet booked against equity is included in B10, so the page
  works before the year is closed. The page warns when accounts with a
  balance have no row, or when the two sides of the balance sheet differ.
- Not done: the SRU upload file for Skatteverket (`INFO.SRU`,
  `BLANKETTER.SRU`). The tax adjustments R12 onwards are filled in directly
  in the return.

## Keyboard shortcuts
The menu uses single-letter shortcuts: Kontoplan K, Verifikationer V, Huvudbok
H, Saldobalans S, Resultaträkning R, Balansräkning B, Moms M, (for an
enskild firma) NE E and Inställningar I, the company page. On the start page
F opens Företag and K opens Kontoplansmallar, and on Verifikationer N opens "Ny
verifikation". Alt+Shift+letter also works as a fallback (plain Alt+letter is
reserved by browser menus). The shortcuts are shown as small hints next to the
links and are ignored while typing in a field or editor, or while focus is
inside a form, so they cannot interrupt a half-entered voucher.

## Voucher form keyboard
Focus starts in the date field. Enter moves to the next field (Ctrl+Enter
books). In an account field, Enter also fills in the amount that balances the
voucher in the opposite column (after a debit of 200 the next row gets a
credit of 200). Enter in a debit field skips the credit column. Enter or Tab
in the last field of the last row adds a row; the form starts with four.
Account fields suggest accounts, best match first (number, then name start,
then a word start, then anywhere), with the first suggestion preselected for
Tab or Enter. The scripts are in `internal/web/static/`; their logic is
tested through a JS engine in `picker_test.go`.

## Bookkeeping rules enforced
- Vouchers must balance, have at least two lines, use known accounts and a
  date inside the chosen fiscal year.
- Numbers are gap-free per fiscal year and series.
- A posted voucher is never edited or deleted. A mistake is fixed with a
  correction voucher that reverses it (linked to the original, voucher can be
  corrected once), followed by a new voucher.
- Closing a year (`/c/{id}/close`, with a preview that runs the same code and
  rolls back): books any result not yet booked as voucher BS1 (8999 against
  the result account), creates the next fiscal year if missing, writes its
  opening balances (the result account's balance moves to the carry account)
  and locks the closed year completely. The proposed accounts follow the
  company form (set on the company page, kept as SIE `#FTYP`):

  | Company form | Result | Carried to |
  |---|---|---|
  | Aktiebolag, ekonomisk förening, others | 2099 (BAS96 2999) | 2098 or 2091 (BAS96 2997) |
  | Ideell förening, stiftelse, trossamfund | 2069 | 2068 or 2067 |
  | Enskild firma | 2019 (BAS96 2919; K1 Mini 2010) | 2010 (BAS96 2910) |
  | Handelsbolag, kommanditbolag | entered by hand (divided per partner) | |
  | Not set | 2099 or 2069 | 2098 or 2091 |

  For an enskild firma the owner's other equity accounts in the carry
  account's group of ten (withdrawals 2011–2013, deposits 2017–2018) are also
  moved into 2010 in the opening balances.
- Deleting a voucher is a narrow exception, for undoing a slip: only the most
  recently posted voucher of the company, never in a locked period. Its number
  is reused by the next voucher so numbering stays gap-free.
- A period can be locked up to a date; the lock can move forward, never back.
- Schema changes go in `migrations` in `internal/ledger/ledger.go`
  (`schema.sql` is version 0 and is not edited).

## Budget
Each fiscal year can have a budget (`/c/{id}/budget`, "budget" on the
company page or the link under the income statement): one amount per
income or cost account for the whole year, typed with income and costs
both positive. It is stored per month, spread evenly with the remaining öre
in the last month, and saving the same yearly amount again keeps the
monthly figures (an imported distribution, for instance). With no budget
yet and a previous year present, the form suggests last year's actual
figures rounded to whole kronor; nothing is saved until "Spara".

When the year has a budget, the income statement gets three more columns:
the budget, the difference (actual minus budget, so negative is worse than
budgeted) and the actual amount as a percentage of the budget. The budget
is exported and imported as SIE `#PBUDGET`; budgets per object (result unit
or project) in an imported file are skipped. Monthly figures cannot be
edited one by one, and the income statement covers the whole year, so
there is no budget for part of a year yet.

## Opening balances
A company's first year in Fribok-go can be given opening balances by hand
(`/c/{id}/opening`, "ingående balanser" on the company page), for books that
move over from paper or another program. Only balance sheet accounts are
accepted, each once, and debit must equal credit. The form closes once any
part of the year is locked; later years always get their opening balances
from the closing of the year before. Imported SIE files bring their own
`#IB`.

## Backup
All companies live in one SQLite file (`fribok.db`, or the file given with
`-db`). Swedish law requires keeping the books for seven years. The start
page has "Ladda ner säkerhetskopia" (`GET /backup`), which writes a
consistent copy with `VACUUM INTO` while the server keeps running, and
downloads it as `fribok-YYYY-MM-DD.db`. To restore, stop the server and
start it again with `-db` pointing at the copy (or copy it over
`fribok.db`). Older copies are upgraded by the migrations when opened.

## Tests
The ledger and web tests import any `*.se` file placed in `test_files/`
(git-ignored, since it is real accounting data) and check the computed
closing balances against the file's own `#UB`/`#RES` records.

## Pages
Companies (create new from a template, or import SIE; add later years from the
company page; company form; removing a company after a confirmation page, which
deletes its fiscal years, accounts and vouchers), chart templates, chart of
accounts (enable/disable from the template, custom accounts, rename, VAT box,
NE row), vouchers (enter, correct), general ledger, trial balance, income
statement and balance sheet (both with the previous year alongside; the income
statement also with the budget), budget, opening balances for the first year,
VAT report and settlement, NE appendix and simplified year-end, year-end
closing, period locks, SIE export and backup download.

The four report pages have a "Ladda ner PDF" link (`income.pdf`, `balance.pdf`,
`trial.pdf` and `ledger.pdf`). The PDFs are A4 with Helvetica and WinAnsi text,
a ledger download keeps the account range filter, and the income statement PDF
has the budget columns when the year has a budget. The VAT, NE, budget and
opening balance pages have no PDF; print them from the browser.

Years that are known only from imported closing balances (`#UB`/`#RES` of a
year without vouchers in the file) are shown in the reports and re-exported,
but cannot be posted to or closed.

## Not done yet
Journal report, a VAT upload file for Skatteverket (eSKD XML), an SRU upload
file for the NE appendix, a VAT control report (output VAT against the sales in
boxes 05–08, VAT accounts without a box), copying the enabled set from another
company, SIE dimensions/objects, authentication, PDFs of the VAT, NE and budget
pages.
