// Package ttl parses and serializes Turtle, TriG, N-Triples and N-Quads,
// including RDF 1.2 syntax (triple terms, reified triples, annotations,
// directional language-tagged strings, VERSION).
//
// Port of the Rust crate oxttl 0.2.3. As upstream, Turtle is a mode of the
// TriG parser and serializer, and N-Triples and N-Quads share one line
// parser. N3, the async API, the parallel chunked readers and the
// low-level push parsers are not ported.
//
// # Parsing
//
// Make a parser with options ([Lenient], [WithBaseIRI], [WithPrefix]), then
// call Parse with an io.Reader, or ParseBytes or ParseString. The result is
// a [TripleReader] (N-Triples, Turtle) or a [QuadReader] (N-Quads, TriG):
// read it with Next, which returns io.EOF at the end, or range over All.
// Syntax errors are *[SyntaxError] values; the parser recovers after them
// and goes on, as upstream does. Turtle and TriG readers also report the
// prefixes and base IRI seen so far.
//
// Invalid UTF-8 is a syntax error, except inside comments, which upstream
// skips without decoding.
//
// Blank nodes keep the labels written in the document. Anonymous blank
// nodes ("[]", collections, reifiers) get fresh random labels
// ([rdf.FreshBlankNode]), so they differ between parses.
//
// # Serializing
//
// [NewNTriplesSerializer], [NewNQuadsSerializer], [NewTurtleSerializer] and
// [NewTriGSerializer] write to an io.Writer. Call Serialize for each triple
// or quad, then Close, which ends the last statement (Close does not close
// the writer). Turtle and TriG output groups consecutive statements with
// the same subject and predicate, and uses the prefixes and base IRI given
// as options. Output is byte for byte oxttl's.
package ttl
