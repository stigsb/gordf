# gordf

RDF 1.2 and SPARQL 1.2 for Go: data model, Turtle/TriG/N-Triples/N-Quads,
RDF/XML, and a SPARQL query parser that prints a normalized form.

A port of the Rust crates from [Oxigraph](https://github.com/oxigraph/oxigraph),
pinned to the versions `sunstoneinstitute/data-platform` runs today. IRIs come
from [goiri](https://github.com/stigsb/goiri).

Status: `langtag` and `rdf` (terms, triples, quads, graphs, vocabularies,
term parsing), `ttl` (Turtle, TriG, N-Triples and N-Quads parsers and
serializers), `rdfxml` (RDF/XML parser and serializer) and `sparql` (SPARQL
1.2 query parser and spargebra's normalized printer; SPARQL Update is not
ported) are ported, as are the format table in `rdfio` and the W3C manifest
loader in `internal/w3c`. Parser and serializer dispatch in `rdfio` is not
yet.

| Package | Ports | Upstream lines (Rust) |
|---|---|---|
| `rdf` | oxrdf 0.3.3 (terms, triples, quads, small graph) | 7.3k, about 2k ported |
| `langtag` | oxilangtag 0.1.6 | 1.0k |
| `ttl` | oxttl 0.2.3 (Turtle, TriG, N-Triples, N-Quads; no N3) | 9.6k |
| `sparql` | spargebra 0.4.6 (queries; no Update yet) | 5.9k |
| `rdfio` | oxrdfio 0.2.5 (format choice; no JSON-LD, no N3) | 2.3k |
| `rdfxml` | oxrdfxml 0.2.3 | 2.9k |
| `internal/lex` | lexical rules shared by `ttl` and `sparql` | — |
| `internal/w3c` | W3C manifest runner | — |

## Testing

```sh
git submodule update --init   # testdata/rdf-tests, pinned to the commit oxigraph uses
go test ./...
```

Three layers:

1. **W3C suites** (`testdata/rdf-tests`): about 1,300 RDF syntax and evaluation
   tests and 499 SPARQL query syntax tests, run from their manifests.
2. **Oxigraph fixtures** (`testdata/oxigraph-tests`): parser edge cases.
3. **Golden files** (`testdata/golden`): byte-exact output of the Rust crates
   for every input above, plus `units.jsonl.gz`: about 21,000 unit-level
   results (language tags, term parsing, canonical term strings, error
   messages) that `langtag` and `rdf` must match. This is what covers canonical term strings and
   spargebra's normalized query text, which no W3C test checks. See
   `testdata/golden/README.md`. Regenerate with `tools/oracle/gen-goldens.sh`
   (needs a Rust toolchain).

## License

MIT. Derived from Oxigraph (© 2018 Oxigraph developers) and oxilangtag
(© 2015-2021 Pyfisch, Tpt), used under their MIT licenses; see `third_party/`.
The W3C test suites are a submodule under their own W3C licenses.
