package rdfxml_test

import (
	"fmt"
	"os"
	"strings"

	"github.com/stigsb/gordf/rdf"
	"github.com/stigsb/gordf/rdfxml"
)

func Example() {
	doc := `<?xml version="1.0"?>
<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" xmlns:schema="http://schema.org/">
 <rdf:Description rdf:about="http://example.com/foo">
   <rdf:type rdf:resource="http://schema.org/Person" />
   <schema:name>Foo</schema:name>
 </rdf:Description>
 <schema:Person rdf:about="http://example.com/bar" schema:name="Bar" />
</rdf:RDF>`
	person := rdf.NewNamedNodeUnchecked("http://schema.org/Person")
	count := 0
	for triple, err := range rdfxml.NewParser().ForReader(strings.NewReader(doc)).All() {
		if err != nil {
			fmt.Println(err)
			return
		}
		if triple.Predicate == rdf.RDFType && triple.Object == person {
			count++
		}
	}
	fmt.Println(count)
	// Output: 2
}

func ExampleSerializer() {
	s, err := rdfxml.NewSerializer().WithPrefix("schema", "http://schema.org/")
	if err != nil {
		panic(err)
	}
	w := s.ForWriter(os.Stdout)
	me := rdf.NewNamedNodeUnchecked("http://example.com#me")
	_ = w.SerializeTriple(rdf.Triple{Subject: me, Predicate: rdf.RDFType, Object: rdf.NewNamedNodeUnchecked("http://schema.org/Person")})
	_ = w.SerializeTriple(rdf.Triple{Subject: me, Predicate: rdf.NewNamedNodeUnchecked("http://schema.org/name"), Object: rdf.NewLanguageTaggedLiteralUnchecked("Foo Bar", "en")})
	_ = w.Finish()
	// Output:
	// <?xml version="1.0" encoding="UTF-8"?>
	// <rdf:RDF xmlns:schema="http://schema.org/" xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" xmlns:its="http://www.w3.org/2005/11/its">
	// 	<schema:Person rdf:about="http://example.com#me">
	// 		<schema:name xml:lang="en">Foo Bar</schema:name>
	// 	</schema:Person>
	// </rdf:RDF>
}
