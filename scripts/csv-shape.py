#!/usr/bin/env python3
"""Print the shape of a CSV file, without any of its values.

The owner runs this on a real statement file on their own machine, reads the
output, and only then gives it to an AI agent. The agent writes the format
document and dummy test data from the shape alone (AGENTS.md).

    python3 scripts/csv-shape.py <file.csv>
    python3 scripts/csv-shape.py <file.csv> --show-line 3

Every field is replaced by its kind: DATE(yyyy/mm/dd), TIME, NUM, TEXT, or
EMPTY. Consecutive records with the same field count and compatible kinds are
merged. Each field shows what was seen in it, for example NUM{-,comma}[1-6]
(digits) or TEXT{ascii,ja,sometimes-empty}[3-24] (characters).

--show-line N prints line N as it is. Use it only for a column header line
after checking that it holds no personal data (some files put a name or a
card number in the first lines).

Python standard library only.
"""
import csv
import io
import re
import sys

ENCODINGS = ["utf-8-sig", "cp932"]

DATE_PATTERNS = [
    (re.compile(r"^\d{4}/\d{1,2}/\d{1,2}$"), "yyyy/mm/dd"),
    (re.compile(r"^\d{4}-\d{1,2}-\d{1,2}$"), "yyyy-mm-dd"),
    (re.compile(r"^\d{4}\.\d{1,2}\.\d{1,2}$"), "yyyy.mm.dd"),
    (re.compile(r"^\d{4}年\d{1,2}月\d{1,2}日$"), "yyyy年m月d日"),
    (re.compile(r"^\d{8}$"), "yyyymmdd?"),
    (re.compile(r"^\d{2}/\d{1,2}/\d{1,2}$"), "yy/mm/dd"),
    (re.compile(r"^\d{1,2}/\d{1,2}$"), "mm/dd"),
    (re.compile(r"^\d{4}/\d{1,2}$"), "yyyy/mm"),
]
TIME = re.compile(r"^\d{1,2}:\d{2}(:\d{2})?$")
NUM = re.compile(r"^[+\-−▲△]?[\d,，０-９]+(\.\d+)?$")


def kind(value: str):
    """Return (base, flags, length) for one field. Nothing here contains the value."""
    v = value.strip()
    if v == "":
        return "EMPTY", set(), 0
    for pattern, name in DATE_PATTERNS:
        if pattern.match(v):
            return "DATE(%s)" % name, set(), len(v)
    if TIME.match(v):
        return "TIME", set(), len(v)
    if NUM.match(v):
        flags = set()
        if v[0] in "-−▲△":
            flags.add("-")
        if "," in v or "，" in v:
            flags.add("comma")
        if any("０" <= c <= "９" for c in v):
            flags.add("fullwidth")
        if "." in v:
            flags.add("decimal")
        return "NUM", flags, sum(c.isdigit() for c in v)
    flags = {"ascii" if v.isascii() else "ja"}
    if "\n" in v:
        flags.add("newline")
    return "TEXT", flags, len(v)


class Column:
    def __init__(self, base, flags, length):
        self.base = base            # EMPTY until a non-empty value is seen
        self.flags = set(flags)
        self.lo = self.hi = length
        self.empty = base == "EMPTY"

    def fits(self, base):
        return base == "EMPTY" or self.base == "EMPTY" or base == self.base

    def add(self, base, flags, length):
        if base == "EMPTY":
            self.empty = True
            return
        if self.base == "EMPTY":
            self.base, self.lo, self.hi = base, length, length
        self.flags |= flags
        self.lo, self.hi = min(self.lo, length), max(self.hi, length)

    def __str__(self):
        if self.base == "EMPTY":
            return "EMPTY"
        flags = ",".join(sorted(self.flags | ({"sometimes-empty"} if self.empty else set())))
        size = str(self.lo) if self.lo == self.hi else "%d-%d" % (self.lo, self.hi)
        return "%s%s[%s]" % (self.base, "{%s}" % flags if flags else "", size)


def main() -> int:
    args = sys.argv[1:]
    if not args or args[0] in ("-h", "--help"):
        print(__doc__)
        return 2
    path = args[0]
    show = int(args[args.index("--show-line") + 1]) if "--show-line" in args else None

    raw = open(path, "rb").read()
    encoding = None
    text = None
    for enc in ENCODINGS:
        try:
            text = raw.decode(enc)
            encoding = enc
            break
        except UnicodeDecodeError:
            continue
    if text is None:
        print("encoding: unknown (not UTF-8, not CP932)")
        return 1

    has_bom = raw.startswith(b"\xef\xbb\xbf")
    crlf, lf = raw.count(b"\r\n"), raw.count(b"\n")
    if crlf and crlf == lf:
        endings = "CRLF"
    elif lf and not crlf:
        endings = "LF"
    else:
        endings = "mixed (CRLF %d, LF %d)" % (crlf, lf - crlf)
    print("bytes: %d" % len(raw))
    print("encoding: %s" % ("utf-8 with BOM" if has_bom else encoding))
    print("line endings: %s" % endings)
    print("ends with newline: %s" % raw.endswith(b"\n"))

    rows = list(csv.reader(io.StringIO(text, newline="")))
    quoted_lines = sum(1 for line in text.splitlines() if line.startswith('"'))
    print(f"records: {len(rows)} (lines starting with a quote: {quoted_lines})")
    print()

    groups = []  # [first, last, [Column]]
    for i, row in enumerate(rows, start=1):
        fields = [kind(f) for f in row]
        g = groups[-1] if groups else None
        if g and len(g[2]) == len(fields) and all(c.fits(b) for c, (b, _, _) in zip(g[2], fields)):
            g[1] = i
            for c, (b, fl, n) in zip(g[2], fields):
                c.add(b, fl, n)
        else:
            groups.append([i, i, [Column(b, fl, n) for b, fl, n in fields]])
    for first, last, cols in groups:
        if first == last:
            where = "record %d" % first
        else:
            where = "records %d-%d (%d)" % (first, last, last - first + 1)
        print("%s: %d fields: %s" % (where, len(cols), " | ".join(str(c) for c in cols)))
    print()

    if show is not None:
        print()
        if 1 <= show <= len(rows):
            print("record %d as it is: %s" % (show, rows[show - 1]))
        else:
            print("record %d: out of range" % show)
    return 0


if __name__ == "__main__":
    sys.exit(main())
