package rdfxml

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/stigsb/gordf/rdf"
)

// serializerCannotWrite reports triples upstream's serializer writes but
// its parser then rejects: rdf:aboutEach, rdf:aboutEachPrefix and
// rdf:bagID are reserved names for the parser but not for the serializer.
func serializerCannotWrite(triples []rdf.Triple) bool {
	bad := func(n rdf.NamedNode) bool {
		switch n.IRI() {
		case rdfAboutEach, rdfAboutEachPrefix, rdfBagID:
			return true
		}
		return false
	}
	var check func(t rdf.Triple) bool
	check = func(t rdf.Triple) bool {
		if bad(t.Predicate) {
			return true
		}
		switch o := t.Object.(type) {
		case rdf.NamedNode:
			return t.Predicate == rdf.RDFType && bad(o)
		case rdf.TripleTerm:
			return check(o.Triple)
		}
		return false
	}
	for _, t := range triples {
		if check(t) {
			return true
		}
	}
	return false
}

// FuzzParse checks that the parser never panics, in strict and lenient
// mode, and that every graph it accepts survives a round trip through the
// serializer.
func FuzzParse(f *testing.F) {
	for _, c := range goldenCases(f) {
		b, err := os.ReadFile(c.src)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Add([]byte(peopleDoc))
	f.Add([]byte(rdfOpen + `<rdf:Description rdf:about="s" rdf:version="1.2"><ex:p rdf:parseType="Triple"><rdf:Description rdf:about="a" its:dir="rtl" xml:lang="ar" ex:q="v"/></ex:p></rdf:Description></rdf:RDF>`))
	f.Add([]byte(`<!DOCTYPE rdf:RDF [<!ENTITY e "http://example.com/&amp;">]>` + rdfOpen + `<rdf:Description rdf:about="&e;x"/></rdf:RDF>`))
	f.Fuzz(func(t *testing.T, input []byte) {
		_, _ = parseAll(NewParser().Lenient(), input)
		// Also go on after errors, as upstream allows.
		rp := NewParser().ForReader(bytes.NewReader(input))
		for range rp.All() {
		}
		p, _ := NewParser().WithBaseIRI("http://example.com/base/doc")
		triples, err := parseAll(p, input)
		if err != nil || serializerCannotWrite(triples) {
			return
		}
		assertRoundTrip(t, "fuzz", triples)
		// The prefixes and base are readable at any point.
		for k, v := range rp.Prefixes() {
			_ = strings.Clone(k + v)
		}
		_, _ = rp.BaseIRI()
	})
}
