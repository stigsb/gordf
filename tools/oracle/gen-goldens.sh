#!/usr/bin/env bash
# Regenerate testdata/golden from the Rust crates that gordf ports.
#
# For each input file the oracle's output goes to
#   testdata/golden/<suite>/<path>.out   when the reference parser accepts it
#   testdata/golden/<suite>/<path>.err   (empty) when it rejects it
# The Go port must produce the same .out byte for byte, and must reject every
# .err input. Base IRIs are fixed per suite (see BASE_* below); the Go tests
# must use the same ones.
set -euo pipefail
cd "$(dirname "$0")/../.."
cargo build --quiet --release --manifest-path tools/oracle/Cargo.toml
O=tools/oracle/target/release/oracle
OUT=testdata/golden
BASE_W3C=https://w3c.github.io/rdf-tests/
BASE_OXI=https://oxigraph.test/
rm -rf "$OUT/w3c" "$OUT/oxigraph"

run() { # suite relpath base-prefix srcdir args...
  local suite=$1 rel=$2 base=$3 src=$4; shift 4
  local dst="$OUT/$suite/$rel"
  mkdir -p "$(dirname "$dst")"
  if "$O" "$@" "$base$rel" < "$src/$rel" > "$dst.out" 2>/dev/null; then :; else
    rm -f "$dst.out"; : > "$dst.err"
  fi
}

gen() { # suite srcdir base find-args...
  local suite=$1 src=$2 base=$3; shift 3
  (cd "$src" && find . \( "$@" \) -type f ! -name 'manifest*' ! -path '*/reports/*' | sed 's|^\./||' | sort) |
  while read -r rel; do
    case "$rel" in
      *.rq)   run "$suite" "$rel" "$base" "$src" sparql ;;
      *.ttl)  run "$suite" "$rel" "$base" "$src" rdf turtle ;;
      *.trig) run "$suite" "$rel" "$base" "$src" rdf trig ;;
      *.nt)   run "$suite" "$rel" "$base" "$src" rdf ntriples ;;
      *.nq)   run "$suite" "$rel" "$base" "$src" rdf nquads ;;
      *.rdf)  run "$suite" "$rel" "$base" "$src" rdf rdfxml ;;
    esac
  done
}

W3C=testdata/rdf-tests
gen w3c "$W3C" "$BASE_W3C" \( -path './rdf/rdf1[12]/rdf-turtle/*' -o -path './rdf/rdf1[12]/rdf-trig/*' \
  -o -path './rdf/rdf1[12]/rdf-n-triples/*' -o -path './rdf/rdf1[12]/rdf-n-quads/*' \
  -o -path './rdf/rdf1[12]/rdf-xml/*' \
  -o -path './sparql/sparql1[012]/*.rq' \)
gen oxigraph testdata/oxigraph-tests "$BASE_OXI" -path '*'
echo "accepted: $(find "$OUT" -name '*.out' | wc -l)  rejected: $(find "$OUT" -name '*.err' | wc -l)"

# Unit-level results for the langtag and rdf packages.
# The build above put oxilangtag's source in the cargo registry cache.
langtag_tests=$(ls -d "${CARGO_HOME:-$HOME/.cargo}"/registry/src/*/oxilangtag-0.1.6 | head -1)/tests/lib.rs
python3 internal/gen/units_corpus.py "$langtag_tests" | "$O" units | gzip -n -9 > "$OUT/units.jsonl.gz"
echo "units: $(zcat "$OUT/units.jsonl.gz" | wc -l) results"
