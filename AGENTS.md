# gordf — agent notes

Go ports of Oxigraph's Rust RDF crates. Read README.md first for the package
map and pinned upstream versions.

## Upstream source

Pinned versions: oxrdf 0.3.3, oxttl 0.2.3, spargebra 0.4.6, oxrdfio 0.2.5,
oxrdfxml 0.2.3, oxilangtag 0.1.6. Find them in a cargo registry cache
(`~/.cargo/registry/src/*/<crate>-<version>/`; building `tools/oracle` fills
it), or in https://github.com/oxigraph/oxigraph under `lib/`. Fixtures in
`testdata/oxigraph-tests` come from oxigraph commit e724cf16.

## Rules

- Port faithfully. Keep upstream structure where Go allows it, so fixes can be
  carried across. Mark deliberate differences with `// divergence:` and a
  reason.
- Byte-exact parity with `testdata/golden` is the acceptance test. Never edit
  golden files by hand; regenerate them with `tools/oracle/gen-goldens.sh`.
- Term `String()` output is a storage key in Sunstone's graph-server. It must
  match oxrdf's Display byte for byte.
- RDF 1.2 and SPARQL 1.2 are always on. There are no build tags or feature
  flags. Streaming uses `io.Reader`; there is no async API.
- Shared lexical rules go in `internal/lex`, as small functions over runes.
  Do not build a shared token stream.
- Depend only on the standard library and `github.com/stigsb/goiri`. In a
  sandbox without proxy.golang.org, fetch goiri straight from GitHub with
  `GOPRIVATE=github.com/stigsb`.
- Generated files, never edited by hand: `rdf/vocab.go`
  (`internal/gen/vocab.py`) and everything under `testdata/golden`.
- `gofmt`, `go build`, `go vet` and `go test -race ./...` must pass (see CI).
  CI sets `GOFLAGS=-trimpath`; use it locally too to share build cache
  entries across checkouts and worktrees.

## Suggested order

`langtag` and `rdf` → N-Triples/N-Quads in `ttl` → `internal/w3c` runner →
Turtle/TriG → `sparql` → `rdfio` → `rdfxml`.
