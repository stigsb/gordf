// Package rdf is the RDF 1.2 data model: IRIs, blank nodes, literals, triple
// terms, triples, quads and a small in-memory graph.
//
// Port of the Rust crate oxrdf 0.3.3 (rdf-12 always on). Not ported yet:
// Dataset, term interning and RDFC-1.0 canonicalization.
//
// The String method of every term must give oxrdf's canonical N-Triples
// form byte for byte. Sunstone's graph-server uses that form as a storage
// key, so any difference corrupts deduplication.
package rdf
