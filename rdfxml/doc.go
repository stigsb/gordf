// Package rdfxml parses and serializes RDF/XML, including RDF 1.2
// (rdf:version, its:dir, rdf:parseType="Triple", rdf:annotation and
// rdf:annotationNodeID).
//
// Port of the Rust crate oxrdfxml 0.2.3 with its rdf-12 feature. The
// parser reads from an [io.Reader] in streaming; [Parser] holds the
// options and [ReaderParser] yields the triples. [Serializer] and
// [WriterSerializer] write RDF/XML to an [io.Writer].
//
// oxrdfxml reads XML with quick-xml 0.37; this package has a small
// tokenizer that reproduces quick-xml's behaviour (see xml.go), so that
// the same documents are accepted and XML literals get the same lexical
// form, byte for byte. In particular, line endings are not normalized and
// XML literals copy attribute values as written.
//
// Anonymous blank nodes get fresh random labels ([rdf.FreshBlankNode]);
// rdf:nodeID labels are kept.
package rdfxml
