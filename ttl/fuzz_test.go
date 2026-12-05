package ttl

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stigsb/gordf/rdf"
)

const fuzzBase = "http://example.com/dir/file?q#f"

// parseCollect parses data from a byte slice, or one byte at a time from
// an io.Reader, and returns every quad and every error message: parsing
// goes on after errors.
func parseCollect(format string, data []byte, fromReader bool, opts ...Option) ([]rdf.Quad, []string) {
	var quads []rdf.Quad
	var errs []string
	add := func(q rdf.Quad, err error) {
		if err != nil {
			errs = append(errs, err.Error())
		} else {
			quads = append(quads, q)
		}
	}
	var src io.Reader = bytes.NewReader(data)
	if fromReader {
		src = chunkReader(data)
	}
	switch format {
	case "ntriples", "turtle":
		var r *TripleReader
		if format == "ntriples" {
			p := must(NewNTriplesParser(opts...))
			r = p.ParseBytes(data)
			if fromReader {
				r = p.Parse(src)
			}
		} else {
			p := must(NewTurtleParser(append(opts, WithBaseIRI(fuzzBase))...))
			r = p.ParseBytes(data)
			if fromReader {
				r = p.Parse(src)
			}
		}
		for t, err := range r.All() {
			add(t.InGraph(rdf.DefaultGraph{}), err)
		}
	default:
		var r *QuadReader
		if format == "nquads" {
			p := must(NewNQuadsParser(opts...))
			r = p.ParseBytes(data)
			if fromReader {
				r = p.Parse(src)
			}
		} else {
			p := must(NewTriGParser(append(opts, WithBaseIRI(fuzzBase))...))
			r = p.ParseBytes(data)
			if fromReader {
				r = p.Parse(src)
			}
		}
		for q, err := range r.All() {
			add(q, err)
		}
	}
	return quads, errs
}

func fuzzParser(t *testing.T, format string, data []byte) {
	quads, errs := parseCollect(format, data, false)
	// The io.Reader path, fed one byte at a time, must agree.
	rquads, rerrs := parseCollect(format, data, true)
	if !bytes.Equal(canonical(quads), canonical(rquads)) || !slices.Equal(errs, rerrs) {
		t.Fatalf("io.Reader and []byte parsers disagree on %q:\n%s%q\nvs\n%s%q", data, canonical(rquads), rerrs, canonical(quads), errs)
	}
	// Lenient parsing must not panic either.
	parseCollect(format, data, false, Lenient())
	if len(errs) > 0 {
		return
	}
	// Accepted documents round-trip through every applicable serializer.
	if _, failures := roundTrip(quads, nil, fuzzBase); len(failures) > 0 {
		t.Fatalf("round trip of %q: %s", data, failures[0])
	}
}

// addSeeds adds the test suite inputs of a format as seeds.
func addSeeds(f *testing.F, format string, extra ...string) {
	for _, s := range goldenSuites {
		for _, dir := range s.dirs {
			_ = filepath.WalkDir(filepath.Join(s.input, dir), func(path string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() && rdfFormat(path) == format && !strings.Contains(filepath.ToSlash(path), "/reports/") {
					if data, err := os.ReadFile(path); err == nil {
						f.Add(data)
					}
				}
				return nil
			})
		}
	}
	for _, e := range extra {
		f.Add([]byte(e))
	}
}

func FuzzNTriples(f *testing.F) {
	addSeeds(f, "ntriples", personsNT, "_:a <http://e/p> \"x\\u00e9\"@en--ltr .\n", "<http://e/s> <http://e/p> <<( _:a <http://e/p> \"1\"^^<http://e/d> )>> .")
	f.Fuzz(func(t *testing.T, data []byte) { fuzzParser(t, "ntriples", data) })
}

func FuzzNQuads(f *testing.F) {
	addSeeds(f, "nquads", personsNT, "_:a <http://e/p> \"x\" _:g .\n<http://e/s> <http://e/p> <http://e/o> <http://e/g> .\n")
	f.Fuzz(func(t *testing.T, data []byte) { fuzzParser(t, "nquads", data) })
}

func FuzzTurtle(f *testing.F) {
	addSeeds(f, "turtle", personsTTL, "@prefix : <#> . :a :b ( 1 2.0 3e0 [ :c 'd'@en ] ) , \"\"\"x\ny\"\"\" ; :e << :f :g :h ~ :r >> {| :p :q |} .", "PREFIX e: <http://e/> e:s e:p <<( e:a e:b e:c )>> .")
	f.Fuzz(func(t *testing.T, data []byte) { fuzzParser(t, "turtle", data) })
}

func FuzzTriG(f *testing.F) {
	addSeeds(f, "trig", personsTTL, "@prefix : <#> . :g { :a :b :c } GRAPH _:x { [] :p ( ) } { :s :p true }")
	f.Fuzz(func(t *testing.T, data []byte) { fuzzParser(t, "trig", data) })
}
