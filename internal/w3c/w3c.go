// Package w3c loads the W3C test manifests in testdata/rdf-tests, so that
// the ttl, rdfxml and sparql packages can run the W3C suites.
//
// Manifests are Turtle, which gordf cannot parse without the package under
// test, so tools/oracle/gen-goldens.sh converts each one to N-Triples with
// the Rust oracle (testdata/golden/manifests/<path>.nt, base IRI
// https://w3c.github.io/rdf-tests/<path>). Load reads those files with
// [rdf.ParseQuad] into an [rdf.Graph] and walks mf:include and mf:entries.
//
// Paths in this package are relative to the repository's testdata
// directory, such as "rdf-tests/rdf/rdf11/rdf-turtle/manifest.ttl"; [Root]
// returns that directory.
//
// A runner for a format looks like:
//
//	for _, test := range w3c.Tests(t, "rdf-tests/rdf/rdf11/rdf-turtle/manifest.ttl") {
//		t.Run(test.Name, func(t *testing.T) { ... test.Type, test.Action, test.Result ... })
//	}
package w3c

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stigsb/gordf/rdf"
)

// Base is the IRI the W3C suites use for testdata/rdf-tests (their
// mf:assumedTestBase). Manifests are converted with this base, so every test
// file IRI starts with it.
const Base = "https://w3c.github.io/rdf-tests/"

const (
	mf    = "http://www.w3.org/2001/sw/DataAccess/tests/test-manifest#"
	qt    = "http://www.w3.org/2001/sw/DataAccess/tests/test-query#"
	ut    = "http://www.w3.org/2009/sparql/tests/test-update#"
	rdft  = "http://www.w3.org/ns/rdftest#"
	dawgt = "http://www.w3.org/2001/sw/DataAccess/tests/test-dawg#"
)

var (
	mfManifest = rdf.NewNamedNodeUnchecked(mf + "Manifest")
	mfInclude  = rdf.NewNamedNodeUnchecked(mf + "include")
	mfEntries  = rdf.NewNamedNodeUnchecked(mf + "entries")
	mfName     = rdf.NewNamedNodeUnchecked(mf + "name")
	mfAction   = rdf.NewNamedNodeUnchecked(mf + "action")
	mfResult   = rdf.NewNamedNodeUnchecked(mf + "result")
	qtQuery    = rdf.NewNamedNodeUnchecked(qt + "query")
	qtData     = rdf.NewNamedNodeUnchecked(qt + "data")
	qtGraph    = rdf.NewNamedNodeUnchecked(qt + "graphData")
	utRequest  = rdf.NewNamedNodeUnchecked(ut + "request")
	utData     = rdf.NewNamedNodeUnchecked(ut + "data")
	utGraph    = rdf.NewNamedNodeUnchecked(ut + "graphData")
	utGraphIRI = rdf.NewNamedNodeUnchecked(ut + "graph")
	approvals  = []rdf.NamedNode{
		rdf.NewNamedNodeUnchecked(rdft + "approval"),
		rdf.NewNamedNodeUnchecked(dawgt + "approval"),
	}
)

// Test is one entry of a manifest.
//
// File fields (Action, Result, Data, GraphData) hold paths relative to the
// testdata directory, such as "rdf-tests/rdf/rdf11/rdf-turtle/IRI_subject.ttl",
// for IRIs under [Base]. Any other IRI is kept as is, such as
// "http://www.w3.org/2009/sparql/tests/test-update#success".
type Test struct {
	// ID is the test's IRI.
	ID string
	// Type is the local name of the test's rdf:type, such as
	// "TestTurtlePositiveSyntax", "PositiveSyntaxTest11" or
	// "QueryEvaluationTest".
	Type string
	// Name is mf:name.
	Name string
	// Comment is rdfs:comment, or "". Several comments are sorted and
	// joined with newlines.
	Comment string
	// Action is mf:action. When the action is a blank node (SPARQL
	// evaluation tests), it is the node's qt:query or ut:request.
	Action string
	// Result is mf:result, or "" when the test has none. When the result
	// is a blank node (SPARQL update tests), it is the node's ut:data, or
	// "" if it has none.
	Result string
	// Data and GraphData are a blank node action's qt:data and qt:graphData
	// (or ut:data and the ut:graph of each ut:graphData), sorted.
	Data, GraphData []string
	// Approval is the local name of rdft:approval or dawgt:approval, such
	// as "Approved" or "Proposed", or "".
	Approval string
}

// Root returns the absolute path of the repository's testdata directory,
// found by walking up from the working directory (go test runs in the
// package directory).
func Root() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		td := filepath.Join(dir, "testdata")
		if st, err := os.Stat(filepath.Join(td, "golden", "manifests")); err == nil && st.IsDir() {
			return td, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("w3c: no testdata/golden/manifests above the working directory")
		}
		dir = parent
	}
}

// Tests loads a manifest like [Load] and fails t if it cannot.
func Tests(t testing.TB, manifest string) []Test {
	t.Helper()
	tests, err := Load(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return tests
}

// Load returns the tests of a manifest, given by its path relative to the
// testdata directory (such as "rdf-tests/rdf/rdf12/rdf-turtle/manifest.ttl"),
// and of every manifest it includes, recursively. A manifest's own
// mf:entries come first, in list order, then each mf:include in list order.
func Load(manifest string) ([]Test, error) {
	root, err := Root()
	if err != nil {
		return nil, err
	}
	l := loader{root: root, seen: map[string]bool{}}
	if err := l.load(manifest); err != nil {
		return nil, err
	}
	return l.tests, nil
}

type loader struct {
	root  string
	seen  map[string]bool
	tests []Test
}

func (l *loader) load(manifest string) error {
	if l.seen[manifest] {
		return nil
	}
	l.seen[manifest] = true
	rel, ok := strings.CutPrefix(manifest, "rdf-tests/")
	if !ok {
		return fmt.Errorf("w3c: manifest %q is not under rdf-tests/", manifest)
	}
	g, err := readGraph(filepath.Join(l.root, "golden", "manifests", filepath.FromSlash(rel)+".nt"))
	if err != nil {
		return err
	}
	// The manifest node is usually <> (the file's IRI), but some files use
	// another IRI or a blank node.
	var node rdf.Subject
	for s := range g.SubjectsForPredicateObject(rdf.RDFType, mfManifest) {
		if node != nil {
			return fmt.Errorf("w3c: %s has several mf:Manifest nodes", manifest)
		}
		node = s
	}
	if node == nil {
		return fmt.Errorf("w3c: %s has no mf:Manifest node", manifest)
	}
	entries, err := list(g, node, mfEntries)
	if err != nil {
		return fmt.Errorf("w3c: %s: %w", manifest, err)
	}
	for _, e := range entries {
		test, err := readTest(g, e)
		if err != nil {
			return fmt.Errorf("w3c: %s: %w", manifest, err)
		}
		l.tests = append(l.tests, test)
	}
	includes, err := list(g, node, mfInclude)
	if err != nil {
		return fmt.Errorf("w3c: %s: %w", manifest, err)
	}
	for _, inc := range includes {
		n, ok := inc.(rdf.NamedNode)
		if !ok || !strings.HasPrefix(n.IRI(), Base) {
			return fmt.Errorf("w3c: %s: cannot include %s", manifest, inc)
		}
		if err := l.load(path(n)); err != nil {
			return err
		}
	}
	return nil
}

func readGraph(file string) (*rdf.Graph, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	g := new(rdf.Graph)
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for n := 1; sc.Scan(); n++ {
		q, err := rdf.ParseQuad(sc.Text())
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", file, n, err)
		}
		if !q.InDefaultGraph() {
			return nil, fmt.Errorf("%s:%d: quad in a named graph", file, n)
		}
		g.Insert(q.Triple())
	}
	return g, sc.Err()
}

// list returns the members of the rdf:List that is the object of
// (subject, predicate), or nil if there is no such triple.
func list(g *rdf.Graph, subject rdf.Subject, predicate rdf.NamedNode) ([]rdf.Term, error) {
	head, err := one(g, subject, predicate)
	if head == nil || err != nil {
		return nil, err
	}
	var out []rdf.Term
	seen := map[rdf.Term]bool{}
	for head != rdf.Term(rdf.RDFNil) {
		node, ok := head.(rdf.BlankNode)
		if !ok || seen[node] {
			return nil, fmt.Errorf("malformed list at %s", head)
		}
		seen[node] = true
		first, err := one(g, node, rdf.RDFFirst)
		if first == nil || err != nil {
			return nil, fmt.Errorf("malformed list at %s: no single rdf:first", head)
		}
		out = append(out, first)
		if head, err = one(g, node, rdf.RDFRest); head == nil || err != nil {
			return nil, fmt.Errorf("malformed list at %s: no single rdf:rest", node)
		}
	}
	return out, nil
}

// one returns the object of (subject, predicate), nil if there is none, and
// an error if there are several.
func one(g *rdf.Graph, subject rdf.Subject, predicate rdf.NamedNode) (rdf.Term, error) {
	var out rdf.Term
	for o := range g.ObjectsForSubjectPredicate(subject, predicate) {
		if out != nil {
			return nil, fmt.Errorf("%s has several %s", subject, predicate)
		}
		out = o
	}
	return out, nil
}

func readTest(g *rdf.Graph, entry rdf.Term) (Test, error) {
	node, ok := entry.(rdf.NamedNode)
	if !ok {
		return Test{}, fmt.Errorf("test %s is not an IRI", entry)
	}
	test := Test{ID: node.IRI()}
	for o := range g.ObjectsForSubjectPredicate(node, rdf.RDFType) {
		n, ok := o.(rdf.NamedNode)
		if !ok {
			continue
		}
		if test.Type != "" {
			return Test{}, fmt.Errorf("test %s has several types", node)
		}
		test.Type = localName(n)
	}
	if test.Type == "" {
		return Test{}, fmt.Errorf("test %s has no rdf:type", node)
	}
	var err error
	if test.Name, err = literal(g, node, mfName); err != nil {
		return Test{}, err
	}
	var comments []string
	for o := range g.ObjectsForSubjectPredicate(node, rdf.RDFSComment) {
		if l, ok := o.(rdf.Literal); ok {
			comments = append(comments, l.Value())
		}
	}
	slices.Sort(comments)
	test.Comment = strings.Join(comments, "\n")
	for _, p := range approvals {
		if a, _ := one(g, node, p); a != nil {
			if n, ok := a.(rdf.NamedNode); ok {
				test.Approval = localName(n)
			}
		}
	}

	action, err := one(g, node, mfAction)
	if err != nil {
		return Test{}, err
	}
	switch a := action.(type) {
	case rdf.NamedNode:
		test.Action = path(a)
	case rdf.BlankNode:
		for _, p := range []rdf.NamedNode{qtQuery, utRequest} {
			if q, _ := one(g, a, p); q != nil {
				test.Action = file(q)
			}
		}
		for _, p := range []rdf.NamedNode{qtData, utData} {
			test.Data = append(test.Data, files(g.ObjectsForSubjectPredicate(a, p))...)
		}
		test.GraphData = files(g.ObjectsForSubjectPredicate(a, qtGraph))
		for gd := range g.ObjectsForSubjectPredicate(a, utGraph) {
			if b, ok := gd.(rdf.BlankNode); ok {
				test.GraphData = append(test.GraphData, files(g.ObjectsForSubjectPredicate(b, utGraphIRI))...)
			}
		}
		slices.Sort(test.Data)
		slices.Sort(test.GraphData)
	}

	result, err := one(g, node, mfResult)
	if err != nil {
		return Test{}, err
	}
	switch r := result.(type) {
	case rdf.NamedNode:
		test.Result = path(r)
	case rdf.BlankNode:
		if d, _ := one(g, r, utData); d != nil {
			test.Result = file(d)
		}
	}
	return test, nil
}

func literal(g *rdf.Graph, s rdf.Subject, p rdf.NamedNode) (string, error) {
	o, err := one(g, s, p)
	if err != nil || o == nil {
		return "", err
	}
	if l, ok := o.(rdf.Literal); ok {
		return l.Value(), nil
	}
	return "", fmt.Errorf("%s %s is not a literal", s, p)
}

// path maps an IRI under Base to a testdata-relative path, and leaves any
// other IRI as it is.
func path(n rdf.NamedNode) string {
	if rel, ok := strings.CutPrefix(n.IRI(), Base); ok {
		return "rdf-tests/" + rel
	}
	return n.IRI()
}

func file(t rdf.Term) string {
	if n, ok := t.(rdf.NamedNode); ok {
		return path(n)
	}
	return ""
}

func files(seq func(func(rdf.Term) bool)) []string {
	var out []string
	for t := range seq {
		if f := file(t); f != "" {
			out = append(out, f)
		}
	}
	return out
}

func localName(n rdf.NamedNode) string {
	iri := n.IRI()
	return iri[strings.LastIndexAny(iri, "#/")+1:]
}
