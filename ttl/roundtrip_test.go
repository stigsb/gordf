package ttl

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stigsb/gordf/rdf"
)

// roundTripPrefixes are declared, besides the document's own, by the
// "prefixes" serializer variants.
var roundTripPrefixes = [][2]string{
	{"rdf", "http://www.w3.org/1999/02/22-rdf-syntax-ns#"},
	{"xsd", "http://www.w3.org/2001/XMLSchema#"},
	{"ex", "http://example.org/"},
	{"exs", "http://example/s"},
	{"w3c", "https://w3c.github.io/rdf-tests/"},
}

// serializeAs writes quads in format with opts. Turtle and N-Triples need
// every quad in the default graph.
func serializeAs(format string, quads []rdf.Quad, opts ...Option) ([]byte, error) {
	var buf bytes.Buffer
	var ser interface{ Close() error }
	var write func(rdf.Quad) error
	switch format {
	case "ntriples":
		s, err := NewNTriplesSerializer(&buf, opts...)
		if err != nil {
			return nil, err
		}
		ser, write = s, func(q rdf.Quad) error { return s.Serialize(q.Triple()) }
	case "nquads":
		s, err := NewNQuadsSerializer(&buf, opts...)
		if err != nil {
			return nil, err
		}
		ser, write = s, s.Serialize
	case "turtle":
		s, err := NewTurtleSerializer(&buf, opts...)
		if err != nil {
			return nil, err
		}
		ser, write = s, func(q rdf.Quad) error { return s.Serialize(q.Triple()) }
	case "trig":
		s, err := NewTriGSerializer(&buf, opts...)
		if err != nil {
			return nil, err
		}
		ser, write = s, s.Serialize
	}
	for _, q := range quads {
		if err := write(q); err != nil {
			return nil, err
		}
	}
	if err := ser.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func allInDefaultGraph(quads []rdf.Quad) bool {
	for _, q := range quads {
		if !q.InDefaultGraph() {
			return false
		}
	}
	return true
}

// documentPrefixes parses data again to collect the prefixes it declares.
func documentPrefixes(format string, data []byte, base string) [][2]string {
	var opts []Option
	if base != "" {
		opts = append(opts, WithBaseIRI(base))
	}
	var out [][2]string
	switch format {
	case "turtle":
		r := must(NewTurtleParser(opts...)).ParseBytes(data)
		for range r.All() {
		}
		out = collect(r.Prefixes())
	case "trig":
		r := must(NewTriGParser(opts...)).ParseBytes(data)
		for range r.All() {
		}
		out = collect(r.Prefixes())
	}
	return out
}

// roundTrip serializes quads with every applicable serializer and
// parses the result back. It returns the number of serializer runs and a
// description of each failure.
func roundTrip(quads []rdf.Quad, prefixes [][2]string, base string) (int, []string) {
	want := canonical(quads)
	var opts []Option
	for _, p := range append(prefixes, roundTripPrefixes...) {
		opts = append(opts, WithPrefix(p[0], p[1]))
	}
	type variant struct {
		format string
		opts   []Option
	}
	variants := []variant{{"nquads", nil}, {"trig", nil}, {"trig", opts}}
	if base != "" {
		variants = append(variants, variant{"trig", append([]Option{WithBaseIRI(base)}, opts...)})
	}
	if allInDefaultGraph(quads) {
		variants = append(variants, variant{"ntriples", nil}, variant{"turtle", nil}, variant{"turtle", opts})
		if base != "" {
			variants = append(variants, variant{"turtle", append([]Option{WithBaseIRI(base)}, opts...)})
		}
	}
	var failures []string
	for i, v := range variants {
		out, err := serializeAs(v.format, quads, v.opts...)
		if err != nil {
			failures = append(failures, fmt.Sprintf("variant %d (%s): serialize: %v", i, v.format, err))
			continue
		}
		back, err := parseAll(v.format, out, "")
		if err != nil {
			failures = append(failures, fmt.Sprintf("variant %d (%s): reparse: %v\n%s", i, v.format, err, out))
			continue
		}
		if got := canonical(back); !bytes.Equal(got, want) {
			failures = append(failures, fmt.Sprintf("variant %d (%s): quads differ\nserialized:\n%s\ngot:\n%s\nwant:\n%s", i, v.format, out, got, want))
		}
	}
	return len(variants), failures
}

// Every input the parsers accept round-trips through every applicable
// serializer: N-Triples/N-Quads, and Turtle/TriG without prefixes, with
// prefixes, and with prefixes and a base IRI.
func TestRoundTrip(t *testing.T) {
	inputs, variants := 0, 0
	for _, s := range goldenSuites {
		for _, dir := range s.dirs {
			err := filepath.WalkDir(filepath.Join(s.input, dir), func(path string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() || strings.HasPrefix(d.Name(), "manifest") || rdfFormat(path) == "" {
					return err
				}
				rel, _ := filepath.Rel(s.input, path)
				rel = filepath.ToSlash(rel)
				if strings.Contains(rel, "/reports/") {
					return nil
				}
				format := rdfFormat(path)
				base := s.base + rel
				if format == "ntriples" || format == "nquads" {
					base = ""
				}
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				quads, err := parseAll(format, data, base)
				if err != nil {
					return nil // rejected input
				}
				inputs++
				prefixes := documentPrefixes(format, data, base)
				serBase := base
				if serBase == "" {
					serBase = "https://w3c.github.io/rdf-tests/" + rel
				}
				n, failures := roundTrip(quads, prefixes, serBase)
				variants += n
				for _, f := range failures {
					t.Errorf("%s/%s: %s", s.name, rel, f)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Logf("round trips: %d accepted inputs, %d serializer runs", inputs, variants)
	if inputs < 1000 {
		t.Errorf("only %d inputs", inputs)
	}
}

// localNameDoc is N-Quads whose IRIs exercise local name escaping when
// abbreviated with a prefix for <http://ex/>.
func localNameDoc() []byte {
	locals := []string{
		"a", "a.", "a..", "a.b", ".a", "-a", "_a", "1a", ":a", "a:b", "a:", "é", "a·b", "a‿",
		"a%20b", "%41", "a~b", "a/b", "a?b", "a#b", "a@b", "a'b", "a(b)", "a,b;c=d", "a!$&*+",
		// Valid in IRIs, but neither PN_CHARS nor escapable.
		"a\u00a0b", "a×b", "×", "a.×",
		".", "-", "~", "#", "?x=1",
	}
	var buf bytes.Buffer
	for i, l := range locals {
		fmt.Fprintf(&buf, "<http://ex/%s> <http://ex/p%d> <http://ex/o%s> <http://ex/%s> .\n", l, i, l, l)
		fmt.Fprintf(&buf, "_:b <http://ex/q> \"%d\"^^<http://ex/%s> .\n", i, l)
	}
	return buf.Bytes()
}

func TestRoundTripLocalNames(t *testing.T) {
	doc := localNameDoc()
	quads, err := parseAll("nquads", doc, "")
	if err != nil {
		t.Fatal(err)
	}
	_, failures := roundTrip(quads, [][2]string{{"x", "http://ex/"}}, "http://ex/base/")
	for _, f := range failures {
		t.Error(f)
	}
	// The same quads in the default graph, for Turtle.
	for i := range quads {
		quads[i].Graph = rdf.DefaultGraph{}
	}
	_, failures = roundTrip(quads, [][2]string{{"x", "http://ex/"}}, "http://ex/base/")
	for _, f := range failures {
		t.Error(f)
	}
}
