// Package rdfio picks an RDF parser or serializer by format or media type.
//
// Port of the Rust crate oxrdfio 0.2.5, without JSON-LD and N3.
//
// So far it holds the format table only ([Format], from oxrdfio's
// format.rs): format names, IRIs, media types and file extensions, and
// format negotiation from a media type ([FromMediaType]) or a file
// extension ([FromExtension]). [N3] and [JSONLD] are in the table, so that
// negotiation answers as upstream does, but gordf has no parser or
// serializer for them.
//
// Parser and serializer dispatch (oxrdfio's RdfParser and RdfSerializer)
// comes once the ttl and rdfxml packages it dispatches to are ported.
package rdfio
