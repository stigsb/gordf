package ttl_test

import (
	"fmt"
	"os"

	"github.com/stigsb/gordf/rdf"
	"github.com/stigsb/gordf/ttl"
)

func Example() {
	doc := `@base <http://example.com/> .
@prefix schema: <http://schema.org/> .
<foo> a schema:Person ;
    schema:name "Foo" .
_:bar a schema:Person .`

	p, err := ttl.NewTurtleParser()
	if err != nil {
		panic(err)
	}
	r := p.ParseString(doc)
	var triples []rdf.Triple
	for t, err := range r.All() {
		if err != nil {
			panic(err)
		}
		triples = append(triples, t)
	}
	for name, iri := range r.Prefixes() {
		fmt.Println("prefix", name, iri)
	}

	s, err := ttl.NewTurtleSerializer(os.Stdout, ttl.WithPrefix("schema", "http://schema.org/"))
	if err != nil {
		panic(err)
	}
	for _, t := range triples {
		if err := s.Serialize(t); err != nil {
			panic(err)
		}
	}
	if err := s.Close(); err != nil {
		panic(err)
	}
	// Output:
	// prefix schema http://schema.org/
	// @prefix schema: <http://schema.org/> .
	// <http://example.com/foo> a schema:Person ;
	// 	schema:name "Foo" .
	// _:bar a schema:Person .
}
