package w3c

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The suites the format packages will run, with their test counts per
// type. The totals match a grep of the test types in the manifest .ttl
// files: Turtle 313+77+32, TriG 357+38+26, N-Triples 70+34+41, N-Quads
// 87+31+41, RDF/XML 166+31, SPARQL query syntax 251+68+131+49. (A plain
// grep finds 173 RDF/XML 1.1 tests and 43 for each C14N manifest; the
// extra ones are in comments.)
var suites = []struct {
	manifest string
	total    int
	types    map[string]int
}{
	{"rdf-tests/rdf/rdf11/rdf-turtle/manifest.ttl", 313, map[string]int{"TestTurtleEval": 145, "TestTurtleNegativeSyntax": 94, "TestTurtlePositiveSyntax": 74}},
	{"rdf-tests/rdf/rdf12/rdf-turtle/manifest.ttl", 77 + 32, map[string]int{"TestTurtleEval": 32, "TestTurtleNegativeSyntax": 36, "TestTurtlePositiveSyntax": 41}},
	{"rdf-tests/rdf/rdf11/rdf-trig/manifest.ttl", 357, map[string]int{"TestTrigEval": 143, "TestTrigNegativeSyntax": 115, "TestTrigPositiveSyntax": 99}},
	{"rdf-tests/rdf/rdf12/rdf-trig/manifest.ttl", 38 + 26, map[string]int{"TestTrigEval": 26, "TestTrigNegativeSyntax": 14, "TestTrigPositiveSyntax": 24}},
	{"rdf-tests/rdf/rdf11/rdf-n-triples/manifest.ttl", 70, map[string]int{"TestNTriplesNegativeSyntax": 29, "TestNTriplesPositiveSyntax": 41}},
	{"rdf-tests/rdf/rdf12/rdf-n-triples/manifest.ttl", 34 + 41, map[string]int{"TestNTriplesNegativeSyntax": 26, "TestNTriplesPositiveC14N": 41, "TestNTriplesPositiveSyntax": 8}},
	{"rdf-tests/rdf/rdf11/rdf-n-quads/manifest.ttl", 87, map[string]int{"TestNQuadsNegativeSyntax": 34, "TestNQuadsPositiveSyntax": 53}},
	{"rdf-tests/rdf/rdf12/rdf-n-quads/manifest.ttl", 31 + 41, map[string]int{"TestNQuadsNegativeSyntax": 24, "TestNQuadsPositiveC14N": 41, "TestNQuadsPositiveSyntax": 7}},
	{"rdf-tests/rdf/rdf11/rdf-xml/manifest.ttl", 166, map[string]int{"TestXMLEval": 126, "TestXMLNegativeSyntax": 40}},
	{"rdf-tests/rdf/rdf12/rdf-xml/manifest.ttl", 31, map[string]int{"TestXMLEval": 29, "TestXMLNegativeSyntax": 2}},
	{"rdf-tests/sparql/sparql10/manifest-syntax.ttl", 199, map[string]int{"PositiveSyntaxTest": 149, "NegativeSyntaxTest": 50}},
	{"rdf-tests/sparql/sparql11/manifest-sparql11-query.ttl", 353, map[string]int{"PositiveSyntaxTest11": 65, "NegativeSyntaxTest11": 41, "QueryEvaluationTest": 247}},
	{"rdf-tests/sparql/sparql11/manifest-sparql11-fed.ttl", 10, map[string]int{"PositiveSyntaxTest11": 3, "QueryEvaluationTest": 7}},
	{"rdf-tests/sparql/sparql11/manifest-sparql11-update.ttl", 157, map[string]int{"NegativeSyntaxTest11": 8, "NegativeUpdateSyntaxTest11": 13, "PositiveUpdateSyntaxTest11": 42, "UpdateEvaluationTest": 94}},
	{"rdf-tests/sparql/sparql12/manifest.ttl", 271, map[string]int{"NegativeSyntaxTest": 81, "NegativeUpdateSyntaxTest": 2, "PositiveSyntaxTest": 102, "PositiveUpdateSyntaxTest": 18, "QueryEvaluationTest": 65, "UpdateEvaluationTest": 3}},
}

func TestSuiteCounts(t *testing.T) {
	// SPARQL query syntax tests across the three SPARQL versions.
	syntax := map[string]int{}
	for _, s := range suites {
		tests := Tests(t, s.manifest)
		types := map[string]int{}
		ids := map[string]bool{}
		for _, test := range tests {
			types[test.Type]++
			syntax[test.Type]++
			if ids[test.ID] {
				t.Errorf("%s: duplicate test %s", s.manifest, test.ID)
			}
			ids[test.ID] = true
		}
		if len(tests) != s.total {
			t.Errorf("%s: %d tests, want %d", s.manifest, len(tests), s.total)
		}
		if !mapsEqual(types, s.types) {
			t.Errorf("%s: types %v, want %v", s.manifest, types, s.types)
		}
	}
	for typ, want := range map[string]int{"PositiveSyntaxTest": 251, "PositiveSyntaxTest11": 68, "NegativeSyntaxTest": 131, "NegativeSyntaxTest11": 49} {
		if syntax[typ] != want {
			t.Errorf("%s: %d SPARQL tests, want %d", typ, syntax[typ], want)
		}
	}
}

func mapsEqual(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// TestEntriesMatchSource loads every converted manifest and checks, for
// each one without mf:include, that it has as many tests as its Turtle
// source lists in mf:entries, counted from the source text, without the
// oracle. It also checks that every test file it names exists.
func TestEntriesMatchSource(t *testing.T) {
	root := testdataRoot(t)
	if _, err := os.Stat(filepath.Join(root, "rdf-tests", "README.md")); err != nil {
		t.Skip("testdata/rdf-tests submodule is not checked out")
	}
	n := 0
	err := filepath.WalkDir(filepath.Join(root, "golden", "manifests"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(filepath.Join(root, "golden", "manifests"), p)
		manifest := "rdf-tests/" + filepath.ToSlash(strings.TrimSuffix(rel, ".nt"))
		n++
		tests, err := Load(manifest)
		if err != nil {
			t.Error(err)
			return nil
		}
		src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(manifest)))
		if err != nil {
			return err
		}
		text := stripComments(string(src))
		if !strings.Contains(text, "mf:include") {
			if want := len(listItems(t, manifest, text, "mf:entries")); len(tests) != want {
				t.Errorf("%s: %d tests, source lists %d", manifest, len(tests), want)
			}
		}
		for _, test := range tests {
			// HTTP protocol tests describe their requests in prose.
			protocol := strings.Contains(test.Type, "Protocol") || test.Type == "ServiceDescriptionTest"
			if test.Name == "" || test.Type == "" || test.Action == "" && !protocol {
				t.Errorf("%s: incomplete %+v", manifest, test)
			}
			for _, f := range append(append([]string{test.Action, test.Result}, test.Data...), test.GraphData...) {
				if !strings.HasPrefix(f, "rdf-tests/") {
					continue
				}
				if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(f))); err != nil {
					t.Errorf("%s: %s: %v", manifest, test.ID, err)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 105 {
		t.Errorf("%d manifests, want 105", n)
	}
}

func testdataRoot(t *testing.T) string {
	t.Helper()
	root, err := Root()
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// stripComments removes Turtle comments: a # outside an IRI and a string,
// up to the end of the line.
func stripComments(s string) string {
	var b strings.Builder
	inIRI, inString := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case inString && c == '\\':
			b.WriteByte(c)
			i++
			c = s[i]
		case inString:
			inString = c != '"'
		case inIRI:
			inIRI = c != '>'
		case c == '"':
			inString = true
		case c == '<':
			inIRI = true
		case c == '#':
			for i < len(s) && s[i] != '\n' {
				i++
			}
			c = '\n'
		}
		b.WriteByte(c)
	}
	return b.String()
}

var listRE = regexp.MustCompile(`(?s)\s\(\s*([^()]*)\)`)

// listItems returns the whitespace-separated items of the list after
// predicate (which holds only IRIs and prefixed names in manifests).
func listItems(t *testing.T, manifest, text, predicate string) []string {
	i := strings.Index(text, predicate)
	if i < 0 {
		return nil
	}
	m := listRE.FindStringSubmatch(text[i+len(predicate):])
	if m == nil {
		t.Fatalf("%s: no list after %s", manifest, predicate)
	}
	return strings.Fields(m[1])
}

func TestFields(t *testing.T) {
	find := func(manifest, id string) Test {
		t.Helper()
		for _, test := range Tests(t, manifest) {
			if test.ID == id {
				return test
			}
		}
		t.Fatalf("%s: no test %s", manifest, id)
		return Test{}
	}
	for _, tc := range []struct {
		manifest string
		want     Test
	}{
		{"rdf-tests/rdf/rdf11/rdf-turtle/manifest.ttl", Test{
			ID:       "https://w3c.github.io/rdf-tests/rdf/rdf11/rdf-turtle/manifest.ttl#IRI_subject",
			Type:     "TestTurtleEval",
			Name:     "IRI_subject",
			Comment:  "IRI subject",
			Action:   "rdf-tests/rdf/rdf11/rdf-turtle/IRI_subject.ttl",
			Result:   "rdf-tests/rdf/rdf11/rdf-turtle/IRI_spo.nt",
			Approval: "Approved",
		}},
		{"rdf-tests/sparql/sparql11/syntax-query/manifest.ttl", Test{
			ID:       "http://www.w3.org/2009/sparql/docs/tests/data-sparql11/syntax-query/manifest#test_1",
			Type:     "PositiveSyntaxTest11",
			Name:     "syntax-select-expr-01.rq",
			Action:   "rdf-tests/sparql/sparql11/syntax-query/syntax-select-expr-01.rq",
			Approval: "Approved",
		}},
		{"rdf-tests/sparql/sparql10/optional-filter/manifest.ttl", Test{
			ID:       "http://www.w3.org/2001/sw/DataAccess/tests/data-r2/optional-filter/manifest#dawg-optional-filter-001",
			Type:     "QueryEvaluationTest",
			Name:     "OPTIONAL-FILTER",
			Comment:  "FILTER inside an OPTIONAL does not block an entire solution",
			Action:   "rdf-tests/sparql/sparql10/optional-filter/expr-1.rq",
			Result:   "rdf-tests/sparql/sparql10/optional-filter/expr-1-result.ttl",
			Data:     []string{"rdf-tests/sparql/sparql10/optional-filter/data-1.ttl"},
			Approval: "Approved",
		}},
		{"rdf-tests/sparql/sparql11/add/manifest.ttl", Test{
			ID:        "http://www.w3.org/2009/sparql/docs/tests/data-sparql11/add/manifest#add01",
			Type:      "UpdateEvaluationTest",
			Name:      "ADD 1",
			Comment:   "Add the default graph to an existing graph",
			Action:    "rdf-tests/sparql/sparql11/add/add-01.ru",
			Result:    "rdf-tests/sparql/sparql11/add/add-default.ttl",
			Data:      []string{"rdf-tests/sparql/sparql11/add/add-default.ttl"},
			GraphData: []string{"rdf-tests/sparql/sparql11/add/add-01-pre.ttl"},
			Approval:  "Approved",
		}},
	} {
		got := find(tc.manifest, tc.want.ID)
		if got.ID != tc.want.ID || got.Type != tc.want.Type || got.Name != tc.want.Name ||
			got.Comment != tc.want.Comment || got.Action != tc.want.Action || got.Result != tc.want.Result ||
			!slices.Equal(got.Data, tc.want.Data) || !slices.Equal(got.GraphData, tc.want.GraphData) ||
			got.Approval != tc.want.Approval {
			t.Errorf("got  %+v\nwant %+v", got, tc.want)
		}
	}
}

// Entries come in list order, then included manifests in list order.
func TestOrder(t *testing.T) {
	tests := Tests(t, "rdf-tests/rdf/rdf12/rdf-turtle/manifest.ttl")
	if !strings.Contains(tests[0].ID, "/eval#") || !strings.Contains(tests[len(tests)-1].ID, "/syntax#") {
		t.Errorf("include order: first %s, last %s", tests[0].ID, tests[len(tests)-1].ID)
	}
	tests = Tests(t, "rdf-tests/rdf/rdf11/rdf-turtle/manifest.ttl")
	if tests[0].Name != "IRI_subject" || tests[1].Name != "IRI_with_four_digit_numeric_escape" {
		t.Errorf("entries order: %s, %s", tests[0].Name, tests[1].Name)
	}
}

func TestLoadErrors(t *testing.T) {
	for _, m := range []string{"rdf-tests/rdf/rdf11/rdf-turtle/missing.ttl", "rdf/rdf11/rdf-turtle/manifest.ttl"} {
		if _, err := Load(m); err == nil {
			t.Errorf("Load(%q) succeeded", m)
		}
	}
}
