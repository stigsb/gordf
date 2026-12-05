package sparql

import (
	"fmt"

	"github.com/stigsb/gordf/rdf"
)

// Port of spargebra's term.rs, the parts that queries use. The RDF terms
// themselves come from package rdf.
//
// divergence: spargebra's term enums (TermPattern, NamedNodePattern,
// GroundTerm) hold oxrdf terms. Go cannot add methods to the rdf types, so
// these are open interfaces documented with the concrete types they hold,
// and the printer switches on the concrete type.

// TermPattern is a term or a variable in a triple pattern: an
// [rdf.NamedNode], [rdf.BlankNode], [rdf.Literal], [rdf.Variable] or, in
// SPARQL 1.2, a [TripleTermPattern].
type TermPattern interface {
	fmt.Stringer
}

// NamedNodePattern is an [rdf.NamedNode] or an [rdf.Variable].
type NamedNodePattern interface {
	fmt.Stringer
}

// GroundTerm is a term without variables or blank nodes, as used in VALUES:
// an [rdf.NamedNode], an [rdf.Literal] or an [rdf.TripleTerm] whose parts
// are themselves ground. spargebra's GroundTriple prints the same as
// rdf.TripleTerm, so this port uses rdf.TripleTerm for it.
type GroundTerm = rdf.Term

// TriplePattern is a triple pattern.
type TriplePattern struct {
	Subject   TermPattern
	Predicate NamedNodePattern
	Object    TermPattern
}

// String returns "subject predicate object".
func (t TriplePattern) String() string { return string(t.appendTo(nil)) }

func (t TriplePattern) appendTo(dst []byte) []byte {
	dst = appendTermPattern(dst, t.Subject)
	dst = append(dst, ' ')
	dst = appendTermPattern(dst, t.Predicate)
	dst = append(dst, ' ')
	return appendTermPattern(dst, t.Object)
}

// TripleTermPattern is a triple pattern used as a term (SPARQL 1.2):
// spargebra's TermPattern::Triple.
type TripleTermPattern struct{ Triple TriplePattern }

// String returns "<<( subject predicate object )>>".
func (t TripleTermPattern) String() string { return string(appendTermPattern(nil, t)) }

// appendTermPattern appends the Display form of a term pattern, a named
// node pattern or a ground term.
func appendTermPattern(dst []byte, t fmt.Stringer) []byte {
	switch t := t.(type) {
	case rdf.NamedNode:
		return t.AppendTo(dst)
	case rdf.BlankNode:
		return t.AppendTo(dst)
	case rdf.Literal:
		return t.AppendTo(dst)
	case rdf.Variable:
		return appendVariable(dst, t)
	case TripleTermPattern:
		dst = append(dst, "<<( "...)
		dst = t.Triple.appendTo(dst)
		return append(dst, " )>>"...)
	case rdf.TripleTerm:
		return t.AppendTo(dst)
	case nil:
		return dst
	}
	return append(dst, t.String()...)
}

func appendVariable(dst []byte, v rdf.Variable) []byte {
	dst = append(dst, '?')
	return append(dst, v.Name()...)
}
