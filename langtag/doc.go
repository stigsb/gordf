// Package langtag checks that BCP 47 language tags are well formed.
//
// Port of the Rust crate oxilangtag 0.1.6. Unlike golang.org/x/text/language
// it never rewrites a tag: the original text, including case, is kept. RDF
// needs the exact lexical form.
package langtag
