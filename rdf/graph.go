package rdf

import (
	"iter"
	"slices"
	"strings"
)

// Graph is an in-memory RDF graph: a set of triples, indexed for lookups by
// subject, predicate and object. Port of oxrdf 0.3.3's Graph.
//
// The zero value is an empty graph ready to use. A Graph must not be copied
// after first use (copy it with [Graph.Clone]), and it is not safe for
// concurrent use when one of the goroutines modifies it.
//
// Every triple must have a non-nil Subject and Object; Insert panics
// otherwise.
//
// Iteration order: the iterators yield triples and terms in an unspecified
// order, which may differ between two loops over the same graph. Upstream
// iterates its interned indexes in the order of per-process random string
// hashes, so it promises no order either. [Graph.String] sorts its lines to
// give a deterministic result.
//
// Changing the graph while an iterator runs has the semantics of changing a
// Go map in a range loop: removing a triple not yet yielded means it is not
// yielded, and an inserted triple may or may not be yielded.
//
// divergence: upstream wraps an interned Dataset (strings are stored once
// and referred to by hash). This port keeps three maps of comparable Go
// terms instead (subject-predicate-object, predicate-object-subject,
// object-subject-predicate), so every lookup below is a map access rather
// than a scan. The triples_for_interned_* methods and canonicalize
// (RDFC-1.0) are not ported.
type Graph struct {
	spo map[Subject]map[NamedNode]map[Term]struct{}
	pos map[NamedNode]map[Term]map[Subject]struct{}
	osp map[Term]map[Subject]map[NamedNode]struct{}
	len int
}

// NewGraph returns a graph holding the given triples.
func NewGraph(triples ...Triple) *Graph {
	g := new(Graph)
	for _, t := range triples {
		g.Insert(t)
	}
	return g
}

// Insert adds t to the graph. It reports whether t was not already there.
func (g *Graph) Insert(t Triple) bool {
	if t.Subject == nil || t.Object == nil {
		panic("rdf: Graph.Insert of a triple with a nil subject or object")
	}
	if g.Contains(t) {
		return false
	}
	if g.spo == nil {
		g.spo = map[Subject]map[NamedNode]map[Term]struct{}{}
		g.pos = map[NamedNode]map[Term]map[Subject]struct{}{}
		g.osp = map[Term]map[Subject]map[NamedNode]struct{}{}
	}
	insert3(g.spo, t.Subject, t.Predicate, t.Object)
	insert3(g.pos, t.Predicate, t.Object, t.Subject)
	insert3(g.osp, t.Object, t.Subject, t.Predicate)
	g.len++
	return true
}

// Remove removes t from the graph. It reports whether t was there.
func (g *Graph) Remove(t Triple) bool {
	if !g.Contains(t) {
		return false
	}
	remove3(g.spo, t.Subject, t.Predicate, t.Object)
	remove3(g.pos, t.Predicate, t.Object, t.Subject)
	remove3(g.osp, t.Object, t.Subject, t.Predicate)
	g.len--
	return true
}

// Contains reports whether t is in the graph.
func (g *Graph) Contains(t Triple) bool {
	_, ok := g.spo[t.Subject][t.Predicate][t.Object]
	return ok
}

// Len returns the number of triples in the graph.
func (g *Graph) Len() int { return g.len }

// IsEmpty reports whether the graph has no triples.
func (g *Graph) IsEmpty() bool { return g.len == 0 }

// Clear removes every triple.
func (g *Graph) Clear() { *g = Graph{} }

// Extend inserts every triple of seq.
func (g *Graph) Extend(seq iter.Seq[Triple]) {
	for t := range seq {
		g.Insert(t)
	}
}

// Clone returns a copy of the graph that shares nothing with g.
func (g *Graph) Clone() *Graph {
	c := new(Graph)
	c.Extend(g.All())
	return c
}

// Equal reports whether g and other hold the same triples. Blank nodes are
// compared by label: this is not graph isomorphism.
func (g *Graph) Equal(other *Graph) bool {
	if g.len != other.len {
		return false
	}
	for t := range g.All() {
		if !other.Contains(t) {
			return false
		}
	}
	return true
}

// All yields every triple of the graph. Port of Graph::iter.
func (g *Graph) All() iter.Seq[Triple] {
	return func(yield func(Triple) bool) {
		for s, po := range g.spo {
			for p, os := range po {
				for o := range os {
					if !yield(Triple{s, p, o}) {
						return
					}
				}
			}
		}
	}
}

// TriplesForSubject yields the triples with subject s.
func (g *Graph) TriplesForSubject(s Subject) iter.Seq[Triple] {
	return func(yield func(Triple) bool) {
		for p, os := range g.spo[s] {
			for o := range os {
				if !yield(Triple{s, p, o}) {
					return
				}
			}
		}
	}
}

// TriplesForPredicate yields the triples with predicate p.
func (g *Graph) TriplesForPredicate(p NamedNode) iter.Seq[Triple] {
	return func(yield func(Triple) bool) {
		for o, ss := range g.pos[p] {
			for s := range ss {
				if !yield(Triple{s, p, o}) {
					return
				}
			}
		}
	}
}

// TriplesForObject yields the triples with object o.
func (g *Graph) TriplesForObject(o Term) iter.Seq[Triple] {
	return func(yield func(Triple) bool) {
		for s, ps := range g.osp[o] {
			for p := range ps {
				if !yield(Triple{s, p, o}) {
					return
				}
			}
		}
	}
}

// ObjectsForSubjectPredicate yields the objects of the triples with subject
// s and predicate p.
func (g *Graph) ObjectsForSubjectPredicate(s Subject, p NamedNode) iter.Seq[Term] {
	return keys(g.spo[s][p])
}

// ObjectForSubjectPredicate returns an object of a triple with subject s and
// predicate p, and false if there is none. When there are several, which
// one is unspecified, as upstream.
func (g *Graph) ObjectForSubjectPredicate(s Subject, p NamedNode) (Term, bool) {
	return first(g.spo[s][p])
}

// SubjectsForPredicateObject yields the subjects of the triples with
// predicate p and object o.
func (g *Graph) SubjectsForPredicateObject(p NamedNode, o Term) iter.Seq[Subject] {
	return keys(g.pos[p][o])
}

// SubjectForPredicateObject returns a subject of a triple with predicate p
// and object o, and false if there is none. When there are several, which
// one is unspecified, as upstream.
func (g *Graph) SubjectForPredicateObject(p NamedNode, o Term) (Subject, bool) {
	return first(g.pos[p][o])
}

// PredicatesForSubjectObject yields the predicates of the triples with
// subject s and object o.
func (g *Graph) PredicatesForSubjectObject(s Subject, o Term) iter.Seq[NamedNode] {
	return keys(g.osp[o][s])
}

// String returns the graph in N-Triples: each triple in canonical form
// followed by " .\n", the same lines as oxrdf's Display for Graph.
//
// divergence: upstream prints in the order of its interned indexes, which
// depends on a per-process random hash seed. String sorts the lines
// bytewise, so the same graph always gives the same string.
func (g *Graph) String() string {
	lines := make([]string, 0, g.len)
	var buf []byte
	for t := range g.All() {
		buf = t.AppendTo(buf[:0])
		buf = append(buf, " .\n"...)
		lines = append(lines, string(buf))
	}
	slices.Sort(lines)
	return strings.Join(lines, "")
}

func insert3[A, B, C comparable](m map[A]map[B]map[C]struct{}, a A, b B, c C) {
	mb := m[a]
	if mb == nil {
		mb = map[B]map[C]struct{}{}
		m[a] = mb
	}
	mc := mb[b]
	if mc == nil {
		mc = map[C]struct{}{}
		mb[b] = mc
	}
	mc[c] = struct{}{}
}

// remove3 deletes (a, b, c) and any map it leaves empty, so the indexes
// never hold keys without triples.
func remove3[A, B, C comparable](m map[A]map[B]map[C]struct{}, a A, b B, c C) {
	mb := m[a]
	mc := mb[b]
	delete(mc, c)
	if len(mc) == 0 {
		delete(mb, b)
		if len(mb) == 0 {
			delete(m, a)
		}
	}
}

func keys[K comparable](m map[K]struct{}) iter.Seq[K] {
	return func(yield func(K) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

func first[K comparable](m map[K]struct{}) (K, bool) {
	for k := range m {
		return k, true
	}
	var zero K
	return zero, false
}
