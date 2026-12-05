package rdfio_test

import (
	"fmt"

	"github.com/stigsb/gordf/rdfio"
)

func ExampleFromMediaType() {
	f, ok := rdfio.FromMediaType("text/turtle; charset=utf-8")
	fmt.Println(f, ok, f == rdfio.Turtle, f.FileExtension())
	// Output: Turtle true true ttl
}
