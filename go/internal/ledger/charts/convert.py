"""Converts the BAS spreadsheets (already turned into CSV by LibreOffice) into
the tab-separated chart files embedded in go/internal/ledger/charts/.

usage: python3 -I convert.py <scratch dir> <out dir>
"""
import csv, os, re, sys

scratch, out = sys.argv[1], sys.argv[2]
os.makedirs(out, exist_ok=True)


def clean(s):
    return re.sub(r"\s+", " ", s or "").strip()


def write(fname, name, kptype, source, rows):
    seen = {}
    for num, nm, vat, sru in rows:
        if num in seen:
            if seen[num][0] != nm:
                # BAS 2026 lists 2087 twice: one name for AB, one for
                # ekonomisk förening. Keep both.
                print(f"{fname}: merging {num}: {seen[num][0]!r} / {nm!r}", file=sys.stderr)
                seen[num] = (seen[num][0] + " / " + nm,) + seen[num][1:]
            continue
        seen[num] = (nm, vat, sru)
    with open(os.path.join(out, fname), "w", encoding="utf-8") as f:
        f.write(f"# namn\t{name}\n# typ\t{kptype}\n# källa\t{source}\n")
        f.write("# konto\tnamn\tmomskod\tsru\n")
        for num in sorted(seen):
            nm, vat, sru = seen[num]
            f.write(f"{num}\t{nm}\t{vat}\t{sru}\n")
    print(f"{fname}: {len(seen)} accounts", file=sys.stderr)


acct = re.compile(r"^(\d{4})\s*#?$")

# BAS 2026: columns main number, main name, sub number, sub name; "#" marks
# accounts not to be used under K2. Two-digit rows are group headings.
rows = []
with open(f"{scratch}/csv/BAS_kontoplan_2026_v2-Kontoplan 2026.csv", encoding="utf-8") as f:
    for r in csv.reader(f):
        r += [""] * 4
        for n, nm in ((r[0], r[1]), (r[2], r[3])):
            m = acct.match(n.strip())
            if m and clean(nm):
                rows.append((m.group(1), clean(nm), "", ""))
            elif n.strip() and not re.fullmatch(r"\d{1,2}", n.strip()) and n.strip() != "Huvudkonton" and not n.startswith("KONTOPLAN") and not n.startswith("v "):
                print("bas2026 skipped:", r, file=sys.stderr)
write("bas2026.tsv", "BAS 2026", "EUBAS97",
      "https://www.bas.se/wp-content/uploads/2026/04/BAS_kontoplan_2026_v2.xlsx", rows)

# K1 2018: ,number,name,line,subnumber,subname,line
k1 = []
with open(f"{scratch}/csv/Kontoplan_K1_2018-Blad1.csv", encoding="utf-8") as f:
    for r in csv.reader(f):
        r += [""] * 7
        for n, nm in ((r[1], r[2]), (r[4], r[5])):
            m = acct.match(n.strip())
            if m and clean(nm):
                k1.append((m.group(1), clean(nm), "", ""))
write("bas2018-k1.tsv", "BAS 2018 K1", "EUBAS97",
      "https://www.bas.se/wp-content/uploads/2017/06/Kontoplan_K1_2018.xls", k1)

# K1 Mini 2018: ,line,description,accounts ("1110, 1150" or "2610–2650").
k1names = dict((n, nm) for n, nm, _, _ in k1)
mini = []
with open(f"{scratch}/csv/Kontoplan_K1_Mini_2018-Blad1.csv", encoding="utf-8") as f:
    for r in csv.reader(f):
        r += [""] * 4
        if not re.fullmatch(r"[BRU]\d+", r[1].strip()):
            continue
        for part in r[3].split(","):
            part = part.strip()
            rng = re.fullmatch(r"(\d{4})\s*[–-]\s*(\d{4})", part)
            if rng:
                lo, hi = rng.groups()
                # only the main accounts (2610, 2620, ...): it is a minimal chart
                nums = [n for n in k1names if lo <= n <= hi and n.endswith("0")]
            elif re.fullmatch(r"\d{4}", part):
                nums = [part]
            else:
                print("mini skipped:", r, file=sys.stderr)
                continue
            for n in nums:
                mini.append((n, k1names.get(n) or clean(r[2]), "", ""))
                if n not in k1names:
                    print("mini: not in K1, using line text:", n, clean(r[2]), file=sys.stderr)
write("bas2018-k1-mini.tsv", "BAS 2018 K1 Mini", "EUBAS97",
      "https://www.bas.se/wp-content/uploads/2017/06/Kontoplan_K1_Mini_2018.xls", mini)

# Old charts shipped with the Java application (account/default/*.xls).
old = [
    ("BAS96(07)-AB & EF-BAS96AB.csv", "bas96-ab-ef.tsv"),
    ("BAS96(07)-Enskild näringsidkare-BAS96Enskild.csv", "bas96-enskild.tsv"),
    ("BAS96(07)-HB & KB-BAS96HB.csv", "bas96-hb-kb.tsv"),
    ("Bas2006(07)-AB & EF-Konton.csv", "bas2006-ab-ef.tsv"),
    ("Bas2006(07)-Enskild näringsidkare-Konton.csv", "bas2006-enskild.tsv"),
    ("Bas2006(07)-HB & KB-Konton.csv", "bas2006-hb-kb.tsv"),
    ("Bas2007(K1)-Enskild näringsidkare-Konton.csv", "bas2007-k1-enskild.tsv"),
]
for src, dst in old:
    meta, rows = {}, []
    with open(f"{scratch}/old/{src}", encoding="utf-8") as f:
        for r in csv.reader(f):
            r += [""] * 5
            if r[0].startswith("#"):
                meta[r[0][1:]] = clean(r[1])
                continue
            m = acct.match(r[0].strip())
            if m:
                rows.append((m.group(1), clean(r[1]), clean(r[2]), clean(r[3])))
            elif r[0].strip() and r[0] not in ("Konto", "Konto nr"):
                print(dst, "skipped:", r, file=sys.stderr)
    write(dst, meta["Namn"], meta["Typ"],
          "Fribok (Java), src/main/resources/account/default/" + src.rsplit("-", 1)[0] + ".xls", rows)
