// Package sparql parses SPARQL 1.2 queries into an abstract syntax tree and
// prints them back out in a normalized form.
//
// Port of the Rust crate spargebra 0.4.6 (sparql-12). SPARQL Update is not
// ported yet. The printed form must match spargebra's Display output byte
// for byte; testdata/golden/sparql holds the reference output.
package sparql
