package rdf

import (
	"strings"
	"testing"
)

// Ports of oxrdf 0.3.3's inline tests (serde and float conversions are not
// ported).

func TestSimpleLiteralEquality(t *testing.T) {
	if NewSimpleLiteral("foo") != NewTypedLiteral("foo", XSDString) {
		t.Error("simple literal differs from xsd:string typed literal")
	}
}

func TestBlankNodeFromUniqueID(t *testing.T) {
	if got := NewBlankNodeFromUniqueID(0, 0x42).ID(); got != "42" {
		t.Errorf("partial: %q", got)
	}
	if got := NewBlankNodeFromUniqueID(0x7777_6666_5555_4444, 0x3333_2222_1111_0000).ID(); got != "77776666555544443333222211110000" {
		t.Errorf("full: %q", got)
	}
	if got := NewBlankNodeFromUniqueID(1, 0x42).ID(); got != "10000000000000042" {
		t.Errorf("padding: %q", got)
	}
}

func TestBlankNodeValidation(t *testing.T) {
	for id, ok := range map[string]bool{"": false, "a": true, "-": false, "a-": true, ".": false, "a.": false, "a.a": true} {
		if _, err := NewBlankNode(id); (err == nil) != ok {
			t.Errorf("NewBlankNode(%q) error = %v", id, err)
		}
	}
}

func TestBlankNodeNumerical(t *testing.T) {
	b, err := NewBlankNode("100a")
	if err != nil || b != NewBlankNodeFromUniqueID(0, 0x100a) {
		t.Errorf("100a: %v %v", b, err)
	}
	if hi, lo, ok := b.UniqueID(); !ok || hi != 0 || lo != 0x100a {
		t.Errorf("UniqueID = %x %x %v", hi, lo, ok)
	}
	b, _ = NewBlankNode("100A")
	if b == NewBlankNodeFromUniqueID(0, 0x100a) {
		t.Error("100A equals 0x100a")
	}
	for _, id := range []string{"100A", "0a", "zzz", strings.Repeat("f", 33)} {
		if _, _, ok := NewBlankNodeUnchecked(id).UniqueID(); ok {
			t.Errorf("UniqueID(%q) ok", id)
		}
	}
}

func TestNamedNodeConstruction(t *testing.T) {
	n, err := NewNamedNode("http://example.org/")
	if err != nil || n.IRI() != "http://example.org/" {
		t.Errorf("%v %v", n, err)
	}
	if _, err := NewNamedNode("relative"); err == nil {
		t.Error("relative IRI accepted")
	}
}

func TestTripleTermParsing(t *testing.T) {
	term, err := ParseTerm(`"exé\U000000E9"`)
	if err != nil || term != NewSimpleLiteral("exéé") {
		t.Errorf("literal: %v %v", term, err)
	}
	term, err = ParseTerm(`<http://example.com/é\U000000E9>`)
	if err != nil || term != NewNamedNodeUnchecked("http://example.com/éé") {
		t.Errorf("named node: %v %v", term, err)
	}
	term, err = ParseTerm(`<<( _:s <http://example.com/p> "o" )>>`)
	want := TripleTerm{Triple{NewBlankNodeUnchecked("s"), NewNamedNodeUnchecked("http://example.com/p"), NewSimpleLiteral("o")}}
	if err != nil || term != want {
		t.Errorf("triple term: %v %v", term, err)
	}
}

// Go-specific tests.

func TestTermsAreComparable(t *testing.T) {
	p := NewNamedNodeUnchecked("http://e/p")
	inner := Triple{NewBlankNodeUnchecked("a"), p, NewSimpleLiteral("x")}
	set := map[Triple]bool{}
	set[Triple{NewNamedNodeUnchecked("http://e/s"), p, TripleTerm{inner}}] = true
	again := Triple{NewNamedNodeUnchecked("http://e/s"), p, TripleTerm{Triple{NewBlankNodeUnchecked("a"), p, NewSimpleLiteral("x")}}}
	if !set[again] {
		t.Error("equal triples with triple terms are not equal map keys")
	}
	lit, _ := NewLanguageTaggedLiteral("x", "EN")
	if lit != NewLanguageTaggedLiteralUnchecked("x", "en") {
		t.Error("language tag not lower-cased")
	}
}

func TestFreshBlankNode(t *testing.T) {
	seen := map[BlankNode]bool{}
	for i := 0; i < 1000; i++ {
		b := FreshBlankNode()
		if c := b.ID()[0]; c < 'a' || c > 'f' {
			t.Fatalf("label %q does not start with a to f", b.ID())
		}
		if _, err := NewBlankNode(b.ID()); err != nil {
			t.Fatalf("label %q invalid", b.ID())
		}
		if seen[b] {
			t.Fatalf("duplicate %q", b.ID())
		}
		seen[b] = true
	}
}

func TestQuadString(t *testing.T) {
	tr := Triple{NewNamedNodeUnchecked("http://e/s"), NewNamedNodeUnchecked("http://e/p"), NewSimpleLiteral("o")}
	for _, q := range []Quad{tr.InGraph(nil), tr.InGraph(DefaultGraph{})} {
		if got := q.String(); got != `<http://e/s> <http://e/p> "o"` {
			t.Errorf("default graph quad = %q", got)
		}
	}
	if got := tr.InGraph(NewBlankNodeUnchecked("g")).String(); got != `<http://e/s> <http://e/p> "o" _:g` {
		t.Errorf("named graph quad = %q", got)
	}
}

func TestDatatype(t *testing.T) {
	l, _ := NewDirectionalLanguageTaggedLiteral("x", "en", RTL)
	cases := map[Literal]NamedNode{
		NewSimpleLiteral("x"):                        XSDString,
		NewLanguageTaggedLiteralUnchecked("x", "en"): RDFLangString,
		l:                                RDFDirLangString,
		NewTypedLiteral("1", XSDInteger): XSDInteger,
	}
	for lit, want := range cases {
		if got := lit.Datatype(); got != want {
			t.Errorf("%v.Datatype() = %v, want %v", lit, got, want)
		}
	}
}

func TestAppendQuotedInvalidUTF8(t *testing.T) {
	if got := string(AppendQuoted(nil, "a\xffb")); got != "\"a\xffb\"" {
		t.Errorf("got %q", got)
	}
	if _, err := NewBlankNode("a\xff"); err == nil {
		t.Error("blank node label with invalid UTF-8 accepted")
	}
}
