package rdfxml

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stigsb/gordf/rdf"
)

// relabeler renames blank nodes b0, b1, … by first appearance, like the
// oracle's Relabel (tools/oracle/src/main.rs).
type relabeler map[string]rdf.BlankNode

func (r relabeler) bnode(b rdf.BlankNode) rdf.BlankNode {
	if n, ok := r[b.ID()]; ok {
		return n
	}
	n := rdf.NewBlankNodeUnchecked("b" + strconv.Itoa(len(r)))
	r[b.ID()] = n
	return n
}

func (r relabeler) term(t rdf.Term) rdf.Term {
	switch t := t.(type) {
	case rdf.BlankNode:
		return r.bnode(t)
	case rdf.TripleTerm:
		return rdf.TripleTerm{Triple: r.triple(t.Triple)}
	}
	return t
}

func (r relabeler) triple(t rdf.Triple) rdf.Triple {
	s := t.Subject
	if b, ok := s.(rdf.BlankNode); ok {
		s = r.bnode(b)
	}
	return rdf.Triple{Subject: s, Predicate: t.Predicate, Object: r.term(t.Object)}
}

// canonical prints triples like the oracle: relabelled, one per line.
func canonical(triples []rdf.Triple) []byte {
	r := relabeler{}
	var out []byte
	for _, t := range triples {
		out = r.triple(t).AppendTo(out)
		out = append(out, " .\n"...)
	}
	return out
}

func parseAll(p Parser, input []byte) ([]rdf.Triple, error) {
	var triples []rdf.Triple
	rp := p.ForSlice(input)
	for {
		t, err := rp.Next()
		if err == io.EOF {
			return triples, nil
		}
		if err != nil {
			return triples, err
		}
		triples = append(triples, t)
	}
}

type goldenCase struct {
	name, src, base string
	want            []byte // nil when the oracle rejects the input
}

// goldenCases lists the RDF/XML inputs that have golden files.
func goldenCases(t testing.TB) []goldenCase {
	var cases []goldenCase
	suites := []struct{ golden, src, base string }{
		{"../testdata/golden/w3c", "../testdata/rdf-tests", "https://w3c.github.io/rdf-tests/"},
		{"../testdata/golden/oxigraph", "../testdata/oxigraph-tests", "https://oxigraph.test/"},
	}
	for _, s := range suites {
		err := filepath.WalkDir(s.golden, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(s.golden, path)
			rel = filepath.ToSlash(rel)
			var src string
			var accept bool
			switch {
			case strings.HasSuffix(rel, ".rdf.out"):
				src, accept = strings.TrimSuffix(rel, ".out"), true
			case strings.HasSuffix(rel, ".rdf.err"):
				src = strings.TrimSuffix(rel, ".err")
			default:
				return nil
			}
			c := goldenCase{name: src, src: filepath.Join(s.src, src), base: s.base + src}
			if accept {
				if c.want, err = os.ReadFile(path); err != nil {
					return err
				}
				if c.want == nil {
					c.want = []byte{}
				}
			}
			cases = append(cases, c)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(cases) == 0 {
		t.Fatal("no RDF/XML golden files found")
	}
	return cases
}

// TestGolden parses every RDF/XML input of the W3C and oxigraph suites and
// compares with oxrdfxml's output, byte for byte.
func TestGolden(t *testing.T) {
	cases := goldenCases(t)
	var accepted, rejected, failed int
	for _, c := range cases {
		input, err := os.ReadFile(c.src)
		if err != nil {
			t.Fatal(err)
		}
		p, err := NewParser().WithBaseIRI(c.base)
		if err != nil {
			t.Fatal(err)
		}
		triples, err := parseAll(p, input)
		switch {
		case c.want == nil && err == nil:
			failed++
			t.Errorf("%s: accepted, oxrdfxml rejects it; got\n%s", c.name, canonical(triples))
		case c.want == nil:
			rejected++
		case err != nil:
			failed++
			t.Errorf("%s: %v", c.name, err)
		default:
			if got := canonical(triples); !bytes.Equal(got, c.want) {
				failed++
				t.Errorf("%s: got\n%s\nwant\n%s", c.name, got, c.want)
			} else {
				accepted++
			}
		}
	}
	t.Logf("%d inputs: %d accepted and equal, %d rejected as upstream, %d mismatches", len(cases), accepted, rejected, failed)
}
