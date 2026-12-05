package rdf_test

import (
	"fmt"

	"github.com/stigsb/gordf/rdf"
)

func Example() {
	s, _ := rdf.NewNamedNode("http://example.com/alice")
	name, _ := rdf.NewLanguageTaggedLiteral("Alice \"Al\"\n", "EN")
	t := rdf.Triple{Subject: s, Predicate: rdf.RDFSLabel, Object: name}
	fmt.Println(t)
	fmt.Println(rdf.TripleTerm{Triple: t})
	// Output:
	// <http://example.com/alice> <http://www.w3.org/2000/01/rdf-schema#label> "Alice \"Al\"\n"@en
	// <<( <http://example.com/alice> <http://www.w3.org/2000/01/rdf-schema#label> "Alice \"Al\"\n"@en )>>
}

func ExampleParseQuad() {
	q, err := rdf.ParseQuad(`_:b0 <http://e/p> "1"^^<http://www.w3.org/2001/XMLSchema#integer> <http://e/g> .`)
	if err != nil {
		panic(err)
	}
	fmt.Println(q.Graph, q.Object.(rdf.Literal).Datatype() == rdf.XSDInteger)
	// Output: <http://e/g> true
}
