package sparql

import (
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// goldenSuite is a set of inputs with the oracle's reference output: for
// every <src>/<rel>.rq, <golden>/<rel>.rq.out (accepted) or .rq.err
// (rejected). See testdata/golden/README.md.
type goldenSuite struct {
	name   string
	src    string // input directory
	golden string // golden directory, mirroring src
	base   string // base IRI prefix; the input's relative path is appended
	filter func(rel string) bool
}

var goldenSuites = []goldenSuite{
	{
		name:   "w3c",
		src:    "../testdata/rdf-tests",
		golden: "../testdata/golden/w3c",
		base:   "https://w3c.github.io/rdf-tests/",
		filter: func(rel string) bool {
			return strings.HasPrefix(rel, "sparql/sparql10/") ||
				strings.HasPrefix(rel, "sparql/sparql11/") ||
				strings.HasPrefix(rel, "sparql/sparql12/")
		},
	},
	{
		name:   "extra",
		src:    "../testdata/sparql-extra",
		golden: "../testdata/golden/extra/sparql",
		base:   "https://example.test/",
	},
}

type goldenCase struct {
	suite    string
	rel      string // path relative to the suite's src
	input    string
	base     string
	want     string // expected output, without the oracle's final newline
	rejected bool
}

// loadGoldenCases walks the golden directory of every suite. It fails the
// test if an input has no golden file, so a missing .out cannot pass
// silently.
func loadGoldenCases(t testing.TB) []goldenCase {
	t.Helper()
	var cases []goldenCase
	for _, s := range goldenSuites {
		if _, err := os.Stat(s.golden); err != nil {
			t.Fatalf("suite %s: %v", s.name, err)
		}
		n := 0
		err := filepath.WalkDir(s.src, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".rq") || strings.HasPrefix(d.Name(), "manifest") {
				return nil
			}
			rel, _ := filepath.Rel(s.src, path)
			rel = filepath.ToSlash(rel)
			if strings.Contains(rel, "/reports/") || s.filter != nil && !s.filter(rel) {
				return nil
			}
			input, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			c := goldenCase{suite: s.name, rel: rel, input: string(input), base: s.base + rel}
			golden := filepath.Join(s.golden, filepath.FromSlash(rel))
			if out, err := os.ReadFile(golden + ".out"); err == nil {
				c.want = strings.TrimSuffix(string(out), "\n")
			} else if _, err := os.Stat(golden + ".err"); err == nil {
				c.rejected = true
			} else {
				t.Errorf("%s/%s: no golden file (%s.out or .err); run tools/oracle/gen-goldens.sh", s.name, rel, golden)
				return nil
			}
			cases = append(cases, c)
			n++
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			t.Errorf("suite %s: no inputs under %s", s.name, s.src)
		}
	}
	return cases
}

func TestGolden(t *testing.T) {
	cases := loadGoldenCases(t)
	counts := map[string][4]int{} // accepted ok, rejected ok, mismatches, wrong accept/reject
	for _, c := range cases {
		n := counts[c.suite]
		p, err := NewParser().WithBaseIRI(c.base)
		if err != nil {
			t.Fatal(err)
		}
		q, err := p.ParseQuery(c.input)
		switch {
		case c.rejected && err == nil:
			n[3]++
			t.Errorf("%s/%s: accepted, oracle rejects:\n%s", c.suite, c.rel, relabelSPARQL(q.String()))
		case c.rejected:
			n[1]++
		case err != nil:
			n[3]++
			t.Errorf("%s/%s: rejected, oracle accepts: %v", c.suite, c.rel, err)
		default:
			got := relabelSPARQL(q.String())
			if got != c.want {
				n[2]++
				t.Errorf("%s/%s: output differs\n got: %s\nwant: %s", c.suite, c.rel, got, c.want)
			} else {
				n[0]++
			}
		}
		counts[c.suite] = n
	}
	for s, n := range counts {
		t.Logf("%s: %d accepted identical, %d rejected, %d output mismatches, %d accept/reject mismatches", s, n[0], n[1], n[2], n[3])
	}
}

// relabelSPARQL is the oracle's relabel_sparql: it renames `_:label` blank
// nodes to _:b0, _:b1, ... and generated variables (20 to 32 lower case hex
// digits) to ?g0, ?g1, ... by first appearance, skipping string literals
// and IRIs.
func relabelSPARQL(text string) string {
	c := []rune(text)
	var out strings.Builder
	labels := map[string]string{}
	vars := map[string]string{}
	for i := 0; i < len(c); {
		switch {
		case c[i] == '"':
			out.WriteRune('"')
			i++
			for i < len(c) && c[i] != '"' {
				if c[i] == '\\' && i+1 < len(c) {
					out.WriteRune(c[i])
					i++
				}
				out.WriteRune(c[i])
				i++
			}
			if i < len(c) {
				out.WriteRune('"')
				i++
			}
		case c[i] == '<':
			j := i + 1
			for j < len(c) && !unicode.IsSpace(c[j]) && !strings.ContainsRune("<\"{}|^`\\>", c[j]) {
				j++
			}
			end := i + 1
			if j < len(c) && c[j] == '>' {
				end = j + 1
			}
			out.WriteString(string(c[i:end]))
			i = end
		case c[i] == '?' && generatedVarLen(c[i+1:]) > 0:
			n := generatedVarLen(c[i+1:])
			name := string(c[i+1 : i+1+n])
			g, ok := vars[name]
			if !ok {
				g = "g" + strconv.Itoa(len(vars))
				vars[name] = g
			}
			out.WriteByte('?')
			out.WriteString(g)
			i += 1 + n
		case c[i] == '_' && i+1 < len(c) && c[i+1] == ':':
			j := i + 2
			for j < len(c) && (isRustAlphanumeric(c[j]) || strings.ContainsRune("_-.·", c[j])) {
				j++
			}
			for j > i+2 && c[j-1] == '.' {
				j--
			}
			label := string(c[i+2 : j])
			b, ok := labels[label]
			if !ok {
				b = "b" + strconv.Itoa(len(labels))
				labels[label] = b
			}
			out.WriteString("_:")
			out.WriteString(b)
			i = j
		default:
			out.WriteRune(c[i])
			i++
		}
	}
	return out.String()
}

// isRustAlphanumeric is Rust's char::is_alphanumeric: the Alphabetic or
// Numeric property.
func isRustAlphanumeric(r rune) bool {
	return unicode.In(r, unicode.L, unicode.Nl, unicode.Other_Alphabetic, unicode.Nd, unicode.No)
}

func generatedVarLen(rest []rune) int {
	n := 0
	for n < len(rest) && (rest[n] >= '0' && rest[n] <= '9' || rest[n] >= 'a' && rest[n] <= 'f') {
		n++
	}
	ends := n >= len(rest) || !(isRustAlphanumeric(rest[n]) || rest[n] == '_')
	if n >= 20 && n <= 32 && ends {
		return n
	}
	return 0
}
