package rdf

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// Port of the usage example in oxrdf 0.3.3's graph.rs (its only test; the
// canonicalize example is out of scope).
func TestGraphUsageExample(t *testing.T) {
	var g Graph
	ex, err := NewNamedNode("http://example.com")
	if err != nil {
		t.Fatal(err)
	}
	triple := Triple{ex, ex, ex}
	g.Insert(triple)
	if got := slices.Collect(g.TriplesForSubject(ex)); !slices.Equal(got, []Triple{triple}) {
		t.Errorf("TriplesForSubject = %v", got)
	}
	if got, want := g.String(), "<http://example.com> <http://example.com> <http://example.com> .\n"; got != want {
		t.Errorf("String = %q, want %q", got, want)
	}
}

func TestGraphSetSemantics(t *testing.T) {
	var g Graph
	if !g.IsEmpty() || g.Len() != 0 || g.String() != "" {
		t.Fatal("zero Graph is not empty")
	}
	s, p := NewNamedNodeUnchecked("http://e/s"), NewNamedNodeUnchecked("http://e/p")
	// xsd:string typed and simple literals are the same term.
	t1 := Triple{s, p, NewSimpleLiteral("a")}
	t2 := Triple{s, p, NewTypedLiteral("a", XSDString)}
	if !g.Insert(t1) || g.Insert(t2) || g.Len() != 1 {
		t.Fatalf("duplicate insert: len %d", g.Len())
	}
	if !g.Contains(t2) {
		t.Error("Contains(xsd:string literal) = false")
	}
	if g.Remove(Triple{s, p, NewSimpleLiteral("b")}) {
		t.Error("Remove of a missing triple reported true")
	}
	if !g.Remove(t2) || g.Remove(t1) || !g.IsEmpty() {
		t.Error("Remove")
	}
	// Removal leaves no empty index entries behind.
	if len(g.spo) != 0 || len(g.pos) != 0 || len(g.osp) != 0 {
		t.Errorf("indexes not empty: %v %v %v", g.spo, g.pos, g.osp)
	}
	g.Insert(t1)
	g.Clear()
	if !g.IsEmpty() || g.Contains(t1) {
		t.Error("Clear")
	}
	g.Insert(t1)
	if g.Len() != 1 {
		t.Error("insert after Clear")
	}
}

func TestGraphInsertNilPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	var g Graph
	g.Insert(Triple{Predicate: RDFType})
}

// patternGraph has two subjects, two predicates, and objects of every kind,
// including a triple term that nests a blank node.
func patternGraph() (*Graph, []Triple) {
	a, b := NewNamedNodeUnchecked("http://e/a"), NewBlankNodeUnchecked("b")
	p, q := NewNamedNodeUnchecked("http://e/p"), NewNamedNodeUnchecked("http://e/q")
	lit, _ := NewLanguageTaggedLiteral("x", "en")
	tt := TripleTerm{Triple{b, p, a}}
	ts := []Triple{
		{a, p, b}, {a, p, lit}, {a, q, b}, {b, p, a}, {b, q, tt}, {a, q, tt},
		{b, p, NewDirectionalLanguageTaggedLiteralUnchecked("x", "en", RTL)},
	}
	return NewGraph(ts...), ts
}

func sortedStrings[T fmt.Stringer](seq func(func(T) bool)) []string {
	var out []string
	for x := range seq {
		out = append(out, x.String())
	}
	slices.Sort(out)
	return out
}

func strs[T fmt.Stringer](xs ...T) []string {
	var out []string
	for _, x := range xs {
		out = append(out, x.String())
	}
	slices.Sort(out)
	return out
}

// TestGraphLookups checks every pattern lookup against a filter over all
// triples.
func TestGraphLookups(t *testing.T) {
	g, ts := patternGraph()
	if g.Len() != len(ts) {
		t.Fatalf("Len = %d", g.Len())
	}
	filter := func(keep func(Triple) bool) []string {
		var out []Triple
		for _, x := range ts {
			if keep(x) {
				out = append(out, x)
			}
		}
		return strs(out...)
	}
	terms := map[string]Term{}
	for _, x := range ts {
		terms[x.Subject.String()] = x.Subject
		terms[x.Predicate.String()] = x.Predicate
		terms[x.Object.String()] = x.Object
	}
	terms["missing"] = NewNamedNodeUnchecked("http://e/missing")
	if got, want := sortedStrings(g.All()), strs(ts...); !slices.Equal(got, want) {
		t.Errorf("All = %v", got)
	}
	for _, x := range terms {
		if s, ok := x.(Subject); ok {
			if got, want := sortedStrings(g.TriplesForSubject(s)), filter(func(tr Triple) bool { return tr.Subject == s }); !slices.Equal(got, want) {
				t.Errorf("TriplesForSubject(%v) = %v, want %v", s, got, want)
			}
		}
		if p, ok := x.(NamedNode); ok {
			if got, want := sortedStrings(g.TriplesForPredicate(p)), filter(func(tr Triple) bool { return tr.Predicate == p }); !slices.Equal(got, want) {
				t.Errorf("TriplesForPredicate(%v) = %v, want %v", p, got, want)
			}
		}
		if got, want := sortedStrings(g.TriplesForObject(x)), filter(func(tr Triple) bool { return tr.Object == x }); !slices.Equal(got, want) {
			t.Errorf("TriplesForObject(%v) = %v, want %v", x, got, want)
		}
	}
	for _, x := range terms {
		for _, y := range terms {
			var want []string
			if s, ok := x.(Subject); ok {
				if p, ok := y.(NamedNode); ok {
					want = nil
					for _, tr := range ts {
						if tr.Subject == s && tr.Predicate == p {
							want = append(want, tr.Object.String())
						}
					}
					slices.Sort(want)
					if got := sortedStrings(g.ObjectsForSubjectPredicate(s, p)); !slices.Equal(got, want) {
						t.Errorf("ObjectsForSubjectPredicate(%v, %v) = %v, want %v", s, p, got, want)
					}
					o, ok := g.ObjectForSubjectPredicate(s, p)
					if ok != (len(want) > 0) || ok && !slices.Contains(want, o.String()) {
						t.Errorf("ObjectForSubjectPredicate(%v, %v) = %v, %v", s, p, o, ok)
					}
				}
				want = nil
				for _, tr := range ts {
					if tr.Subject == s && tr.Object == y {
						want = append(want, tr.Predicate.String())
					}
				}
				slices.Sort(want)
				if got := sortedStrings(g.PredicatesForSubjectObject(s, y)); !slices.Equal(got, want) {
					t.Errorf("PredicatesForSubjectObject(%v, %v) = %v, want %v", s, y, got, want)
				}
			}
			if p, ok := x.(NamedNode); ok {
				want = nil
				for _, tr := range ts {
					if tr.Predicate == p && tr.Object == y {
						want = append(want, tr.Subject.String())
					}
				}
				slices.Sort(want)
				if got := sortedStrings(g.SubjectsForPredicateObject(p, y)); !slices.Equal(got, want) {
					t.Errorf("SubjectsForPredicateObject(%v, %v) = %v, want %v", p, y, got, want)
				}
				s, ok := g.SubjectForPredicateObject(p, y)
				if ok != (len(want) > 0) || ok && !slices.Contains(want, s.String()) {
					t.Errorf("SubjectForPredicateObject(%v, %v) = %v, %v", p, y, s, ok)
				}
			}
		}
	}
}

func TestGraphString(t *testing.T) {
	g, ts := patternGraph()
	var want []string
	for _, x := range ts {
		want = append(want, x.String()+" .\n")
	}
	slices.Sort(want)
	if got := g.String(); got != strings.Join(want, "") {
		t.Errorf("String =\n%s", got)
	}
	// Every line parses back to a triple of the graph.
	back := new(Graph)
	for _, line := range strings.SplitAfter(g.String(), "\n") {
		if line == "" {
			continue
		}
		x, err := ParseTriple(strings.TrimSuffix(line, "\n"))
		if err != nil {
			t.Fatal(err)
		}
		back.Insert(x)
	}
	if !back.Equal(g) {
		t.Error("String does not round-trip")
	}
}

func TestGraphCloneEqual(t *testing.T) {
	g, ts := patternGraph()
	c := g.Clone()
	if !c.Equal(g) || !g.Equal(c) {
		t.Fatal("Clone not Equal")
	}
	c.Remove(ts[0])
	if c.Equal(g) || !g.Contains(ts[0]) {
		t.Error("Clone shares state")
	}
	c.Insert(Triple{ts[0].Subject, RDFType, ts[0].Object})
	if c.Len() != g.Len() || c.Equal(g) {
		t.Error("Equal with same length")
	}
}

func TestGraphIterStop(t *testing.T) {
	g, _ := patternGraph()
	n := 0
	for range g.All() {
		n++
		if n == 2 {
			break
		}
	}
	if n != 2 {
		t.Error("break")
	}
}

// TestGraphRandom checks the indexes against a plain set over random
// inserts and removes.
func TestGraphRandom(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	nodes := []Subject{NewNamedNodeUnchecked("http://e/1"), NewNamedNodeUnchecked("http://e/2"), NewBlankNodeUnchecked("x")}
	preds := []NamedNode{RDFType, RDFFirst, RDFRest}
	objs := []Term{nodes[0], nodes[1], nodes[2], NewSimpleLiteral("1"), TripleTerm{Triple{nodes[2], RDFType, nodes[0]}}}
	var g Graph
	ref := map[Triple]bool{}
	for i := 0; i < 5000; i++ {
		x := Triple{nodes[r.IntN(len(nodes))], preds[r.IntN(len(preds))], objs[r.IntN(len(objs))]}
		if r.IntN(2) == 0 {
			if g.Insert(x) == ref[x] {
				t.Fatalf("Insert(%v) disagrees", x)
			}
			ref[x] = true
		} else {
			if g.Remove(x) != ref[x] {
				t.Fatalf("Remove(%v) disagrees", x)
			}
			delete(ref, x)
		}
		if g.Len() != len(ref) {
			t.Fatalf("Len = %d, want %d", g.Len(), len(ref))
		}
	}
	for x := range g.All() {
		if !ref[x] {
			t.Errorf("extra %v", x)
		}
	}
	for _, o := range objs {
		n := 0
		for range g.TriplesForObject(o) {
			n++
		}
		want := 0
		for x := range ref {
			if x.Object == o {
				want++
			}
		}
		if n != want {
			t.Errorf("TriplesForObject(%v): %d, want %d", o, n, want)
		}
	}
}

func ExampleGraph() {
	ex := NewNamedNodeUnchecked("http://example.com")
	g := NewGraph(Triple{ex, RDFType, RDFSClass}, Triple{ex, RDFSLabel, NewSimpleLiteral("Example")})
	label, _ := g.ObjectForSubjectPredicate(ex, RDFSLabel)
	fmt.Println(label)
	fmt.Print(g)
	// Output:
	// "Example"
	// <http://example.com> <http://www.w3.org/1999/02/22-rdf-syntax-ns#type> <http://www.w3.org/2000/01/rdf-schema#Class> .
	// <http://example.com> <http://www.w3.org/2000/01/rdf-schema#label> "Example" .
}
