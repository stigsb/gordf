package rdfxml

import (
	"bytes"
	"errors"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/stigsb/gordf/rdf"
)

func nn(s string) rdf.NamedNode { return rdf.NewNamedNodeUnchecked(s) }

func serialize(t testing.TB, s Serializer, triples []rdf.Triple) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := s.ForWriter(&buf)
	for _, tr := range triples {
		if err := w.SerializeTriple(tr); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Finish(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Upstream doc test of RdfXmlSerializer and for_writer.
func TestSerializerPrefix(t *testing.T) {
	s, err := NewSerializer().WithPrefix("schema", "http://schema.org/")
	if err != nil {
		t.Fatal(err)
	}
	got := serialize(t, s, []rdf.Triple{
		{Subject: nn("http://example.com#me"), Predicate: rdf.RDFType, Object: nn("http://schema.org/Person")},
		{Subject: nn("http://example.com#me"), Predicate: nn("http://schema.org/name"), Object: rdf.NewLanguageTaggedLiteralUnchecked("Foo Bar", "en")},
	})
	want := "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<rdf:RDF xmlns:schema=\"http://schema.org/\" xmlns:rdf=\"http://www.w3.org/1999/02/22-rdf-syntax-ns#\" xmlns:its=\"http://www.w3.org/2005/11/its\">\n\t<schema:Person rdf:about=\"http://example.com#me\">\n\t\t<schema:name xml:lang=\"en\">Foo Bar</schema:name>\n\t</schema:Person>\n</rdf:RDF>"
	if string(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// Upstream doc test of RdfXmlSerializer::with_base_iri.
func TestSerializerBaseIRI(t *testing.T) {
	s, err := NewSerializer().WithBaseIRI("http://example.com")
	if err != nil {
		t.Fatal(err)
	}
	if s, err = s.WithPrefix("ex", "http://example.com/ns#"); err != nil {
		t.Fatal(err)
	}
	got := serialize(t, s, []rdf.Triple{
		{Subject: nn("http://example.com#me"), Predicate: nn("http://www.w3.org/1999/02/22-rdf-syntax-ns#type"), Object: nn("http://example.com/ns#Person")},
		{Subject: nn("http://example.com#me"), Predicate: nn("http://example.com/ns#parent"), Object: nn("http://example.com#other")},
	})
	want := "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<rdf:RDF xml:base=\"http://example.com\" xmlns:ex=\"http://example.com/ns#\" xmlns:rdf=\"http://www.w3.org/1999/02/22-rdf-syntax-ns#\" xmlns:its=\"http://www.w3.org/2005/11/its\">\n\t<ex:Person rdf:about=\"#me\">\n\t\t<ex:parent rdf:resource=\"#other\"/>\n\t</ex:Person>\n</rdf:RDF>"
	if string(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// Upstream unit test test_split_iri.
func TestSplitIRI(t *testing.T) {
	for _, c := range [][3]string{
		{"http://schema.org/Person", "http://schema.org/", "Person"},
		{"http://schema.org/", "http://schema.org/", ""},
		{"http://schema.org#foo", "http://schema.org#", "foo"},
		{"urn:isbn:foo", "urn:isbn:", "foo"},
	} {
		if a, b := splitIRI(c[0]); a != c[1] || b != c[2] {
			t.Errorf("splitIRI(%q) = %q, %q", c[0], a, b)
		}
	}
}

// Upstream unit test test_custom_rdf_ns.
func TestCustomRDFNamespace(t *testing.T) {
	s, err := NewSerializer().WithPrefix("rdf", "http://example.com/")
	if err != nil {
		t.Fatal(err)
	}
	got := serialize(t, s, nil)
	want := "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<rdf:RDF xmlns:rdf=\"http://www.w3.org/1999/02/22-rdf-syntax-ns#\" xmlns:its=\"http://www.w3.org/2005/11/its\">\n</rdf:RDF>"
	if string(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// Upstream unit test test_custom_empty_ns.
func TestCustomEmptyNamespace(t *testing.T) {
	s, err := NewSerializer().WithPrefix("", "http://example.com/")
	if err != nil {
		t.Fatal(err)
	}
	got := serialize(t, s, []rdf.Triple{
		{Subject: nn("http://example.com/s"), Predicate: rdf.RDFType, Object: nn("http://example.org/o")},
		{Subject: nn("http://example.com/s"), Predicate: nn("http://example.com/p"), Object: nn("http://example.com/o2")},
	})
	want := "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<rdf:RDF xmlns=\"http://example.com/\" xmlns:rdf=\"http://www.w3.org/1999/02/22-rdf-syntax-ns#\" xmlns:its=\"http://www.w3.org/2005/11/its\">\n\t<oxprefix:o xmlns:oxprefix=\"http://example.org/\" rdf:about=\"http://example.com/s\">\n\t\t<p rdf:resource=\"http://example.com/o2\"/>\n\t</oxprefix:o>\n</rdf:RDF>"
	if string(got) != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestSerializerReservedPredicate(t *testing.T) {
	var buf bytes.Buffer
	w := NewSerializer().ForWriter(&buf)
	err := w.SerializeTriple(rdf.Triple{Subject: nn("http://example.com/s"), Predicate: nn(rdfNS + "li"), Object: nn("http://example.com/o")})
	if !errors.Is(err, ErrReservedPredicate) {
		t.Fatalf("got %v", err)
	}
}

// Every kind of object, including directional literals and triple terms.
func TestSerializerTerms(t *testing.T) {
	b := rdf.NewBlankNodeUnchecked("b1")
	triples := []rdf.Triple{
		{Subject: b, Predicate: nn("http://example.com/p"), Object: rdf.NewDirectionalLanguageTaggedLiteralUnchecked("x<&>\"'", "ar", rdf.RTL)},
		{Subject: b, Predicate: nn("http://example.com/p"), Object: rdf.NewTypedLiteral("1", nn("http://www.w3.org/2001/XMLSchema#integer"))},
		{Subject: b, Predicate: nn("http://example.com/q"), Object: rdf.TripleTerm{Triple: rdf.Triple{Subject: nn("http://example.com/s"), Predicate: nn("http://example.com/r"), Object: rdf.NewSimpleLiteral("")}}},
		{Subject: nn("http://example.com/s"), Predicate: nn("http://example.com/q"), Object: b},
	}
	out := serialize(t, NewSerializer(), triples)
	want := `<?xml version="1.0" encoding="UTF-8"?>
<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" xmlns:its="http://www.w3.org/2005/11/its">
	<rdf:Description rdf:nodeID="b1">
		<p xmlns="http://example.com/" xml:lang="ar" rdf:version="1.2-basic" its:version="2.0" its:dir="rtl">x&lt;&amp;&gt;&quot;&apos;</p>
		<p xmlns="http://example.com/" rdf:datatype="http://www.w3.org/2001/XMLSchema#integer">1</p>
		<q xmlns="http://example.com/" rdf:version="1.2" rdf:parseType="Triple">
			<rdf:Description rdf:about="http://example.com/s">
				<r xmlns="http://example.com/"></r>
			</rdf:Description>
		</q>
	</rdf:Description>
	<rdf:Description rdf:about="http://example.com/s">
		<q xmlns="http://example.com/" rdf:nodeID="b1"/>
	</rdf:Description>
</rdf:RDF>`
	if string(out) != want {
		t.Fatalf("got\n%s\nwant\n%s", out, want)
	}
	assertRoundTrip(t, "terms", triples)
}

func sortedLines(b []byte) []string {
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	sort.Strings(lines)
	return lines
}

// assertRoundTrip serializes triples, parses them back and checks that the
// graph is the same. Blank node labels survive (rdf:nodeID), so the
// triples must be equal as they are; their order must be equal too after
// relabelling.
func assertRoundTrip(t testing.TB, name string, triples []rdf.Triple) {
	t.Helper()
	out := serialize(t, NewSerializer(), triples)
	back, err := parseAll(NewParser(), out)
	if err != nil {
		t.Errorf("%s: reparse: %v\n%s", name, err, out)
		return
	}
	if !bytes.Equal(canonical(back), canonical(triples)) {
		t.Errorf("%s: round trip differs\nserialized:\n%s\nback:\n%s\nwant:\n%s", name, out, canonical(back), canonical(triples))
		return
	}
	var raw, rawBack []byte
	for _, tr := range triples {
		raw = append(tr.AppendTo(raw), '\n')
	}
	for _, tr := range back {
		rawBack = append(tr.AppendTo(rawBack), '\n')
	}
	if !bytes.Equal(raw, rawBack) {
		t.Errorf("%s: blank node labels changed", name)
	}
}

// TestRoundTrip serializes every graph the golden inputs give and parses
// it back.
func TestRoundTrip(t *testing.T) {
	n := 0
	for _, c := range goldenCases(t) {
		if c.want == nil {
			continue
		}
		input, err := os.ReadFile(c.src)
		if err != nil {
			t.Fatal(err)
		}
		p, _ := NewParser().WithBaseIRI(c.base)
		triples, err := parseAll(p, input)
		if err != nil {
			t.Fatal(err)
		}
		assertRoundTrip(t, c.name, triples)
		n++
	}
	t.Logf("%d graphs round-tripped", n)
}
