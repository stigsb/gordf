#!/usr/bin/env python3
"""Write unit-level requests for `tools/oracle/oracle units` as JSON lines.

Usage: units_corpus.py OXILANGTAG_TESTS_RS > requests.jsonl

- langtag: every string literal in oxilangtag 0.1.6's tests/lib.rs, plus
  seeded random tags built from subtag fragments.
- term: every line of the N-Triples and N-Quads files in testdata (as a
  triple and as a quad), plus seeded random term strings (as every kind).
- simple: strings with every ASCII character and the special code points
  oxrdf escapes.
- lang: language-tagged literal construction with the langtag inputs.
Run from the repository root.
"""
import glob
import json
import random
import re
import sys

KINDS = ["namednode", "blanknode", "literal", "term", "triple", "quad", "variable"]
TAG_FRAGMENTS = [
    "en", "EN", "zh", "yue", "Latn", "lATN", "US", "us", "419", "x", "X", "u", "U",
    "co", "phonebk", "a", "1994", "rozaj", "biske", "i", "ami", "sgn", "BE", "FR",
    "", "toolongsubtag", "é", "123", "abc", "de", "t", "q", "1abc", "abcd",
    "abcdefgh", "abcdefghi", "art", "lojban", "min", "nan",
]
TERM_FRAGMENTS = [
    "<http://e/a>", "<http://e/\\u00E9>", "<http://e/\\U000000E9>", "<rel>", "<http://e/a b>",
    "<http://e/\\>", "<http://e/\\u00>", "_:b1", "_:b.", "_:a..b", "_:a.b", "_:1", "_:-a",
    '"x"', '"x"@en', '"x"@EN-us', '"x"@en--ltr', '"x"@en--RTL', '"x"@en--xyz', '"x"@-',
    '"a\\tb\\b\\f\\r\\n\\"\\\'\\\\"', '"\\uD800"', '"\\U0001F600"', '"\\U00110000"',
    '"x"^^<http://e/d>', '"x"^^<http://www.w3.org/2001/XMLSchema#string>', '"x"^^bad',
    "true", "false", "truex", "12", "-1.5", "+1e3", "1E-2", "1.", ".5", "+", "1e",
    '<<( _:s <http://e/p> "o" )>>', "<<( <http://e/s> <http://e/p> <<( _:a <http://e/q> 1 )>> )>>",
    "<<( _:s <http://e/p> \"o\"", " ", ".", " .", "?x", "$y", "?1a", "?a:b", "?", "x",
    '"unterminated', '"\\q"', '"\\', '"\\u12"', '"é\U0001f600"', "\t", "　",
]


def rust_strings(src):
    out, i = [], 0
    while True:
        i = src.find('"', i)
        if i < 0:
            return out
        j, buf = i + 1, []
        while src[j] != '"':
            if src[j] == "\\":
                n = src[j + 1]
                if n == "u":
                    k = src.index("}", j)
                    buf.append(chr(int(src[j + 3:k], 16)))
                    j = k + 1
                    continue
                buf.append({"n": "\n", "t": "\t", "\\": "\\", '"': '"', "'": "'", "0": "\0"}.get(n, n))
                j += 2
                continue
            buf.append(src[j])
            j += 1
        out.append("".join(buf))
        i = j + 1


def main():
    rng = random.Random(20261205)
    w = sys.stdout

    def emit(**req):
        w.write(json.dumps(req, ensure_ascii=False) + "\n")

    tags = rust_strings(open(sys.argv[1], encoding="utf-8").read())
    for _ in range(3000):
        tags.append("-".join(rng.choice(TAG_FRAGMENTS) for _ in range(rng.randint(1, 7))))
    tags = list(dict.fromkeys(tags))
    for t in tags:
        emit(op="langtag", **{"in": t})
    for t in tags[:600]:
        emit(op="lang", lang=t, **{"in": "x"})

    lines = []
    files = sorted(glob.glob("testdata/rdf-tests/rdf/rdf1[12]/**/*.n[tq]", recursive=True))
    files += sorted(glob.glob("testdata/oxigraph-tests/**/*.n[tq]", recursive=True))
    for f in files:
        if "/reports/" in f:
            continue
        with open(f, encoding="utf-8", errors="strict") as fh:
            try:
                lines += [l.rstrip("\n") for l in fh if l.strip()]
            except UnicodeDecodeError:
                continue
    lines = list(dict.fromkeys(lines))
    for l in lines:
        emit(op="term", kind="triple", **{"in": l})
        emit(op="term", kind="quad", **{"in": l})

    terms = list(TERM_FRAGMENTS)
    for _ in range(2500):
        terms.append(" ".join(rng.choice(TERM_FRAGMENTS) for _ in range(rng.randint(1, 5))))
    terms = list(dict.fromkeys(terms))
    for t in terms:
        for k in KINDS:
            emit(op="term", kind=k, **{"in": t})

    simples = [chr(c) for c in range(0, 0x80)]
    simples += ["￾", "￿", "�", "\U0001f600", "a\u0000b\u007fc\u0085", "é\\\"x\n"]
    for _ in range(200):
        simples.append("".join(chr(rng.choice([rng.randint(0, 0x7f), rng.randint(0x80, 0xd7ff), 0xfffe, 0xffff])) for _ in range(rng.randint(1, 8))))
    for s in dict.fromkeys(simples):
        emit(op="simple", **{"in": s})
    print(f"{len(tags)} tags, {len(lines)} lines, {len(terms)} terms", file=sys.stderr)


if __name__ == "__main__":
    main()
