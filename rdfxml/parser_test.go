package rdfxml

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stigsb/gordf/rdf"
)

const peopleDoc = `<?xml version="1.0"?>
<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" xmlns:schema="http://schema.org/">
 <rdf:Description rdf:about="http://example.com/foo">
   <rdf:type rdf:resource="http://schema.org/Person" />
   <schema:name>Foo</schema:name>
 </rdf:Description>
 <schema:Person rdf:about="http://example.com/bar" schema:name="Bar" />
</rdf:RDF>`

func countPeople(t *testing.T, rp *ReaderParser) {
	t.Helper()
	person := rdf.NewNamedNodeUnchecked("http://schema.org/Person")
	count := 0
	for triple, err := range rp.All() {
		if err != nil {
			t.Fatal(err)
		}
		if triple.Predicate == rdf.RDFType && triple.Object == person {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("got %d people, want 2", count)
	}
}

// Upstream doc tests of RdfXmlParser, for_reader and for_slice.
func TestCountPeople(t *testing.T) {
	countPeople(t, NewParser().ForReader(strings.NewReader(peopleDoc)))
	countPeople(t, NewParser().ForSlice([]byte(peopleDoc)))
	// One byte at a time, to exercise the buffering.
	countPeople(t, NewParser().ForReader(iotest.OneByteReader(strings.NewReader(peopleDoc))))
}

// Upstream doc test of ReaderRdfXmlParser::prefixes.
func TestPrefixes(t *testing.T) {
	p := NewParser().ForReader(strings.NewReader(peopleDoc))
	if got := collectPrefixes(p); len(got) != 0 {
		t.Fatalf("prefixes before parsing: %v", got)
	}
	if _, err := p.Next(); err != nil {
		t.Fatal(err)
	}
	want := [][2]string{
		{"rdf", "http://www.w3.org/1999/02/22-rdf-syntax-ns#"},
		{"schema", "http://schema.org/"},
	}
	if got := collectPrefixes(p); !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func collectPrefixes(p *ReaderParser) [][2]string {
	var out [][2]string
	for k, v := range p.Prefixes() {
		out = append(out, [2]string{k, v})
	}
	return out
}

// Upstream doc test of ReaderRdfXmlParser::base_iri.
func TestBaseIRI(t *testing.T) {
	doc := `<?xml version="1.0"?>
<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" xml:base="http://example.com/">
 <rdf:Description rdf:about="foo">
   <rdf:type rdf:resource="http://schema.org/Person" />
 </rdf:Description>
</rdf:RDF>`
	p := NewParser().ForSlice([]byte(doc))
	if _, ok := p.BaseIRI(); ok {
		t.Fatal("base IRI before parsing")
	}
	tr, err := p.Next()
	if err != nil {
		t.Fatal(err)
	}
	if b, ok := p.BaseIRI(); !ok || b != "http://example.com/" {
		t.Fatalf("got %q %v", b, ok)
	}
	if got := tr.Subject.String(); got != "<http://example.com/foo>" {
		t.Fatalf("subject %s", got)
	}
}

func parseString(t *testing.T, p Parser, doc string) (string, error) {
	t.Helper()
	triples, err := parseAll(p, []byte(doc))
	return string(canonical(triples)), err
}

const rdfOpen = `<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" xmlns:ex="http://example.com/" xmlns:its="http://www.w3.org/2005/11/its">`

const oraclePath = "../tools/oracle/target/release/oracle"

// oracle runs the Rust oracle on doc, when it has been built (see
// tools/oracle). It returns ok=false when the oracle is not there.
func oracle(t *testing.T, base, doc string) (out, errMsg string, accepted, ok bool) {
	t.Helper()
	if _, err := os.Stat(oraclePath); err != nil {
		return "", "", false, false
	}
	args := []string{"rdf", "rdfxml"}
	if base != "" {
		args = append(args, base)
	}
	cmd := exec.Command(oraclePath, args...)
	cmd.Stdin = strings.NewReader(doc)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	b, err := cmd.Output()
	return string(b), strings.TrimSuffix(stderr.String(), "\n"), err == nil, true
}

// Hand-written cases for behaviour the W3C suite does not pin down. When
// the oracle is built, the outputs are also checked against oxrdfxml.
func TestCases(t *testing.T) {
	cases := []struct{ name, doc, want string }{
		{"li numbering", rdfOpen + `<rdf:Bag rdf:about="http://example.com/b"><rdf:li>a</rdf:li><rdf:li>b</rdf:li><rdf:_5>c</rdf:_5><rdf:li>d</rdf:li></rdf:Bag></rdf:RDF>`,
			`<http://example.com/b> <http://www.w3.org/1999/02/22-rdf-syntax-ns#type> <http://www.w3.org/1999/02/22-rdf-syntax-ns#Bag> .
<http://example.com/b> <http://www.w3.org/1999/02/22-rdf-syntax-ns#_1> "a" .
<http://example.com/b> <http://www.w3.org/1999/02/22-rdf-syntax-ns#_2> "b" .
<http://example.com/b> <http://www.w3.org/1999/02/22-rdf-syntax-ns#_5> "c" .
<http://example.com/b> <http://www.w3.org/1999/02/22-rdf-syntax-ns#_3> "d" .
`},
		{"lang inheritance", rdfOpen + `<rdf:Description rdf:about="http://example.com/s" xml:lang="EN-gb" ex:a="x"><ex:p>y</ex:p><ex:q xml:lang="fr">z</ex:q><ex:r rdf:parseType="Resource"><ex:t>w</ex:t></ex:r></rdf:Description></rdf:RDF>`, ""},
		{"crlf kept", rdfOpen + "<rdf:Description rdf:about=\"http://example.com/s\"><ex:p>a\r\nb</ex:p></rdf:Description></rdf:RDF>",
			"<http://example.com/s> <http://example.com/p> \"a\\r\\nb\" .\n"},
		{"xml literal", rdfOpen + `<rdf:Description rdf:about="http://example.com/s"><ex:p rdf:parseType="Literal"><a b='x"y' c="&amp;&#65;">t&lt;<![CDATA[<c>]]><!--no--></a><d/></ex:p></rdf:Description></rdf:RDF>`,
			`<http://example.com/s> <http://example.com/p> "<a b=\"x\"y\" c=\"&amp;&#65;\" xmlns:rdf=\"http://www.w3.org/1999/02/22-rdf-syntax-ns#\" xmlns:ex=\"http://example.com/\" xmlns:its=\"http://www.w3.org/2005/11/its\">t&lt;&lt;c&gt;</a><d xmlns:rdf=\"http://www.w3.org/1999/02/22-rdf-syntax-ns#\" xmlns:ex=\"http://example.com/\" xmlns:its=\"http://www.w3.org/2005/11/its\"></d>"^^<http://www.w3.org/1999/02/22-rdf-syntax-ns#XMLLiteral> .
`},
		{"its dir", rdfOpen + `<rdf:Description rdf:about="http://example.com/s" rdf:version="1.2" xml:lang="ar" its:dir="rtl" ex:a="x"><ex:p>y</ex:p><ex:q its:dir="ltr">z</ex:q></rdf:Description></rdf:RDF>`,
			`<http://example.com/s> <http://example.com/a> "x"@ar--rtl .
<http://example.com/s> <http://example.com/p> "y"@ar .
<http://example.com/s> <http://example.com/q> "z"@ar--ltr .
`},
		{"reification", rdfOpen + `<rdf:Description rdf:about="http://example.com/s"><ex:p rdf:ID="r">o</ex:p></rdf:Description></rdf:RDF>`, ""},
	}
	for _, c := range cases {
		const base = "http://example.com/doc"
		p, _ := NewParser().WithBaseIRI(base)
		got, err := parseString(t, p, c.doc)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if c.want != "" && got != c.want {
			t.Errorf("%s: got\n%s\nwant\n%s", c.name, got, c.want)
		}
		if want, _, accepted, ok := oracle(t, base, c.doc); ok && (!accepted || got != want) {
			t.Errorf("%s: oracle (accepted %v) says\n%s", c.name, accepted, want)
		}
	}
}

func TestErrors(t *testing.T) {
	cases := []struct{ name, doc, want string }{
		{"no namespace", `<RDF/>`, "XML namespaces are required in RDF/XML"},
		{"unknown prefix", `<foo:RDF/>`, "Unknown prefix foo:"},
		{"bad id", rdfOpen + `<rdf:Description rdf:ID="a:b"/></rdf:RDF>`, "a:b is not a valid rdf:ID value"},
		{"mismatched end", rdfOpen + `</rdf:Description>`, "ill-formed document: expected `</rdf:RDF>`, but `</rdf:Description>` was found"},
		{"unclosed tag", rdfOpen + `<rdf:Description`, "syntax error: tag not closed: `>` not found before end of input"},
		{"duplicate attribute", `<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" rdf:a="1" rdf:a="2"/>`,
			"error while parsing attribute: position 74: duplicated attribute, previous declaration at position 64"},
		{"encoding", `<?xml version="1.0" encoding="latin1"?><a/>`, "Only UTF-8 is supported by the RDF/XML parser"},
		{"empty literal", rdfOpen + `<rdf:Description><ex:p rdf:parseType="Literal"></ex:p></rdf:Description></rdf:RDF>`,
			"No value found for rdf:XMLLiteral value of property <http://example.com/p>"},
		{"entity", rdfOpen + `<rdf:Description><ex:p>&foo;</ex:p></rdf:Description></rdf:RDF>`, "at 1..4: unrecognized entity `foo`"},
	}
	for _, c := range cases {
		_, err := parseString(t, NewParser(), c.doc)
		if _, msg, accepted, ok := oracle(t, "", c.doc); ok && (accepted || msg != c.want) {
			t.Errorf("%s: the oracle says %q (accepted %v)", c.name, msg, accepted)
		}
		var se *SyntaxError
		if !errors.As(err, &se) {
			t.Errorf("%s: got %v, want a SyntaxError", c.name, err)
			continue
		}
		if se.Error() != c.want {
			t.Errorf("%s: got %q, want %q", c.name, se.Error(), c.want)
		}
	}
}

// I/O errors are returned as they are.
func TestIOError(t *testing.T) {
	boom := errors.New("boom")
	p := NewParser().ForReader(io.MultiReader(strings.NewReader(rdfOpen), iotest.ErrReader(boom)))
	_, err := p.Next()
	if !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
	var se *SyntaxError
	if errors.As(err, &se) {
		t.Fatal("I/O error reported as a syntax error")
	}
}
