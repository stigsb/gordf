// Package sparql parses SPARQL 1.2 queries into the SPARQL algebra and
// prints them back out in a normalized form.
//
// Port of the Rust crate spargebra 0.4.6 with the sparql-12 feature. SPARQL
// Update is not ported yet.
//
// [ParseQuery] (or a [Parser] with a base IRI or default prefixes) returns
// a [Query]. Query.String returns spargebra's Display output byte for
// byte: Sunstone's graph-server reads variable names from this text, so its
// quirks are kept, such as no space between "." and the next triple of a
// basic graph pattern, SELECT * expanded to the variables in scope, and a
// BASE line when the query has a base IRI. The parser translates to the
// algebra while it parses, as spargebra does: aggregates become a [Group]
// with generated variables, property paths are split into triples where
// they can be, blank node property lists and collections get fresh blank
// nodes.
//
// Generated names are random, as in spargebra: anonymous blank nodes come
// from rdf.FreshBlankNode and generated variables are random 128-bit
// numbers in lower case hex.
//
// testdata/golden/w3c/sparql and testdata/golden/extra/sparql hold
// spargebra's output for the W3C query syntax tests and for a set of
// queries like the ones data-platform runs; the tests require the same
// bytes.
package sparql
