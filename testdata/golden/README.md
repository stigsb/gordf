# Golden files

Reference output from the Rust crates gordf ports (oxttl 0.2.3, spargebra
0.4.6, oxrdf 0.3.3), made by `tools/oracle/gen-goldens.sh`. Do not edit by
hand.

- `<suite>/<path>.out`: the oracle accepted the input at
  `testdata/<suite dir>/<path>`. The Go port must print the same bytes.
  - RDF inputs (`.ttl .trig .nt .nq`): one triple or quad per line, canonical
    N-Triples/N-Quads, in parse order. Blank nodes are relabelled `b0`, `b1`, …
    by first appearance; the Go test must relabel the same way.
  - SPARQL inputs (`.rq`): spargebra's normalized query text. spargebra
    invents random names for anonymous blank nodes and for the variables it
    generates (aggregates, some projections). The oracle relabels blank nodes
    `_:b0`, `_:b1`, … and generated variables (20–32 lowercase hex digits)
    `?g0`, `?g1`, … by first appearance. The Go test must do the same, or
    have the Go port generate names in a way that relabels identically.
- `<suite>/<path>.err`: empty. The oracle rejected the input; the Go port must
  reject it too. Error messages are not compared.

Suites and the base IRI each input is parsed with (base + path):

| suite | inputs | base IRI |
|---|---|---|
| `w3c` | `testdata/rdf-tests` (Turtle, TriG, N-Triples, N-Quads, SPARQL 1.0–1.2 `.rq`) | `https://w3c.github.io/rdf-tests/` |
| `oxigraph` | `testdata/oxigraph-tests` | `https://oxigraph.test/` |

`units.jsonl.gz` holds unit-level results from `oracle units` for the
requests made by `internal/gen/units_corpus.py`: language tag parsing and
normalization, parsing every kind of term from text, canonical literal
strings, and error messages. `langtag` and `rdf` test against it.

`manifests/<path>.nt` holds every W3C `manifest*.ttl` in scope converted to
N-Triples by the oracle (blank nodes relabelled), so `internal/w3c` can load
manifests before gordf has its own Turtle parser.
