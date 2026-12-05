package rdfxml

import (
	"errors"
	"io"
	"sort"
	"strings"

	iri "github.com/stigsb/goiri"
	"github.com/stigsb/gordf/rdf"
)

// Serializer is an [RDF/XML] serializer. Port of oxrdfxml's
// RdfXmlSerializer.
//
// The zero value is a usable serializer with no prefixes and no base IRI.
//
// [RDF/XML]: https://www.w3.org/TR/rdf-syntax-grammar/
type Serializer struct {
	prefixes map[string]string
	base     optIRI
}

// NewSerializer returns a new [Serializer].
func NewSerializer() Serializer { return Serializer{} }

// WithPrefix adds a namespace prefix. prefixIRI must be an absolute IRI.
// The prefix "oxprefix" is reserved and ignored; "rdf" and "its" are always
// bound to their standard namespaces.
func (s Serializer) WithPrefix(prefixName, prefixIRI string) (Serializer, error) {
	if prefixName == "oxprefix" {
		return s, nil // It is reserved
	}
	v, err := iri.Parse(prefixIRI)
	if err != nil {
		return s, err
	}
	prefixes := make(map[string]string, len(s.prefixes)+1)
	for k, v := range s.prefixes {
		prefixes[k] = v
	}
	prefixes[prefixName] = v.String()
	s.prefixes = prefixes
	return s, nil
}

// WithBaseIRI sets the base IRI: it is written as xml:base, and IRIs are
// written relative to it.
func (s Serializer) WithBaseIRI(base string) (Serializer, error) {
	b, err := iri.Parse(base)
	if err != nil {
		return s, err
	}
	s.base = optIRI{b, true}
	return s, nil
}

// ForWriter returns a serializer that writes to w. It does unbuffered
// writes: wrap w in a [bufio.Writer] if needed.
func (s Serializer) ForWriter(w io.Writer) *WriterSerializer {
	return &WriterSerializer{
		w:     xmlWriter{w: w},
		inner: s.innerWriter(),
	}
}

func (s Serializer) innerWriter() innerWriter {
	// Makes sure 'rdf' and 'its' are the proper prefixes, by first removing them
	customDefaultPrefix := false
	byIRI := map[string]string{}
	// The serializer wants to have the URL first, we swap. Upstream goes
	// through a BTreeMap by name, so on equal IRIs the greatest name wins.
	names := make([]string, 0, len(s.prefixes))
	for name := range s.prefixes {
		if name == "rdf" || name == "its" {
			continue
		}
		if name == "" {
			customDefaultPrefix = true
		}
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		byIRI[s.prefixes[name]] = name
	}
	byIRI[rdfNS] = "rdf"
	byIRI[itsNamespace] = "its"
	iris := make([]string, 0, len(byIRI))
	for k := range byIRI {
		iris = append(iris, k)
	}
	sort.Strings(iris)
	return innerWriter{
		customDefaultPrefix: customDefaultPrefix,
		prefixesByIRI:       byIRI,
		iris:                iris,
		base:                s.base,
	}
}

// WriterSerializer writes RDF/XML to an [io.Writer]. Build it with
// [Serializer.ForWriter]. Port of oxrdfxml's WriterRdfXmlSerializer.
type WriterSerializer struct {
	w     xmlWriter
	inner innerWriter
}

// SerializeTriple writes one more triple. Consecutive triples with the
// same subject share one node element.
//
// As upstream, a triple that fails leaves nothing in the output, but the
// serializer still counts its subject as the current one.
func (s *WriterSerializer) SerializeTriple(t rdf.Triple) error {
	var buf []xmlOut
	if err := s.inner.serializeTriple(t, &buf); err != nil {
		return err
	}
	return s.w.write(buf)
}

// Finish ends the document. It must be called once all triples are
// written.
func (s *WriterSerializer) Finish() error {
	var buf []xmlOut
	s.inner.finish(&buf)
	return s.w.write(buf)
}

// ErrReservedPredicate is returned for a triple whose predicate is an
// RDF/XML syntax term (rdf:Description, rdf:li, rdf:about, …).
var ErrReservedPredicate = errors.New("RDF/XML reserved syntax term is not allowed as a predicate")

var reservedSyntaxTerms = map[string]bool{
	rdfNS + "Description": true,
	rdfNS + "li":          true,
	rdfNS + "RDF":         true,
	rdfNS + "ID":          true,
	rdfNS + "about":       true,
	rdfNS + "parseType":   true,
	rdfNS + "resource":    true,
	rdfNS + "nodeID":      true,
	rdfNS + "datatype":    true,
}

type innerWriter struct {
	currentSubject      rdf.Subject // nil before the first triple
	currentResourceTag  string
	hasResourceTag      bool
	customDefaultPrefix bool
	prefixesByIRI       map[string]string
	iris                []string // keys of prefixesByIRI, sorted
	base                optIRI
}

func (w *innerWriter) closeDescription(out *[]xmlOut) {
	name := "rdf:Description"
	if w.hasResourceTag {
		name, w.currentResourceTag, w.hasResourceTag = w.currentResourceTag, "", false
	}
	*out = append(*out, xmlOut{kind: outEnd, name: name})
}

func (w *innerWriter) serializeTriple(t rdf.Triple, out *[]xmlOut) error {
	if w.currentSubject == nil {
		w.writeStart(out)
	}

	// We open a new rdf:Description if useful
	if w.currentSubject != t.Subject {
		if w.currentSubject != nil {
			w.closeDescription(out)
		}
		w.currentSubject = t.Subject

		descriptionStart := xmlOut{kind: outStart, name: "rdf:Description"}
		withTypeTag := false
		if o, ok := t.Object.(rdf.NamedNode); ok && t.Predicate == rdf.RDFType && !reservedSyntaxTerms[o.IRI()] {
			qname, xmlns, hasXMLNS := w.uriToQNameAndXMLNS(o)
			descriptionStart.name = qname
			if hasXMLNS {
				descriptionStart.attrs = append(descriptionStart.attrs, xmlns)
			}
			w.currentResourceTag, w.hasResourceTag = qname, true
			withTypeTag = true
		}
		switch s := t.Subject.(type) {
		case rdf.NamedNode:
			descriptionStart.attrs = append(descriptionStart.attrs, [2]string{"rdf:about", w.relativeIRI(s.IRI())})
		case rdf.BlankNode:
			descriptionStart.attrs = append(descriptionStart.attrs, [2]string{"rdf:nodeID", s.ID()})
		}
		*out = append(*out, descriptionStart)
		if withTypeTag {
			return nil // No need for a value
		}
	}
	return w.writePredicateObject(t.Predicate, t.Object, out)
}

func (w *innerWriter) writePredicateObject(predicate rdf.NamedNode, object rdf.Term, out *[]xmlOut) error {
	if reservedSyntaxTerms[predicate.IRI()] {
		return ErrReservedPredicate
	}

	qname, xmlns, hasXMLNS := w.uriToQNameAndXMLNS(predicate)
	open := xmlOut{kind: outStart, name: qname}
	if hasXMLNS {
		open.attrs = append(open.attrs, xmlns)
	}
	switch o := object.(type) {
	case rdf.NamedNode:
		open.attrs = append(open.attrs, [2]string{"rdf:resource", w.relativeIRI(o.IRI())})
		open.kind = outEmpty
		*out = append(*out, open)
	case rdf.BlankNode:
		open.attrs = append(open.attrs, [2]string{"rdf:nodeID", o.ID()})
		open.kind = outEmpty
		*out = append(*out, open)
	case rdf.Literal:
		if lang, ok := o.Language(); ok {
			open.attrs = append(open.attrs, [2]string{"xml:lang", lang})
		} else if dt := o.Datatype(); dt != rdf.XSDString {
			open.attrs = append(open.attrs, [2]string{"rdf:datatype", w.relativeIRI(dt.IRI())})
		}
		if dir := o.Direction(); dir != rdf.NoDirection {
			open.attrs = append(open.attrs,
				[2]string{"rdf:version", "1.2-basic"},
				[2]string{"its:version", "2.0"},
				[2]string{"its:dir", dir.String()})
		}
		*out = append(*out, open,
			xmlOut{kind: outText, name: o.Value()},
			xmlOut{kind: outEnd, name: qname})
	case rdf.TripleTerm:
		open.attrs = append(open.attrs, [2]string{"rdf:version", "1.2"}, [2]string{"rdf:parseType", "Triple"})
		*out = append(*out, open)
		subjectStart := xmlOut{kind: outStart, name: "rdf:Description"}
		switch s := o.Triple.Subject.(type) {
		case rdf.NamedNode:
			subjectStart.attrs = append(subjectStart.attrs, [2]string{"rdf:about", w.relativeIRI(s.IRI())})
		case rdf.BlankNode:
			subjectStart.attrs = append(subjectStart.attrs, [2]string{"rdf:nodeID", s.ID()})
		}
		*out = append(*out, subjectStart)
		if err := w.writePredicateObject(o.Triple.Predicate, o.Triple.Object, out); err != nil {
			return err
		}
		*out = append(*out,
			xmlOut{kind: outEnd, name: "rdf:Description"},
			xmlOut{kind: outEnd, name: qname})
	}
	return nil
}

func (w *innerWriter) writeStart(out *[]xmlOut) {
	*out = append(*out, xmlOut{kind: outDecl})
	open := xmlOut{kind: outStart, name: "rdf:RDF"}
	if w.base.ok {
		open.attrs = append(open.attrs, [2]string{"xml:base", w.base.iri.String()})
	}
	for _, value := range w.iris {
		name := w.prefixesByIRI[value]
		key := "xmlns"
		if name != "" {
			key = "xmlns:" + name
		}
		open.attrs = append(open.attrs, [2]string{key, value})
	}
	*out = append(*out, open)
}

func (w *innerWriter) finish(out *[]xmlOut) {
	if w.currentSubject != nil {
		w.closeDescription(out)
	} else {
		w.writeStart(out)
	}
	*out = append(*out, xmlOut{kind: outEnd, name: "rdf:RDF"})
}

func (w *innerWriter) uriToQNameAndXMLNS(uri rdf.NamedNode) (qname string, xmlns [2]string, hasXMLNS bool) {
	prefix, value := splitIRI(uri.IRI())
	if name, ok := w.prefixesByIRI[prefix]; ok {
		if name == "" {
			return value, xmlns, false
		}
		return name + ":" + value, xmlns, false
	}
	if prefix == xmlnsNamespace {
		return "xmlns:" + value, xmlns, false
	}
	if value != "" && !w.customDefaultPrefix {
		return value, [2]string{"xmlns", prefix}, true
	}
	// TODO (upstream): does not work on recursive elements
	return "oxprefix:" + value, [2]string{"xmlns:oxprefix", prefix}, true
}

// splitIRI splits an IRI into a namespace and a local name that is an
// XML NCName, or "" when there is none.
func splitIRI(s string) (string, string) {
	base := -1
	for i, c := range s {
		if !isNameChar(c) || c == ':' {
			base = i
		}
	}
	if base < 0 {
		return s, ""
	}
	for i, c := range s[base:] {
		if isNameStartChar(c) && c != ':' {
			return s[:base+i], s[base+i:]
		}
	}
	return s, ""
}

func (w *innerWriter) relativeIRI(s string) string {
	if w.base.ok {
		if rel, err := w.base.iri.Relativize(iri.ParseUnchecked(s)); err == nil {
			return rel.String()
		}
	}
	return s
}

// A tiny quick-xml Writer, with the events the serializer writes.

type outKind uint8

const (
	outDecl outKind = iota
	outStart
	outEmpty
	outEnd
	outText
)

type xmlOut struct {
	kind  outKind
	name  string // element name, or the text of outText
	attrs [][2]string
}

// xmlWriter is quick-xml's Writer::new_with_indent(w, b'\t', 1).
type xmlWriter struct {
	w               io.Writer
	indent          int
	shouldLineBreak bool
	buf             []byte
}

func (x *xmlWriter) write(events []xmlOut) error {
	for _, e := range events {
		x.buf = x.buf[:0]
		nextShouldLineBreak := true
		switch e.kind {
		case outDecl:
			x.wrapped()
			x.buf = append(x.buf, `<?xml version="1.0" encoding="UTF-8"?>`...)
		case outStart, outEmpty:
			x.wrapped()
			x.buf = append(x.buf, '<')
			x.buf = append(x.buf, e.name...)
			for _, a := range e.attrs {
				x.buf = append(x.buf, ' ')
				x.buf = append(x.buf, a[0]...)
				x.buf = append(x.buf, '=', '"')
				x.buf = appendEscaped(x.buf, a[1])
				x.buf = append(x.buf, '"')
			}
			if e.kind == outEmpty {
				x.buf = append(x.buf, '/', '>')
			} else {
				x.buf = append(x.buf, '>')
				x.indent++
			}
		case outEnd:
			if x.indent > 0 {
				x.indent--
			}
			x.wrapped()
			x.buf = append(x.buf, '<', '/')
			x.buf = append(x.buf, e.name...)
			x.buf = append(x.buf, '>')
		case outText:
			nextShouldLineBreak = false
			x.buf = appendEscaped(x.buf, e.name)
		}
		x.shouldLineBreak = nextShouldLineBreak
		if _, err := x.w.Write(x.buf); err != nil {
			return err
		}
	}
	return nil
}

func (x *xmlWriter) wrapped() {
	if x.shouldLineBreak {
		x.buf = append(x.buf, '\n')
		x.buf = append(x.buf, strings.Repeat("\t", x.indent)...)
	}
}
