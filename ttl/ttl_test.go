package ttl

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stigsb/gordf/rdf"
)

// must panics on error; tests use it on constructors and file reads.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func nn(s string) rdf.NamedNode { return rdf.NewNamedNodeUnchecked(s) }

const personsNT = `<http://example.com/foo> <http://www.w3.org/1999/02/22-rdf-syntax-ns#type> <http://schema.org/Person> .
<http://example.com/foo> <http://schema.org/name> "Foo" .
<http://example.com/bar> <http://www.w3.org/1999/02/22-rdf-syntax-ns#type> <http://schema.org/Person> .
<http://example.com/bar> <http://schema.org/name> "Bar" .`

const personsTTL = `@base <http://example.com/> .
@prefix schema: <http://schema.org/> .
<foo> a schema:Person ;
    schema:name "Foo" .
<bar> a schema:Person ;
    schema:name "Bar" .`

func countPersons[T any](t *testing.T, seq func(func(T, error) bool), pred func(T) (rdf.NamedNode, rdf.Term)) int {
	t.Helper()
	count := 0
	for x, err := range seq {
		if err != nil {
			t.Fatal(err)
		}
		p, o := pred(x)
		if p == rdf.RDFType && o == rdf.Term(nn("http://schema.org/Person")) {
			count++
		}
	}
	return count
}

func triplePO(t rdf.Triple) (rdf.NamedNode, rdf.Term) { return t.Predicate, t.Object }
func quadPO(q rdf.Quad) (rdf.NamedNode, rdf.Term)     { return q.Predicate, q.Object }

// Doc examples of NTriplesParser, NQuadsParser, TurtleParser, TriGParser:
// for_reader, for_slice and low_level (fed chunk by chunk).
func TestDocParsers(t *testing.T) {
	chunks := func(s string) io.Reader {
		var rs []io.Reader
		for _, line := range strings.SplitAfter(s, "\n") {
			rs = append(rs, strings.NewReader(line))
		}
		return io.MultiReader(rs...)
	}
	nt := must(NewNTriplesParser())
	nq := must(NewNQuadsParser())
	tt := must(NewTurtleParser())
	tg := must(NewTriGParser())
	for name, n := range map[string]int{
		"nt reader": countPersons(t, nt.Parse(strings.NewReader(personsNT)).All(), triplePO),
		"nt slice":  countPersons(t, nt.ParseString(personsNT).All(), triplePO),
		"nt chunks": countPersons(t, nt.Parse(chunks(personsNT)).All(), triplePO),
		"nq reader": countPersons(t, nq.Parse(strings.NewReader(personsNT)).All(), quadPO),
		"nq slice":  countPersons(t, nq.ParseBytes([]byte(personsNT)).All(), quadPO),
		"nq chunks": countPersons(t, nq.Parse(chunks(personsNT)).All(), quadPO),
		"tt reader": countPersons(t, tt.Parse(strings.NewReader(personsTTL)).All(), triplePO),
		"tt slice":  countPersons(t, tt.ParseString(personsTTL).All(), triplePO),
		"tt chunks": countPersons(t, tt.Parse(chunks(personsTTL)).All(), triplePO),
		"tg reader": countPersons(t, tg.Parse(strings.NewReader(personsTTL)).All(), quadPO),
		"tg slice":  countPersons(t, tg.ParseString(personsTTL).All(), quadPO),
		"tg chunks": countPersons(t, tg.Parse(chunks(personsTTL)).All(), quadPO),
	} {
		if n != 2 {
			t.Errorf("%s: %d persons, want 2", name, n)
		}
	}
}

// Doc examples of prefixes() and base_iri() on Turtle and TriG readers.
func TestDocPrefixesAndBase(t *testing.T) {
	type reader interface {
		Prefixes() func(func(string, string) bool)
		BaseIRI() (string, bool)
	}
	file := "@base <http://example.com/> .\n@prefix schema: <http://schema.org/> .\n<foo> a schema:Person ;\n    schema:name \"Foo\" ."
	tr := must(NewTurtleParser()).Parse(strings.NewReader(file))
	qr := must(NewTriGParser()).ParseString(file)
	for name, r := range map[string]struct {
		next func() error
		pre  func() [][2]string
		base func() (string, bool)
	}{
		"turtle": {func() error { _, err := tr.Next(); return err }, func() [][2]string { return collect(tr.Prefixes()) }, tr.BaseIRI},
		"trig":   {func() error { _, err := qr.Next(); return err }, func() [][2]string { return collect(qr.Prefixes()) }, qr.BaseIRI},
	} {
		if p := r.pre(); len(p) != 0 {
			t.Errorf("%s: prefixes at start: %v", name, p)
		}
		if b, ok := r.base(); ok {
			t.Errorf("%s: base at start: %q", name, b)
		}
		if err := r.next(); err != nil {
			t.Fatal(err)
		}
		if p := r.pre(); !slices.Equal(p, [][2]string{{"schema", "http://schema.org/"}}) {
			t.Errorf("%s: prefixes: %v", name, p)
		}
		if b, _ := r.base(); b != "http://example.com/" {
			t.Errorf("%s: base: %q", name, b)
		}
	}
}

func collect(seq func(func(string, string) bool)) [][2]string {
	var out [][2]string
	for k, v := range seq {
		out = append(out, [2]string{k, v})
	}
	return out
}

// ntriples.rs: lenient_parsing.
func TestNTriplesLenient(t *testing.T) {
	var got []rdf.Triple
	for tr, err := range must(NewNTriplesParser(Lenient())).Parse(strings.NewReader(`<foo> <bar> "baz"@toolonglangtag .`)).All() {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, tr)
	}
	want := []rdf.Triple{{Subject: nn("foo"), Predicate: nn("bar"), Object: rdf.NewLanguageTaggedLiteralUnchecked("baz", "toolonglangtag")}}
	if !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
	// Not lenient: both the IRIs and the language tag are rejected.
	if _, err := parseAll("ntriples", []byte(`<foo> <bar> "baz"@toolonglangtag .`), ""); err == nil {
		t.Error("strict parser accepted relative IRIs")
	}
}

func serializeTriples(t *testing.T, newSer func(io.Writer) (interface {
	Serialize(rdf.Triple) error
	Close() error
}, error), triples ...rdf.Triple) string {
	t.Helper()
	var buf bytes.Buffer
	s := must(newSer(&buf))
	for _, tr := range triples {
		if err := s.Serialize(tr); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// turtle.rs: test_write, and the TurtleSerializer doc examples.
func TestTurtleSerializer(t *testing.T) {
	turtle := func(opts ...Option) func(io.Writer) (interface {
		Serialize(rdf.Triple) error
		Close() error
	}, error) {
		return func(w io.Writer) (interface {
			Serialize(rdf.Triple) error
			Close() error
		}, error) {
			return NewTurtleSerializer(w, opts...)
		}
	}
	got := serializeTriples(t, turtle(),
		rdf.Triple{Subject: nn("http://example.com/s"), Predicate: nn("http://example.com/p"), Object: nn("http://example.com/o")},
		rdf.Triple{Subject: nn("http://example.com/s"), Predicate: nn("http://example.com/p"), Object: rdf.NewSimpleLiteral("foo")},
		rdf.Triple{Subject: nn("http://example.com/s"), Predicate: nn("http://example.com/p2"), Object: rdf.NewLanguageTaggedLiteralUnchecked("foo", "en")},
		rdf.Triple{Subject: rdf.NewBlankNodeUnchecked("b"), Predicate: nn("http://example.com/p2"), Object: rdf.NewBlankNodeUnchecked("b2")},
	)
	want := "<http://example.com/s> <http://example.com/p> <http://example.com/o> , \"foo\" ;\n\t<http://example.com/p2> \"foo\"@en .\n_:b <http://example.com/p2> _:b2 .\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}

	me := rdf.Triple{Subject: nn("http://example.com#me"), Predicate: rdf.RDFType, Object: nn("http://schema.org/Person")}
	if got := serializeTriples(t, turtle(WithPrefix("schema", "http://schema.org/")), me); got != "@prefix schema: <http://schema.org/> .\n<http://example.com#me> a schema:Person .\n" {
		t.Errorf("prefix example: %q", got)
	}
	me2 := rdf.Triple{Subject: nn("http://example.com/me"), Predicate: rdf.RDFType, Object: nn("http://example.com/ns#Person")}
	if got := serializeTriples(t, turtle(WithBaseIRI("http://example.com"), WithPrefix("ex", "http://example.com/ns#")), me2); got != "@base <http://example.com> .\n@prefix ex: </ns#> .\n</me> a ex:Person .\n" {
		t.Errorf("base example: %q", got)
	}
	// Close is idempotent, and nothing is written for an empty document.
	if got := serializeTriples(t, turtle(WithPrefix("schema", "http://schema.org/"))); got != "" {
		t.Errorf("empty document: %q", got)
	}
}

func serializeQuads(t *testing.T, s interface {
	Serialize(rdf.Quad) error
	Close() error
}, quads ...rdf.Quad) {
	t.Helper()
	for _, q := range quads {
		if err := s.Serialize(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

// trig.rs: test_write, and the TriGSerializer doc examples.
func TestTriGSerializer(t *testing.T) {
	var buf bytes.Buffer
	g := nn("http://example.com/g")
	s := nn("http://example.com/s")
	p := nn("http://example.com/p")
	p2 := nn("http://example.com/p2")
	b := rdf.NewBlankNodeUnchecked("b")
	serializeQuads(t, must(NewTriGSerializer(&buf, WithPrefix("ex", "http://example.com/"), WithPrefix("exl", "http://example.com/p/"))),
		rdf.Quad{Subject: s, Predicate: p, Object: nn("http://example.com/p/o."), Graph: g},
		rdf.Quad{Subject: s, Predicate: p, Object: nn("http://example.com/o{o}"), Graph: g},
		rdf.Quad{Subject: s, Predicate: p, Object: nn("http://example.com/"), Graph: g},
		rdf.Quad{Subject: s, Predicate: p, Object: rdf.NewSimpleLiteral("foo"), Graph: g},
		rdf.Quad{Subject: s, Predicate: p2, Object: rdf.NewLanguageTaggedLiteralUnchecked("foo", "en"), Graph: g},
		rdf.Quad{Subject: b, Predicate: p2, Object: rdf.NewBlankNodeUnchecked("b2"), Graph: g},
		rdf.Quad{Subject: b, Predicate: p2, Object: rdf.NewTypedLiteral("true", rdf.XSDBoolean), Graph: rdf.DefaultGraph{}},
		rdf.Quad{Subject: b, Predicate: nn("http://example.org/p2"), Object: rdf.NewTypedLiteral("false", rdf.XSDBoolean), Graph: nn("http://example.com/g2")},
	)
	want := "@prefix exl: <http://example.com/p/> .\n@prefix ex: <http://example.com/> .\nex:g {\n\tex:s ex:p exl:o\\. , <http://example.com/o{o}> , ex: , \"foo\" ;\n\t\tex:p2 \"foo\"@en .\n\t_:b ex:p2 _:b2 .\n}\n_:b ex:p2 true .\nex:g2 {\n\t_:b <http://example.org/p2> false .\n}\n"
	if buf.String() != want {
		t.Errorf("got\n%s\nwant\n%s", buf.String(), want)
	}

	me := rdf.Quad{Subject: nn("http://example.com#me"), Predicate: rdf.RDFType, Object: nn("http://schema.org/Person"), Graph: nn("http://example.com")}
	buf.Reset()
	serializeQuads(t, must(NewTriGSerializer(&buf, WithPrefix("schema", "http://schema.org/"))), me)
	if got := buf.String(); got != "@prefix schema: <http://schema.org/> .\n<http://example.com> {\n\t<http://example.com#me> a schema:Person .\n}\n" {
		t.Errorf("prefix example: %q", got)
	}
	me2 := rdf.Quad{Subject: nn("http://example.com/me"), Predicate: rdf.RDFType, Object: nn("http://example.com/ns#Person"), Graph: nn("http://example.com")}
	buf.Reset()
	serializeQuads(t, must(NewTriGSerializer(&buf, WithBaseIRI("http://example.com"), WithPrefix("ex", "http://example.com/ns#"))), me2)
	if got := buf.String(); got != "@base <http://example.com> .\n@prefix ex: </ns#> .\n<> {\n\t</me> a ex:Person .\n}\n" {
		t.Errorf("base example: %q", got)
	}
}

// NTriplesSerializer and NQuadsSerializer doc examples.
func TestLineSerializers(t *testing.T) {
	me := rdf.Triple{Subject: nn("http://example.com#me"), Predicate: rdf.RDFType, Object: nn("http://schema.org/Person")}
	var buf bytes.Buffer
	nt := must(NewNTriplesSerializer(&buf))
	if err := nt.Serialize(me); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != "<http://example.com#me> <http://www.w3.org/1999/02/22-rdf-syntax-ns#type> <http://schema.org/Person> .\n" {
		t.Errorf("N-Triples: %q", got)
	}
	buf.Reset()
	serializeQuads(t, must(NewNQuadsSerializer(&buf)), me.InGraph(nn("http://example.com")), me.InGraph(rdf.DefaultGraph{}), me.InGraph(nil))
	want := "<http://example.com#me> <http://www.w3.org/1999/02/22-rdf-syntax-ns#type> <http://schema.org/Person> <http://example.com> .\n" +
		"<http://example.com#me> <http://www.w3.org/1999/02/22-rdf-syntax-ns#type> <http://schema.org/Person> .\n" +
		"<http://example.com#me> <http://www.w3.org/1999/02/22-rdf-syntax-ns#type> <http://schema.org/Person> .\n"
	if got := buf.String(); got != want {
		t.Errorf("N-Quads: %q", got)
	}
}

func TestOptions(t *testing.T) {
	if _, err := NewNTriplesParser(WithBaseIRI("http://example.com/")); !errors.Is(err, ErrUnsupportedOption) {
		t.Errorf("N-Triples parser with base: %v", err)
	}
	if _, err := NewNQuadsParser(WithPrefix("ex", "http://example.com/")); !errors.Is(err, ErrUnsupportedOption) {
		t.Errorf("N-Quads parser with prefix: %v", err)
	}
	if _, err := NewTurtleSerializer(io.Discard, Lenient()); !errors.Is(err, ErrUnsupportedOption) {
		t.Errorf("Turtle serializer lenient: %v", err)
	}
	if _, err := NewNQuadsSerializer(io.Discard, WithBaseIRI("http://example.com/")); !errors.Is(err, ErrUnsupportedOption) {
		t.Errorf("N-Quads serializer with base: %v", err)
	}
	if _, err := NewTurtleParser(WithBaseIRI("relative")); err == nil {
		t.Error("relative base IRI accepted")
	}
	if _, err := NewTriGSerializer(io.Discard, WithPrefix("ex", "not an iri")); err == nil {
		t.Error("invalid prefix IRI accepted")
	}
	// Prefixes given as options are usable and reported.
	r := must(NewTurtleParser(WithPrefix("ex", "http://example.com/"), WithBaseIRI("http://example.org/"))).ParseString("ex:s ex:p <o> .")
	tr, err := r.Next()
	if err != nil {
		t.Fatal(err)
	}
	if tr.String() != "<http://example.com/s> <http://example.com/p> <http://example.org/o>" {
		t.Errorf("got %v", tr)
	}
	if _, err := r.Next(); err != io.EOF {
		t.Errorf("want io.EOF, got %v", err)
	}
	if p := collect(r.Prefixes()); !slices.Equal(p, [][2]string{{"ex", "http://example.com/"}}) {
		t.Errorf("prefixes %v", p)
	}
}

// Labeled blank nodes keep their label exactly: data-platform derives
// skolem IRIs from them. Anonymous ones are fresh, like oxrdf's
// BlankNode::default (128 random bits in hex, starting with a letter).
func TestBlankNodeLabels(t *testing.T) {
	doc := `@prefix ex: <http://example.com/> .
_:Label-1.x ex:p _:b0 , [] , [ ex:q _:0zz ] .
_:Label-1.x ex:r ( _:é·‿ ) .
ex:g { _:inGraph ex:p [] }
`
	quads, err := parseAll("trig", []byte(doc), "")
	if err != nil {
		t.Fatal(err)
	}
	labels := map[string]bool{}
	var anon []string
	for _, q := range quads {
		for _, term := range []any{q.Subject, q.Object, q.Graph} {
			b, ok := term.(rdf.BlankNode)
			if !ok {
				continue
			}
			switch id := b.ID(); id {
			case "Label-1.x", "b0", "0zz", "é·‿", "inGraph":
				labels[id] = true
			default:
				if len(id) < 17 || id[0] < 'a' || id[0] > 'f' || strings.Trim(id, "0123456789abcdef") != "" {
					t.Errorf("anonymous blank node %q is not a fresh oxrdf-style id", id)
				}
				anon = append(anon, id)
			}
		}
	}
	for _, id := range []string{"Label-1.x", "b0", "0zz", "é·‿", "inGraph"} {
		if !labels[id] {
			t.Errorf("label %q not kept", id)
		}
	}
	slices.Sort(anon)
	if len(slices.Compact(anon)) < 4 {
		t.Errorf("anonymous blank nodes are not distinct: %v", anon)
	}
	// N-Triples and N-Quads too.
	nq, err := parseAll("nquads", []byte("_:a.b <http://e/p> _:x_y- _:g.\n"), "")
	if err != nil {
		t.Fatal(err)
	}
	if got := nq[0].String(); got != "_:a.b <http://e/p> _:x_y- _:g" {
		t.Errorf("got %s", got)
	}
	// Two parses of the same document give different anonymous nodes.
	a, _ := parseAll("turtle", []byte("[] <http://e/p> 1 ."), "")
	b, _ := parseAll("turtle", []byte("[] <http://e/p> 1 ."), "")
	if a[0].Subject == b[0].Subject {
		t.Error("anonymous blank nodes are not fresh")
	}
}

// Errors carry upstream's messages and locations. Inputs: the oxigraph
// parser-error fixtures. Their *_error.txt files come from a later
// oxigraph (which says "Syntax error", and words some errors and columns
// differently), so the expected messages here are oxttl 0.2.3's, from the
// oracle.
func TestErrorMessages(t *testing.T) {
	dir := "../testdata/oxigraph-tests/parser-error"
	iriErr := "Parser error at line 2 between columns 24 and 36: Invalid IRI code point ' '"
	eofErr := "Parser error between line 1 column 47 and line 2 column 3: Unexpected end of file"
	for input, want := range map[string]string{
		"invalid_iri.nt":              iriErr,
		"invalid_iri_crlf.nt":         iriErr,
		"invalid_iri_comment.nt":      iriErr,
		"invalid_iri_comment_crlf.nt": iriErr,
		"invalid_string_escape.nt":    "Parser error at line 1 between columns 53 and 55: Unexpected escape character '\\a'",
		"unexpected_eof.nt":           eofErr,
		"unexpected_eof_crlf.nt":      eofErr,
		"invalid_predicate.nt":        "Parser error at line 2 between columns 24 and 27: The predicate of a triple must be an IRI",
	} {
		_, err := parseAll("ntriples", must(os.ReadFile(filepath.Join(dir, input))), "")
		var se *SyntaxError
		if !errors.As(err, &se) {
			t.Errorf("%s: got %v, want a syntax error", input, err)
			continue
		}
		if err.Error() != want {
			t.Errorf("%s:\ngot  %s\nwant %s", input, err, want)
		}
	}
}

// More error messages, checked against oxttl 0.2.3.
func TestMoreErrorMessages(t *testing.T) {
	for _, c := range []struct{ format, doc, want string }{
		{"turtle", "<http://e/s> <http://e/p> ex:o .", "Parser error at line 1 between columns 27 and 31: The prefix ex: has not been declared"},
		{"turtle", "@prefix ex: <http://e/> .\nex:s ex:p \"a\"^^<http://www.w3.org/1999/02/22-rdf-syntax-ns#langString> .", "Parser error at line 2 between columns 16 and 71: The datatype of a literal without a language tag must not be rdf:langString"},
		{"ntriples", "<http://e/s> <http://e/p> \"\\u00ZZ\" .", "Parser error at line 1 column 32: The escape sequence '\\u00ZZ' is not a valid hexadecimal string"},
		{"ntriples", "<http://e/s> <http://e/p> <http://e/o> . <http://e/s> <http://e/p> <http://e/o> .", "Parser error at line 1 between columns 42 and 54: Only a single triple or quad can be written in a line, found IriRef(\"http://e/s\")"},
		{"turtle", "<http://e/s> <http://e/p> \"a\"@en--foo .", "Parser error at line 1 between columns 35 and 38: The allowed base directions are --ltr and --rtl, found --foo"},
		{"turtle", "<http://e/s> <http://e/p> \"\xff\" .", "Parser error at line 1 column 28: Invalid UTF-8: invalid utf-8 sequence of 1 bytes from index 0"},
	} {
		_, err := parseAll(c.format, []byte(c.doc), "")
		if err == nil || err.Error() != c.want {
			t.Errorf("%q:\ngot  %v\nwant %s", c.doc, err, c.want)
		}
	}
}

// The oxigraph parser-lenient fixtures: parsed with Lenient, the action
// gives the same quads as the result.
func TestLenientFixtures(t *testing.T) {
	dir := "../testdata/oxigraph-tests/parser-lenient"
	for action, result := range map[string]string{
		"iri.nt":              "iri.nt",
		"langtag.nt":          "langtag.nt",
		"pn_local_escape.ttl": "pn_local_escape_output.ttl",
		"utf16_surrogates.nt": "utf16_surrogates_output.nt",
		"string_line_jump.nt": "string_line_jump_output.nt",
	} {
		base := ""
		if rdfFormat(action) == "turtle" {
			base = "https://oxigraph.test/parser-lenient/" + action
		}
		got, err := parseAll(rdfFormat(action), must(os.ReadFile(filepath.Join(dir, action))), base, Lenient())
		if err != nil {
			t.Errorf("%s: %v", action, err)
			continue
		}
		want, err := parseAll(rdfFormat(result), must(os.ReadFile(filepath.Join(dir, result))), base, Lenient())
		if err != nil {
			t.Fatal(err)
		}
		if g, w := canonical(got), canonical(want); !bytes.Equal(g, w) || len(got) == 0 {
			t.Errorf("%s:\ngot  %s\nwant %s", action, g, w)
		}
	}
}

// Parsing goes on after a syntax error, as upstream's iterators do.
func TestRecovery(t *testing.T) {
	doc := "<http://e/s> <http://e/p> <http://e/o1> .\n<http://e/s> \"bad\" <http://e/o2> .\n<http://e/s> <http://e/p> <http://e/o3> .\n"
	var objects []string
	errs := 0
	for tr, err := range must(NewNTriplesParser()).ParseString(doc).All() {
		if err != nil {
			errs++
			continue
		}
		objects = append(objects, tr.Object.String())
	}
	if errs != 1 || !slices.Equal(objects, []string{"<http://e/o1>", "<http://e/o3>"}) {
		t.Errorf("errors %d, objects %v", errs, objects)
	}
	doc = "@prefix ex: <http://e/> .\nex:s ex:p ex:o1 .\nex:s \"bad\" ex:o2 .\nex:s ex:p ex:o3 .\n"
	objects, errs = nil, 0
	for tr, err := range must(NewTurtleParser()).ParseString(doc).All() {
		if err != nil {
			errs++
			continue
		}
		objects = append(objects, tr.Object.String())
	}
	if errs != 1 || !slices.Equal(objects, []string{"<http://e/o1>", "<http://e/o3>"}) {
		t.Errorf("errors %d, objects %v", errs, objects)
	}
}

type failingReader struct{ n int }

var errBoom = errors.New("boom")

func (r *failingReader) Read(p []byte) (int, error) {
	if r.n > 0 {
		r.n--
		return copy(p, "<http://e/s> <http://e/p> <http://e/o> .\n"), nil
	}
	return 0, errBoom
}

// An I/O error is returned as is and ends the input.
func TestReaderError(t *testing.T) {
	r := must(NewNTriplesParser()).Parse(&failingReader{n: 1})
	if _, err := r.Next(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Next(); err != errBoom {
		t.Fatalf("got %v, want boom", err)
	}
	if _, err := r.Next(); err != io.EOF {
		t.Fatalf("got %v, want io.EOF", err)
	}
}

// Invalid UTF-8 is a syntax error wherever it appears.
func TestInvalidUTF8(t *testing.T) {
	for _, doc := range []string{
		"<http://e/\xff> <http://e/p> <http://e/o> .",
		"<http://e/s> <http://e/p> \"\xc3\" .",
		"<http://e/s> <http://e/p> \"\"\"\xed\xa0\x80\"\"\" .",
		"_:\xff <http://e/p> <http://e/o> .",
		"@prefix e\xff: <http://e/> .",
		"@prefix e: <http://e/> . e:\xc0\x80 e:p e:o .",
		"<http://e/s> <http://e/p> \"\xf4\x90\x80\x80\" .",
	} {
		for _, format := range []string{"turtle", "trig", "ntriples", "nquads"} {
			for _, lenient := range []bool{false, true} {
				var opts []Option
				if lenient {
					opts = append(opts, Lenient())
				}
				if _, err := parseAll(format, []byte(doc), "", opts...); err == nil {
					t.Errorf("%s (lenient %v): accepted %q", format, lenient, doc)
				}
			}
		}
	}
	// As upstream, comments are skipped without being decoded.
	if _, err := parseAll("ntriples", []byte("<http://e/s> <http://e/p> <http://e/o> . # \xff\n"), ""); err != nil {
		t.Errorf("comment with invalid UTF-8: %v", err)
	}
}
