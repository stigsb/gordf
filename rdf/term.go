package rdf

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"unicode/utf8"

	iri "github.com/stigsb/goiri"
	"github.com/stigsb/gordf/langtag"
)

// Term is an RDF term: a [NamedNode], [BlankNode], [Literal] or, in RDF 1.2,
// a [TripleTerm].
//
// All terms are comparable values: two terms are the same RDF term exactly
// when they are == in Go. String returns the canonical N-Triples form, the
// same bytes as oxrdf's Display.
type Term interface {
	fmt.Stringer
	// AppendTo appends the canonical N-Triples form to dst.
	AppendTo(dst []byte) []byte
	isTerm()
}

// Subject is a term allowed in subject position: a [NamedNode] or a
// [BlankNode]. Port of oxrdf's NamedOrBlankNode.
type Subject interface {
	Term
	isSubject()
}

// GraphName names the graph a [Quad] is in: a [NamedNode], a [BlankNode] or
// [DefaultGraph].
type GraphName interface {
	fmt.Stringer
	AppendTo(dst []byte) []byte
	isGraphName()
}

// NamedNode is an IRI used as an RDF term.
//
// The zero value is the empty IRI, which is not valid; build NamedNodes with
// [NewNamedNode].
type NamedNode struct{ iri string }

// NewNamedNode checks that s is an absolute IRI and returns it as a
// NamedNode.
func NewNamedNode(s string) (NamedNode, error) {
	if _, err := iri.Parse(s); err != nil {
		return NamedNode{}, err
	}
	return NamedNode{s}, nil
}

// NewNamedNodeUnchecked returns s as a NamedNode without checking it.
func NewNamedNodeUnchecked(s string) NamedNode { return NamedNode{s} }

// IRI returns the IRI, without angle brackets.
func (n NamedNode) IRI() string { return n.iri }

// String returns "<" + IRI + ">".
func (n NamedNode) String() string { return string(n.AppendTo(nil)) }

// AppendTo implements [Term].
func (n NamedNode) AppendTo(dst []byte) []byte {
	dst = append(dst, '<')
	dst = append(dst, n.iri...)
	return append(dst, '>')
}

func (NamedNode) isTerm()      {}
func (NamedNode) isSubject()   {}
func (NamedNode) isGraphName() {}

// BlankNode is an RDF blank node, identified by a label.
type BlankNode struct{ id string }

// ErrBlankNodeID is returned for an invalid blank node identifier.
var ErrBlankNodeID = errors.New("The blank node identifier is invalid")

// NewBlankNode checks that id is a valid blank node label (the
// BLANK_NODE_LABEL production of N-Triples, without "_:") and returns it as
// a BlankNode.
func NewBlankNode(id string) (BlankNode, error) {
	if !validBlankNodeID(id) {
		return BlankNode{}, ErrBlankNodeID
	}
	return BlankNode{id}, nil
}

// NewBlankNodeUnchecked returns a BlankNode with the label id, without
// checking it.
func NewBlankNodeUnchecked(id string) BlankNode { return BlankNode{id} }

// NewBlankNodeFromUniqueID returns the blank node whose label is the 128-bit
// number hi<<64|lo in lower case hex, without leading zeros.
func NewBlankNodeFromUniqueID(hi, lo uint64) BlankNode {
	return BlankNode{hex128(hi, lo)}
}

// FreshBlankNode returns a blank node with a random 128-bit label. The label
// starts with a letter (a to f), so it is also valid in RDF/XML. Port of
// oxrdf's BlankNode::default.
func FreshBlankNode() BlankNode {
	for {
		id := hex128(rand.Uint64(), rand.Uint64())
		if id[0] >= 'a' && id[0] <= 'f' {
			return BlankNode{id}
		}
	}
}

// ID returns the label, without "_:".
func (b BlankNode) ID() string { return b.id }

// UniqueID returns the label read as a 128-bit hex number, when it is one:
// only digits and a to f, no leading zero, at most 32 digits. oxrdf stores
// such labels as numbers.
func (b BlankNode) UniqueID() (hi, lo uint64, ok bool) {
	id := b.id
	if id == "" || id[0] == '0' || len(id) > 32 {
		return 0, 0, false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return 0, 0, false
		}
	}
	if len(id) > 16 {
		hi, _ = strconv.ParseUint(id[:len(id)-16], 16, 64)
		lo, _ = strconv.ParseUint(id[len(id)-16:], 16, 64)
	} else {
		lo, _ = strconv.ParseUint(id, 16, 64)
	}
	return hi, lo, true
}

// String returns "_:" + label.
func (b BlankNode) String() string { return string(b.AppendTo(nil)) }

// AppendTo implements [Term].
func (b BlankNode) AppendTo(dst []byte) []byte {
	dst = append(dst, "_:"...)
	return append(dst, b.id...)
}

func (BlankNode) isTerm()      {}
func (BlankNode) isSubject()   {}
func (BlankNode) isGraphName() {}

func hex128(hi, lo uint64) string {
	if hi == 0 {
		return strconv.FormatUint(lo, 16)
	}
	l := strconv.FormatUint(lo, 16)
	return strconv.FormatUint(hi, 16) + strings.Repeat("0", 16-len(l)) + l
}

// BaseDirection is the initial text direction of a directional
// language-tagged string (RDF 1.2).
type BaseDirection uint8

const (
	// NoDirection marks a literal without a base direction.
	NoDirection BaseDirection = iota
	// LTR is left to right.
	LTR
	// RTL is right to left.
	RTL
)

// String returns "ltr", "rtl", or "" for NoDirection.
func (d BaseDirection) String() string {
	switch d {
	case LTR:
		return "ltr"
	case RTL:
		return "rtl"
	}
	return ""
}

// Literal is an RDF literal: a simple literal (datatype xsd:string), a
// language-tagged string, a directional language-tagged string, or a typed
// literal.
//
// The zero value is the simple literal "".
type Literal struct {
	value     string
	language  string
	direction BaseDirection
	datatype  string // empty for simple and language-tagged literals
}

// NewSimpleLiteral returns a literal with datatype xsd:string.
func NewSimpleLiteral(value string) Literal { return Literal{value: value} }

// NewTypedLiteral returns a literal with the given datatype. With
// xsd:string it is the same as [NewSimpleLiteral].
func NewTypedLiteral(value string, datatype NamedNode) Literal {
	if datatype.iri == XSDString.iri {
		return Literal{value: value}
	}
	return Literal{value: value, datatype: datatype.iri}
}

// NewLanguageTaggedLiteral returns a language-tagged string. The tag is
// lower-cased and must be well formed.
func NewLanguageTaggedLiteral(value, language string) (Literal, error) {
	language = asciiLower(language)
	if _, err := langtag.Parse(language); err != nil {
		return Literal{}, err
	}
	return Literal{value: value, language: language}, nil
}

// NewLanguageTaggedLiteralUnchecked returns a language-tagged string
// without checking or lower-casing the tag.
func NewLanguageTaggedLiteralUnchecked(value, language string) Literal {
	return Literal{value: value, language: language}
}

// NewDirectionalLanguageTaggedLiteral returns an RDF 1.2 directional
// language-tagged string. The tag is lower-cased and must be well formed.
// direction must be [LTR] or [RTL].
func NewDirectionalLanguageTaggedLiteral(value, language string, direction BaseDirection) (Literal, error) {
	l, err := NewLanguageTaggedLiteral(value, language)
	if err != nil {
		return Literal{}, err
	}
	l.direction = direction
	return l, nil
}

// NewDirectionalLanguageTaggedLiteralUnchecked is
// [NewDirectionalLanguageTaggedLiteral] without checks.
func NewDirectionalLanguageTaggedLiteralUnchecked(value, language string, direction BaseDirection) Literal {
	return Literal{value: value, language: language, direction: direction}
}

// Value returns the lexical form.
func (l Literal) Value() string { return l.value }

// Language returns the language tag and whether there is one.
func (l Literal) Language() (string, bool) { return l.language, l.language != "" }

// Direction returns the base direction, or [NoDirection].
func (l Literal) Direction() BaseDirection { return l.direction }

// Datatype returns the datatype: rdf:dirLangString for directional
// language-tagged strings, rdf:langString for other language-tagged
// strings, xsd:string for simple literals.
func (l Literal) Datatype() NamedNode {
	switch {
	case l.direction != NoDirection:
		return RDFDirLangString
	case l.language != "":
		return RDFLangString
	case l.datatype == "":
		return XSDString
	}
	return NamedNode{l.datatype}
}

// String returns the canonical N-Triples form.
func (l Literal) String() string { return string(l.AppendTo(nil)) }

// AppendTo implements [Term].
func (l Literal) AppendTo(dst []byte) []byte {
	dst = AppendQuoted(dst, l.value)
	switch {
	case l.direction != NoDirection:
		dst = append(dst, '@')
		dst = append(dst, l.language...)
		dst = append(dst, "--"...)
		dst = append(dst, l.direction.String()...)
	case l.language != "":
		dst = append(dst, '@')
		dst = append(dst, l.language...)
	case l.datatype != "":
		dst = append(dst, "^^"...)
		dst = NamedNode{l.datatype}.AppendTo(dst)
	}
	return dst
}

func (Literal) isTerm() {}

// AppendQuoted appends s as an N-Triples string literal, with the quotes.
// Port of oxrdf's print_quoted_str.
//
// divergence: Rust strings are always valid UTF-8. Invalid bytes in s are
// copied through unchanged.
func AppendQuoted(dst []byte, s string) []byte {
	dst = append(dst, '"')
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			switch c {
			case '\b':
				dst = append(dst, `\b`...)
			case '\t':
				dst = append(dst, `\t`...)
			case '\n':
				dst = append(dst, `\n`...)
			case '\f':
				dst = append(dst, `\f`...)
			case '\r':
				dst = append(dst, `\r`...)
			case '"':
				dst = append(dst, `\"`...)
			case '\\':
				dst = append(dst, `\\`...)
			default:
				if c < 0x20 || c == 0x7F {
					dst = appendUEscape(dst, rune(c))
				} else {
					dst = append(dst, c)
				}
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == 0xFFFE || r == 0xFFFF {
			dst = appendUEscape(dst, r)
		} else {
			dst = append(dst, s[i:i+size]...)
		}
		i += size
	}
	return append(dst, '"')
}

func appendUEscape(dst []byte, r rune) []byte {
	const hex = "0123456789ABCDEF"
	return append(dst, '\\', 'u', hex[r>>12&0xF], hex[r>>8&0xF], hex[r>>4&0xF], hex[r&0xF])
}

func asciiLower(s string) string {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 'A' && c <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				if b[j] >= 'A' && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return s
}

// Triple is an RDF triple. To use one as a term (RDF 1.2), wrap it in a
// [TripleTerm].
type Triple struct {
	Subject   Subject
	Predicate NamedNode
	Object    Term
}

// String returns "subject predicate object", without the final " .".
func (t Triple) String() string { return string(t.AppendTo(nil)) }

// AppendTo appends "subject predicate object" to dst.
func (t Triple) AppendTo(dst []byte) []byte {
	dst = t.Subject.AppendTo(dst)
	dst = append(dst, ' ')
	dst = t.Predicate.AppendTo(dst)
	dst = append(dst, ' ')
	return t.Object.AppendTo(dst)
}

// InGraph returns the triple as a quad in graph g.
func (t Triple) InGraph(g GraphName) Quad {
	return Quad{Subject: t.Subject, Predicate: t.Predicate, Object: t.Object, Graph: g}
}

// TripleTerm is an RDF 1.2 triple term: a triple used as the object of
// another triple. Port of oxrdf's Term::Triple.
type TripleTerm struct{ Triple Triple }

// String returns "<<( subject predicate object )>>".
func (t TripleTerm) String() string { return string(t.AppendTo(nil)) }

// AppendTo implements [Term].
func (t TripleTerm) AppendTo(dst []byte) []byte {
	dst = append(dst, "<<( "...)
	dst = t.Triple.AppendTo(dst)
	return append(dst, " )>>"...)
}

func (TripleTerm) isTerm() {}

// DefaultGraph is the [GraphName] of the default graph.
type DefaultGraph struct{}

// String returns "DEFAULT".
func (DefaultGraph) String() string { return "DEFAULT" }

// AppendTo appends "DEFAULT".
func (DefaultGraph) AppendTo(dst []byte) []byte { return append(dst, "DEFAULT"...) }

func (DefaultGraph) isGraphName() {}

// Quad is a triple in a named graph or the default graph. A nil Graph means
// the default graph.
type Quad struct {
	Subject   Subject
	Predicate NamedNode
	Object    Term
	Graph     GraphName
}

// Triple returns the quad without its graph.
func (q Quad) Triple() Triple {
	return Triple{Subject: q.Subject, Predicate: q.Predicate, Object: q.Object}
}

// InDefaultGraph reports whether the quad is in the default graph.
func (q Quad) InDefaultGraph() bool {
	switch q.Graph.(type) {
	case nil, DefaultGraph:
		return true
	}
	return false
}

// String returns "subject predicate object graph", leaving out the graph
// for the default graph, without the final " .".
func (q Quad) String() string {
	dst := q.Triple().AppendTo(nil)
	if !q.InDefaultGraph() {
		dst = append(dst, ' ')
		dst = q.Graph.AppendTo(dst)
	}
	return string(dst)
}

// Variable is a SPARQL query variable.
type Variable struct{ name string }

// ErrVariableName is returned for an invalid variable name.
var ErrVariableName = errors.New("The variable name is invalid")

// NewVariable checks that name is a valid SPARQL VARNAME and returns it as
// a Variable.
func NewVariable(name string) (Variable, error) {
	if !validVariableName(name) {
		return Variable{}, ErrVariableName
	}
	return Variable{name}, nil
}

// NewVariableUnchecked returns a Variable without checking its name.
func NewVariableUnchecked(name string) Variable { return Variable{name} }

// Name returns the name, without "?".
func (v Variable) Name() string { return v.name }

// String returns "?" + name.
func (v Variable) String() string { return "?" + v.name }

func validBlankNodeID(id string) bool {
	if id == "" || !utf8.ValidString(id) {
		return false
	}
	front, size := utf8.DecodeRuneInString(id)
	if !(front >= '0' && front <= '9' || front == '_' || front == ':' || isPNCharsBase(front)) {
		return false
	}
	for _, c := range id[size:] {
		if !(c == '.' || c == '-' || c >= '0' && c <= '9' || c == '_' || c == ':' ||
			c == 0xB7 || c >= 0x300 && c <= 0x36F || c >= 0x203F && c <= 0x2040 ||
			isPNCharsBase(c)) {
			return false
		}
	}
	// It must not end with a dot.
	return !strings.HasSuffix(id, ".")
}

func validVariableName(name string) bool {
	if name == "" || !utf8.ValidString(name) {
		return false
	}
	front, size := utf8.DecodeRuneInString(name)
	if !(front >= '0' && front <= '9' || front == '_' || front == ':' || isPNCharsBase(front)) {
		return false
	}
	for _, c := range name[size:] {
		if !(c >= '0' && c <= '9' || c == '_' ||
			c == 0xB7 || c >= 0x300 && c <= 0x36F || c >= 0x203F && c <= 0x2040 ||
			isPNCharsBase(c)) {
			return false
		}
	}
	return true
}

// isPNCharsBase is PN_CHARS_BASE. Callers must reject invalid UTF-8 first:
// it decodes to U+FFFD, which is in range.
func isPNCharsBase(c rune) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' ||
		c >= 0xC0 && c <= 0xD6 || c >= 0xD8 && c <= 0xF6 || c >= 0xF8 && c <= 0x2FF ||
		c >= 0x370 && c <= 0x37D || c >= 0x37F && c <= 0x1FFF || c >= 0x200C && c <= 0x200D ||
		c >= 0x2070 && c <= 0x218F || c >= 0x2C00 && c <= 0x2FEF || c >= 0x3001 && c <= 0xD7FF ||
		c >= 0xF900 && c <= 0xFDCF || c >= 0xFDF0 && c <= 0xFFFD || c >= 0x10000 && c <= 0xEFFFF
}
