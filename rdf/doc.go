// Package rdf is the RDF 1.2 data model: IRIs ([NamedNode]), blank nodes,
// literals (including RDF 1.2 directional language-tagged strings), triple
// terms, triples, quads and SPARQL variables, plus the RDF, RDFS, XSD and
// GeoSPARQL vocabularies and a parser for single terms in N-Triples syntax.
//
// Port of the Rust crate oxrdf 0.3.3 with RDF 1.2 always on, plus an indexed
// in-memory [Graph]. Not ported: Dataset, term interning and RDFC-1.0
// canonicalization.
//
// Every term's String method gives oxrdf's canonical N-Triples form byte for
// byte. Sunstone's graph-server uses that form as a storage key, so any
// difference would break deduplication; testdata/golden/units.jsonl.gz pins
// it.
package rdf
