package ttl

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stigsb/gordf/rdf"
)

// The golden suites: input directory, golden directory, base IRI prefix,
// and the directories (relative to the input directory) that hold RDF
// inputs. See testdata/golden/README.md.
var goldenSuites = []struct {
	name, input, golden, base string
	dirs                      []string
}{
	{
		name:   "w3c",
		input:  "../testdata/rdf-tests",
		golden: "../testdata/golden/w3c",
		base:   "https://w3c.github.io/rdf-tests/",
		dirs: []string{
			"rdf/rdf11/rdf-turtle", "rdf/rdf11/rdf-trig", "rdf/rdf11/rdf-n-triples", "rdf/rdf11/rdf-n-quads",
			"rdf/rdf12/rdf-turtle", "rdf/rdf12/rdf-trig", "rdf/rdf12/rdf-n-triples", "rdf/rdf12/rdf-n-quads",
		},
	},
	{
		name:   "oxigraph",
		input:  "../testdata/oxigraph-tests",
		golden: "../testdata/golden/oxigraph",
		base:   "https://oxigraph.test/",
		dirs:   []string{"parser", "parser-error", "parser-lenient"},
	},
}

// rdfFormat returns the format of an input path by extension, or "".
func rdfFormat(path string) string {
	switch filepath.Ext(path) {
	case ".ttl":
		return "turtle"
	case ".trig":
		return "trig"
	case ".nt":
		return "ntriples"
	case ".nq":
		return "nquads"
	}
	return ""
}

// parseAll parses data like the oracle: Turtle and TriG with the base IRI,
// N-Triples and N-Quads without. It stops at the first error.
func parseAll(format string, data []byte, base string, opts ...Option) ([]rdf.Quad, error) {
	var quads []rdf.Quad
	switch format {
	case "turtle", "ntriples":
		var r *TripleReader
		if format == "turtle" {
			if base != "" {
				opts = append(opts, WithBaseIRI(base))
			}
			p, err := NewTurtleParser(opts...)
			if err != nil {
				return nil, err
			}
			r = p.ParseBytes(data)
		} else {
			p, err := NewNTriplesParser(opts...)
			if err != nil {
				return nil, err
			}
			r = p.ParseBytes(data)
		}
		for t, err := range r.All() {
			if err != nil {
				return nil, err
			}
			quads = append(quads, t.InGraph(rdf.DefaultGraph{}))
		}
	case "trig", "nquads":
		var r *QuadReader
		if format == "trig" {
			if base != "" {
				opts = append(opts, WithBaseIRI(base))
			}
			p, err := NewTriGParser(opts...)
			if err != nil {
				return nil, err
			}
			r = p.ParseBytes(data)
		} else {
			p, err := NewNQuadsParser(opts...)
			if err != nil {
				return nil, err
			}
			r = p.ParseBytes(data)
		}
		for q, err := range r.All() {
			if err != nil {
				return nil, err
			}
			quads = append(quads, q)
		}
	default:
		return nil, fmt.Errorf("unknown format %q", format)
	}
	return quads, nil
}

// relabeler renames blank nodes b0, b1, ... by first appearance, like the
// oracle.
type relabeler map[string]rdf.BlankNode

func (r relabeler) bnode(b rdf.BlankNode) rdf.BlankNode {
	if n, ok := r[b.ID()]; ok {
		return n
	}
	n := rdf.NewBlankNodeUnchecked(fmt.Sprintf("b%d", len(r)))
	r[b.ID()] = n
	return n
}

func (r relabeler) triple(t rdf.Triple) rdf.Triple {
	s := t.Subject
	if b, ok := s.(rdf.BlankNode); ok {
		s = r.bnode(b)
	}
	return rdf.Triple{Subject: s, Predicate: t.Predicate, Object: r.term(t.Object)}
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

func (r relabeler) quad(q rdf.Quad) rdf.Quad {
	t := r.triple(q.Triple())
	g := q.Graph
	if g == nil {
		g = rdf.DefaultGraph{}
	}
	if b, ok := g.(rdf.BlankNode); ok {
		g = r.bnode(b)
	}
	return t.InGraph(g)
}

func relabelAll(quads []rdf.Quad) []rdf.Quad {
	r := relabeler{}
	out := make([]rdf.Quad, len(quads))
	for i, q := range quads {
		out[i] = r.quad(q)
	}
	return out
}

// canonical prints quads like the oracle's rdf mode.
func canonical(quads []rdf.Quad) []byte {
	var buf []byte
	for _, q := range relabelAll(quads) {
		buf = appendQuad(buf, q)
		buf = append(buf, " .\n"...)
	}
	return buf
}

type goldenCase struct {
	rel, input, format, base string
	want                     []byte // nil when rejected
}

// goldenCases lists every RDF input with its golden result.
//
// The .out golden files are matched by "*.out" in the repository's
// .gitignore, so a fresh checkout may hold only the .err files. Then the
// test is skipped, with a message: run tools/oracle/gen-goldens.sh first.
// When any .out file is present, every input must have a golden file.
func goldenCases(t testing.TB) []goldenCase {
	t.Helper()
	var cases []goldenCase
	var missing []string
	outs := 0
	for _, s := range goldenSuites {
		for _, dir := range s.dirs {
			err := filepath.WalkDir(filepath.Join(s.input, dir), func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.IsDir() || strings.HasPrefix(d.Name(), "manifest") || rdfFormat(path) == "" {
					return nil
				}
				rel, _ := filepath.Rel(s.input, path)
				rel = filepath.ToSlash(rel)
				if strings.Contains(rel, "/reports/") {
					return nil
				}
				golden := filepath.Join(s.golden, rel)
				c := goldenCase{rel: s.name + "/" + rel, input: path, format: rdfFormat(path), base: s.base + rel}
				if out, err := os.ReadFile(golden + ".out"); err == nil {
					outs++
					c.want = out
					if c.want == nil {
						c.want = []byte{}
					}
				} else if _, err := os.Stat(golden + ".err"); err != nil {
					missing = append(missing, rel)
					return nil
				}
				cases = append(cases, c)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if outs == 0 && len(missing) > 0 {
		t.Skipf("no .out golden files (%d inputs without a golden file): they are git-ignored; run tools/oracle/gen-goldens.sh", len(missing))
	}
	if len(missing) > 0 {
		t.Fatalf("%d inputs have no golden file, e.g. %s", len(missing), missing[0])
	}
	return cases
}

func TestGolden(t *testing.T) {
	cases := goldenCases(t)
	var accepted, rejected, failed int
	for _, c := range cases {
		data, err := os.ReadFile(c.input)
		if err != nil {
			t.Fatal(err)
		}
		base := c.base
		if c.format == "ntriples" || c.format == "nquads" {
			base = ""
		}
		quads, err := parseAll(c.format, data, base)
		switch {
		case c.want == nil && err == nil:
			failed++
			t.Errorf("%s: accepted, want rejection; got\n%s", c.rel, canonical(quads))
		case c.want == nil:
			rejected++
		case err != nil:
			failed++
			t.Errorf("%s: rejected: %v", c.rel, err)
		default:
			if got := canonical(quads); !bytes.Equal(got, c.want) {
				failed++
				t.Errorf("%s: mismatch\ngot:\n%s\nwant:\n%s", c.rel, got, c.want)
			} else {
				accepted++
			}
		}
		// The reader-based parser must agree with the slice-based one.
		if rq, rerr := parseAllReader(c.format, data, base); (rerr == nil) != (err == nil) ||
			err == nil && !bytes.Equal(canonical(rq), canonical(quads)) {
			failed++
			t.Errorf("%s: io.Reader parser disagrees with the []byte parser: %v / %v", c.rel, rerr, err)
		}
	}
	t.Logf("golden: %d inputs, %d matched outputs, %d matched rejections, %d mismatches", len(cases), accepted, rejected, failed)
	if len(cases) < 1000 {
		t.Errorf("only %d golden cases found", len(cases))
	}
}

// chunkReader returns data one byte per Read, to exercise buffer refills
// and every "need more data" path of the lexer.
func chunkReader(data []byte) io.Reader { return iotest.OneByteReader(bytes.NewReader(data)) }

func parseAllReader(format string, data []byte, base string) ([]rdf.Quad, error) {
	var quads []rdf.Quad
	var opts []Option
	if base != "" {
		opts = append(opts, WithBaseIRI(base))
	}
	src := chunkReader(data)
	switch format {
	case "turtle":
		p, _ := NewTurtleParser(opts...)
		for t, err := range p.Parse(src).All() {
			if err != nil {
				return nil, err
			}
			quads = append(quads, t.InGraph(rdf.DefaultGraph{}))
		}
	case "ntriples":
		p, _ := NewNTriplesParser()
		for t, err := range p.Parse(src).All() {
			if err != nil {
				return nil, err
			}
			quads = append(quads, t.InGraph(rdf.DefaultGraph{}))
		}
	case "trig":
		p, _ := NewTriGParser(opts...)
		for q, err := range p.Parse(src).All() {
			if err != nil {
				return nil, err
			}
			quads = append(quads, q)
		}
	case "nquads":
		p, _ := NewNQuadsParser()
		for q, err := range p.Parse(src).All() {
			if err != nil {
				return nil, err
			}
			quads = append(quads, q)
		}
	}
	return quads, nil
}
