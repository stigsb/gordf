package sparql_test

import (
	"fmt"

	"github.com/stigsb/gordf/sparql"
)

// The examples are spargebra's doc tests.

func ExampleParseQuery() {
	q, err := sparql.ParseQuery("SELECT ?s ?p ?o WHERE { ?s ?p ?o . }")
	if err != nil {
		panic(err)
	}
	fmt.Println(q)
	// Output: SELECT ?s ?p ?o WHERE { ?s ?p ?o . }
}

func ExampleParser_WithBaseIRI() {
	p, err := sparql.NewParser().WithBaseIRI("http://example.com/")
	if err != nil {
		panic(err)
	}
	q, err := p.ParseQuery("SELECT * WHERE { <s> <p> <o> }")
	if err != nil {
		panic(err)
	}
	fmt.Println(q)
	// Output:
	// BASE <http://example.com/>
	// SELECT * WHERE { <http://example.com/s> <http://example.com/p> <http://example.com/o> . }
}

func ExampleParser_WithPrefix() {
	p, err := sparql.NewParser().WithPrefix("ex", "http://example.com/")
	if err != nil {
		panic(err)
	}
	q, err := p.ParseQuery("SELECT * WHERE { ex:s ex:p ex:o }")
	if err != nil {
		panic(err)
	}
	fmt.Println(q)
	// Output: SELECT * WHERE { <http://example.com/s> <http://example.com/p> <http://example.com/o> . }
}
