# Built-in chart templates

Each `.tsv` file is one chart template, embedded into the program and created
on startup (see `../builtin.go`). Format: `# namn`, `# typ` (the SIE `#KPTYP`)
and `# källa` header lines, then one account per line: number, name, VAT code
(momskod) and SRU code, separated by tabs. A new file must also be added to
`builtinCharts`.

Sources:

- `bas2026.tsv`, `bas2018-k1.tsv`, `bas2018-k1-mini.tsv`: BAS kontoplaner
  downloaded from <https://www.bas.se/kontoplaner/> (the exact file is in each
  `# källa` line). `#` markers (not for K2) are dropped. BAS 2026 lists 2087
  twice (AB and ekonomisk förening), so both names are kept. K1 Mini is the
  account list of the K1 Mini mapping table, with names from K1; a range such
  as 2610–2650 gives its main accounts (2610, 2620, ...).
- The others are the default charts that the Java version of Fribok shipped
  with (`src/main/resources/account/default/*.xls`), including their VAT and
  SRU codes.

To regenerate: convert the spreadsheets to UTF-8 CSV with LibreOffice into
`<dir>/csv` (bas.se files) and `<dir>/old` (Java files), then run
`python3 -I convert.py <dir> .`. Example for one file:

    soffice --headless --convert-to 'csv:Text - txt - csv (StarCalc):44,34,76,1,,0,false,true,false,false,false,-1' \
        --outdir <dir>/csv BAS_kontoplan_2026_v2.xlsx
