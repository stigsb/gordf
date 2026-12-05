package ttl

import (
	"io"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	iri "github.com/stigsb/goiri"
	"github.com/stigsb/gordf/internal/lex"
	"github.com/stigsb/gordf/rdf"
)

// Serializers: ports of the serializers in oxttl's ntriples.rs, nquads.rs,
// turtle.rs and trig.rs.
//
// divergence: upstream also has "low-level" serializers that take a writer
// per call, and async ones. Here a serializer is bound to one io.Writer.
// Each Serialize call makes one Write call.

// NTriplesSerializer writes N-Triples, one triple per line in canonical
// form. Port of oxttl's NTriplesSerializer.
type NTriplesSerializer struct {
	w   io.Writer
	buf []byte
}

// NewNTriplesSerializer returns a serializer writing to w. It accepts no
// options.
func NewNTriplesSerializer(w io.Writer, opts ...Option) (*NTriplesSerializer, error) {
	if _, err := newConfig("N-Triples serializer", opts, false, false, false); err != nil {
		return nil, err
	}
	return &NTriplesSerializer{w: w}, nil
}

// Serialize writes one triple.
func (s *NTriplesSerializer) Serialize(t rdf.Triple) error {
	s.buf = append(t.AppendTo(s.buf[:0]), " .\n"...)
	_, err := s.w.Write(s.buf)
	return err
}

// Close ends the document. It does not close the underlying writer.
func (s *NTriplesSerializer) Close() error { return nil }

// NQuadsSerializer writes N-Quads, one quad per line in canonical form.
// Port of oxttl's NQuadsSerializer.
type NQuadsSerializer struct {
	w   io.Writer
	buf []byte
}

// NewNQuadsSerializer returns a serializer writing to w. It accepts no
// options.
func NewNQuadsSerializer(w io.Writer, opts ...Option) (*NQuadsSerializer, error) {
	if _, err := newConfig("N-Quads serializer", opts, false, false, false); err != nil {
		return nil, err
	}
	return &NQuadsSerializer{w: w}, nil
}

// Serialize writes one quad.
func (s *NQuadsSerializer) Serialize(q rdf.Quad) error {
	s.buf = appendQuad(s.buf[:0], q)
	s.buf = append(s.buf, " .\n"...)
	_, err := s.w.Write(s.buf)
	return err
}

// Close ends the document. It does not close the underlying writer.
func (s *NQuadsSerializer) Close() error { return nil }

func appendQuad(dst []byte, q rdf.Quad) []byte {
	dst = q.Triple().AppendTo(dst)
	if !q.InDefaultGraph() {
		dst = append(dst, ' ')
		dst = q.Graph.AppendTo(dst)
	}
	return dst
}

type prefixDecl struct{ name, iri string }

// trigFormatter is upstream's LowLevelTriGSerializer, appending to a byte
// slice.
type trigFormatter struct {
	prefixes         []prefixDecl
	base             *iri.IRI
	preludeWritten   bool
	currentGraph     rdf.GraphName // nil for the default graph
	hasCurrent       bool
	currentSubject   rdf.Subject
	currentPredicate rdf.NamedNode
}

func newTriGFormatter(c config) trigFormatter {
	// We sort prefixes by decreasing length. Upstream keeps them in a
	// BTreeMap (sorted by name) and sorts by IRI length with
	// sort_unstable_by, which is stable for the small lists it gets.
	prefixes := make([]prefixDecl, 0, len(c.prefixes))
	for _, name := range slices.Sorted(maps.Keys(c.prefixes)) {
		prefixes = append(prefixes, prefixDecl{name, c.prefixes[name].String()})
	}
	slices.SortStableFunc(prefixes, func(a, b prefixDecl) int { return len(b.iri) - len(a.iri) })
	return trigFormatter{prefixes: prefixes, base: c.base}
}

func graphOrNil(g rdf.GraphName) rdf.GraphName {
	if _, ok := g.(rdf.DefaultGraph); ok {
		return nil
	}
	return g
}

func (f *trigFormatter) appendQuad(w []byte, q rdf.Quad) []byte {
	if !f.preludeWritten {
		f.preludeWritten = true
		if f.base != nil {
			w = append(w, "@base <"...)
			w = append(w, f.base.String()...)
			w = append(w, "> .\n"...)
		}
		for _, p := range f.prefixes {
			w = append(w, "@prefix "...)
			w = append(w, p.name...)
			w = append(w, ": <"...)
			w = append(w, f.relativeIRI(p.iri)...)
			w = append(w, "> .\n"...)
		}
	}
	graph := graphOrNil(q.Graph)
	if graph == f.currentGraph {
		if f.hasCurrent {
			if q.Subject == f.currentSubject {
				if q.Predicate == f.currentPredicate {
					w = append(w, " , "...)
					return f.appendTerm(w, q.Object)
				}
				f.currentPredicate = q.Predicate
				w = append(w, " ;\n"...)
				if f.currentGraph != nil {
					w = append(w, '\t')
				}
				w = append(w, '\t')
				w = f.appendPredicate(w, q.Predicate)
				w = append(w, ' ')
				return f.appendTerm(w, q.Object)
			}
			f.currentSubject, f.currentPredicate = q.Subject, q.Predicate
			w = append(w, " .\n"...)
			if f.currentGraph != nil {
				w = append(w, '\t')
			}
			return f.appendTriple(w, q)
		}
		f.hasCurrent = true
		f.currentSubject, f.currentPredicate = q.Subject, q.Predicate
		if f.currentGraph != nil {
			w = append(w, '\t')
		}
		return f.appendTriple(w, q)
	}
	if f.hasCurrent {
		w = append(w, " .\n"...)
	}
	if f.currentGraph != nil {
		w = append(w, "}\n"...)
	}
	f.currentGraph = graph
	f.hasCurrent = true
	f.currentSubject, f.currentPredicate = q.Subject, q.Predicate
	if graph != nil {
		w = f.appendTerm(w, graph.(rdf.Term))
		w = append(w, " {\n\t"...)
	}
	return f.appendTriple(w, q)
}

func (f *trigFormatter) appendTriple(w []byte, q rdf.Quad) []byte {
	w = f.appendTerm(w, q.Subject)
	w = append(w, ' ')
	w = f.appendPredicate(w, q.Predicate)
	w = append(w, ' ')
	return f.appendTerm(w, q.Object)
}

func (f *trigFormatter) appendFinish(w []byte) []byte {
	if f.hasCurrent {
		w = append(w, " .\n"...)
	}
	if f.currentGraph != nil {
		w = append(w, "}\n"...)
	}
	// divergence: upstream's finish leaves the state as is, so a second
	// call writes the closing again. Reset it so Close is idempotent.
	f.hasCurrent = false
	f.currentGraph = nil
	return w
}

func (f *trigFormatter) appendPredicate(w []byte, p rdf.NamedNode) []byte {
	if p == rdf.RDFType {
		return append(w, 'a')
	}
	return f.appendTerm(w, p)
}

func (f *trigFormatter) appendTerm(w []byte, t rdf.Term) []byte {
	switch t := t.(type) {
	case rdf.NamedNode:
		v := t.IRI()
		for _, p := range f.prefixes {
			if local, ok := strings.CutPrefix(v, p.iri); ok {
				if local == "" {
					return append(append(w, p.name...), ':')
				}
				if escaped, ok := escapeLocalName(local); ok {
					w = append(append(w, p.name...), ':')
					return append(w, escaped...)
				}
			}
		}
		w = append(w, '<')
		w = append(w, f.relativeIRI(v)...)
		return append(w, '>')
	case rdf.Literal:
		dt := t.Datatype()
		if dt == rdf.XSDString || dt == rdf.RDFLangString || dt == rdf.RDFDirLangString {
			return t.AppendTo(w)
		}
		value := t.Value()
		var inline bool
		switch dt {
		case rdf.XSDBoolean:
			inline = lex.IsBoolean(value)
		case rdf.XSDInteger:
			inline = lex.IsInteger(value)
		case rdf.XSDDecimal:
			inline = lex.IsDecimal(value)
		case rdf.XSDDouble:
			inline = lex.IsDouble(value)
		}
		if inline {
			return append(w, value...)
		}
		w = rdf.AppendQuoted(w, value)
		w = append(w, "^^"...)
		return f.appendTerm(w, dt)
	case rdf.TripleTerm:
		w = append(w, "<<( "...)
		w = f.appendTerm(w, t.Triple.Subject)
		w = append(w, ' ')
		w = f.appendTerm(w, t.Triple.Predicate)
		w = append(w, ' ')
		w = f.appendTerm(w, t.Triple.Object)
		return append(w, " )>>"...)
	default: // rdf.BlankNode
		return t.AppendTo(w)
	}
}

func (f *trigFormatter) relativeIRI(s string) string {
	if f.base != nil {
		if rel, err := f.base.Relativize(iri.ParseUnchecked(s)); err == nil {
			return rel.String()
		}
	}
	return s
}

// escapeLocalName returns value as a PN_LOCAL, escaping what can be
// escaped, or false if it cannot be one.
func escapeLocalName(value string) (string, bool) {
	// TODO upstream: PLX
	// [168s] 	PN_LOCAL 	::= 	(PN_CHARS_U | ':' | [0-9] | PLX) ((PN_CHARS | '.' | ':' | PLX)* (PN_CHARS | ':' | PLX))?
	if value == "" || !utf8.ValidString(value) {
		// divergence: Rust strings are valid UTF-8; invalid IRIs are not
		// abbreviated.
		return "", false
	}
	var out strings.Builder
	out.Grow(len(value))
	first, size := utf8.DecodeRuneInString(value)
	switch {
	case lex.IsPNCharsU(first) || first == ':' || first >= '0' && first <= '9':
		out.WriteRune(first)
	case lex.IsPNLocalEsc(first):
		out.WriteByte('\\')
		out.WriteRune(first)
	default:
		return "", false
	}
	rest := value[size:]
	for i, c := range rest {
		switch {
		case lex.IsPNChars(c) || c == ':' || c == '.' && i+1 < len(rest):
			out.WriteRune(c)
		case lex.IsPNLocalEsc(c):
			out.WriteByte('\\')
			out.WriteRune(c)
		default:
			return "", false
		}
	}
	return out.String(), true
}

// TriGSerializer writes TriG. Port of oxttl's TriGSerializer: it groups
// consecutive quads with the same graph, subject and predicate, and
// abbreviates IRIs with the given prefixes and base IRI.
type TriGSerializer struct {
	w   io.Writer
	f   trigFormatter
	buf []byte
}

// NewTriGSerializer returns a serializer writing to w. It accepts the
// [WithBaseIRI] and [WithPrefix] options.
func NewTriGSerializer(w io.Writer, opts ...Option) (*TriGSerializer, error) {
	c, err := newConfig("TriG serializer", opts, false, true, true)
	if err != nil {
		return nil, err
	}
	return &TriGSerializer{w: w, f: newTriGFormatter(c)}, nil
}

// Serialize writes one quad. The output is only complete after Close.
func (s *TriGSerializer) Serialize(q rdf.Quad) error {
	s.buf = s.f.appendQuad(s.buf[:0], q)
	_, err := s.w.Write(s.buf)
	return err
}

// Close ends the last statement and graph block. It does not close the
// underlying writer.
func (s *TriGSerializer) Close() error {
	s.buf = s.f.appendFinish(s.buf[:0])
	if len(s.buf) == 0 {
		return nil
	}
	_, err := s.w.Write(s.buf)
	return err
}

// TurtleSerializer writes Turtle. Port of oxttl's TurtleSerializer.
type TurtleSerializer struct{ inner TriGSerializer }

// NewTurtleSerializer returns a serializer writing to w. It accepts the
// [WithBaseIRI] and [WithPrefix] options.
func NewTurtleSerializer(w io.Writer, opts ...Option) (*TurtleSerializer, error) {
	c, err := newConfig("Turtle serializer", opts, false, true, true)
	if err != nil {
		return nil, err
	}
	return &TurtleSerializer{TriGSerializer{w: w, f: newTriGFormatter(c)}}, nil
}

// Serialize writes one triple. The output is only complete after Close.
func (s *TurtleSerializer) Serialize(t rdf.Triple) error {
	return s.inner.Serialize(t.InGraph(rdf.DefaultGraph{}))
}

// Close ends the last statement. It does not close the underlying writer.
func (s *TurtleSerializer) Close() error { return s.inner.Close() }
