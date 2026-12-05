package rdfxml

import (
	"bytes"
	"io"
	"iter"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	iri "github.com/stigsb/goiri"
	"github.com/stigsb/gordf/langtag"
	"github.com/stigsb/gordf/rdf"
)

// Parser is an [RDF/XML] streaming parser. Port of oxrdfxml's RdfXmlParser.
//
// It reads the file in streaming. It does not keep data in memory except a
// stack for handling nested XML tags, and a set of all seen rdf:IDs to
// detect duplicate ids and fail according to the specification.
//
// The zero value is a usable parser with no base IRI.
//
// [RDF/XML]: https://www.w3.org/TR/rdf-syntax-grammar/
type Parser struct {
	lenient bool
	base    optIRI
}

type optIRI struct {
	iri iri.IRI
	ok  bool
}

// NewParser returns a new [Parser].
func NewParser() Parser { return Parser{} }

// Lenient makes the parser assume the file is valid, to make parsing
// faster. It skips some validations.
//
// If the file is actually not valid, the parser might emit broken RDF.
func (p Parser) Lenient() Parser {
	p.lenient = true
	return p
}

// Unchecked is [Parser.Lenient].
//
// Deprecated: use [Parser.Lenient].
func (p Parser) Unchecked() Parser { return p.Lenient() }

// WithBaseIRI sets the base IRI that relative IRIs are resolved against.
// It must be an absolute IRI.
func (p Parser) WithBaseIRI(base string) (Parser, error) {
	b, err := iri.Parse(base)
	if err != nil {
		return p, err
	}
	p.base = optIRI{b, true}
	return p, nil
}

// ForReader returns a parser of the RDF/XML document read from r.
func (p Parser) ForReader(r io.Reader) *ReaderParser {
	return &ReaderParser{
		x:              newXMLReader(r),
		state:          []state{{kind: stateDoc, baseIRI: p.base}},
		customEntities: map[string]string{},
		knownRDFID:     map[string]struct{}{},
		lenient:        p.lenient,
	}
}

// ForSlice returns a parser of the RDF/XML document in b.
func (p Parser) ForSlice(b []byte) *ReaderParser { return p.ForReader(bytes.NewReader(b)) }

// ReaderParser parses an RDF/XML document from an [io.Reader]. Build it
// with [Parser.ForReader] or [Parser.ForSlice]. Port of oxrdfxml's
// ReaderRdfXmlParser.
type ReaderParser struct {
	results        []rdf.Triple
	x              *xmlReader
	state          []state
	customEntities map[string]string
	inLiteralDepth int
	knownRDFID     map[string]struct{}
	isEnd          bool
	lenient        bool
}

// Next returns the next triple, or [io.EOF] at the end of the document.
//
// Syntax errors are [*SyntaxError]s; errors from the reader are returned
// as they are. As upstream, parsing may go on after a syntax error: the
// next call reads on from where the error was found.
func (p *ReaderParser) Next() (rdf.Triple, error) {
	for {
		if n := len(p.results); n > 0 {
			// Triples found by one XML event come out last first, as
			// upstream pops them off a stack.
			t := p.results[n-1]
			p.results = p.results[:n-1]
			return t, nil
		}
		if p.isEnd {
			return rdf.Triple{}, io.EOF
		}
		if err := p.parseStep(); err != nil {
			return rdf.Triple{}, err
		}
	}
}

// All returns an iterator over the remaining triples. It yields each error
// with a zero triple and goes on, like upstream's iterator; break out of
// the loop to stop at the first error.
func (p *ReaderParser) All() iter.Seq2[rdf.Triple, error] {
	return func(yield func(rdf.Triple, error) bool) {
		for {
			t, err := p.Next()
			if err == io.EOF {
				return
			}
			if !yield(t, err) {
				return
			}
		}
	}
}

// Prefixes returns the prefixes in scope at the current point of parsing,
// as (prefix name, prefix IRI) pairs; the default namespace has the name
// "". It is empty before parsing starts. Unless the parser is lenient,
// prefixes that are not NCNames or IRIs are left out.
func (p *ReaderParser) Prefixes() iter.Seq2[string, string] {
	return func(yield func(string, string) bool) {
		p.x.ns.prefixes(func(name, value string) bool {
			if !utf8.ValidString(name) || strings.Contains(name, "&") {
				return true
			}
			if name != "" && !p.lenient && !isNCName(name) {
				return true // we don't return invalid prefixes
			}
			if !utf8.ValidString(value) || strings.Contains(value, "&") {
				return true
			}
			if !p.lenient {
				if _, err := iri.Parse(value); err != nil {
					return true
				}
			}
			return yield(name, value)
		})
	}
}

// BaseIRI returns the base IRI in scope at the current point of parsing.
func (p *ReaderParser) BaseIRI() (string, bool) {
	b := p.currentBaseIRI()
	if !b.ok {
		return "", false
	}
	return b.iri.String(), true
}

// BufferPosition returns the current byte position in the input.
func (p *ReaderParser) BufferPosition() uint64 { return p.x.offset }

func (p *ReaderParser) parseStep() error {
	ev, err := p.x.readEvent()
	if err != nil {
		return fromXML(err)
	}
	if err := p.parseEvent(&ev); err != nil {
		return fromXML(err)
	}
	return nil
}

const (
	rdfNS                = "http://www.w3.org/1999/02/22-rdf-syntax-ns#"
	rdfAbout             = rdfNS + "about"
	rdfAboutEach         = rdfNS + "aboutEach"
	rdfAboutEachPrefix   = rdfNS + "aboutEachPrefix"
	rdfBagID             = rdfNS + "bagID"
	rdfDatatype          = rdfNS + "datatype"
	rdfDescription       = rdfNS + "Description"
	rdfID                = rdfNS + "ID"
	rdfLi                = rdfNS + "li"
	rdfNodeID            = rdfNS + "nodeID"
	rdfParseType         = rdfNS + "parseType"
	rdfRDF               = rdfNS + "RDF"
	rdfResource          = rdfNS + "resource"
	rdfVersionIRI        = rdfNS + "version"
	rdfAnnotation        = rdfNS + "annotation"
	rdfAnnotationNodeID  = rdfNS + "annotationNodeID"
	itsNamespace         = "http://www.w3.org/2005/11/its"
	errStateNotBalanced  = "No state in the stack: the XML is not balanced"
	errNamespaceRequired = "XML namespaces are required in RDF/XML"
)

func isReservedRDFElement(s string) bool {
	switch s {
	case rdfAbout, rdfAboutEach, rdfAboutEachPrefix, rdfBagID, rdfDatatype, rdfID, rdfLi,
		rdfNodeID, rdfParseType, rdfRDF, rdfResource:
		return true
	}
	return false
}

func isReservedRDFAttribute(s string) bool {
	switch s {
	case rdfAboutEach, rdfAboutEachPrefix, rdfLi, rdfRDF, rdfResource:
		return true
	}
	return false
}

type stateKind uint8

const (
	stateDoc stateKind = iota
	stateRDF
	stateNodeElt
	statePropertyElt // resource, literal or empty property element
	stateParseTypeCollectionPropertyElt
	stateParseTypeLiteralPropertyElt
	stateParseTypeTriplePropertyElt
)

type rdfVersion uint8

const (
	versionNone rdfVersion = iota
	versionV11
	versionV12
	versionV12Basic
)

func (v rdfVersion) supportsItsDir() bool     { return v == versionV12 || v == versionV12Basic }
func (v rdfVersion) supportsTripleTerm() bool { return v == versionV12 }
func (v rdfVersion) or(f func() rdfVersion) rdfVersion {
	if v != versionNone {
		return v
	}
	return f()
}

func parseRDFVersion(value string) (rdfVersion, error) {
	switch value {
	case "1.1":
		return versionV11, nil
	case "1.2":
		return versionV12, nil
	case "1.2-basic":
		return versionV12Basic, nil
	}
	return versionNone, errMsgf("The rdf:version value '%s' is not supported, allowed values are '1.1' and '1.2'", value)
}

type optLang struct {
	tag string
	ok  bool
}

type optNamedNode struct {
	node rdf.NamedNode
	ok   bool
}

type optBlankNode struct {
	node rdf.BlankNode
	ok   bool
}

type objectKind uint8

const (
	objectNone objectKind = iota
	objectNode
	objectText
)

// state is one entry of the parser stack: upstream's RdfXmlState enum, as
// one struct. kind says which fields are used.
type state struct {
	kind          stateKind
	baseIRI       optIRI
	language      optLang
	baseDirection rdf.BaseDirection
	rdfVersion    rdfVersion
	subject       rdf.Subject
	// NodeElt
	liCounter uint64
	// property elements
	iri                  rdf.NamedNode
	idAttr               optNamedNode
	annotationAttr       optNamedNode
	annotationNodeIDAttr optBlankNode
	// PropertyElt
	objectKind   objectKind
	objectNode   rdf.Subject
	objectText   string
	datatypeAttr optNamedNode
	// ParseTypeCollectionPropertyElt
	objects []rdf.Subject
	// ParseTypeLiteralPropertyElt
	writer []byte
	emit   bool // false for parseTypeOtherPropertyElt support
	// ParseTypeTriplePropertyElt
	triples []rdf.Triple
}

func (s *state) isObjectDefined() bool {
	switch s.objectKind {
	case objectNode:
		return true
	case objectText:
		return !allWhitespace(s.objectText)
	}
	return false
}

func allWhitespace(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isXMLWhitespace(s[i]) {
			return false
		}
	}
	return true
}

func (p *ReaderParser) top() *state {
	if len(p.state) == 0 {
		return nil
	}
	return &p.state[len(p.state)-1]
}

func (p *ReaderParser) parseEvent(ev *xmlEvent) error {
	switch ev.kind {
	case evStart:
		return p.parseStartEvent(ev)
	case evEnd:
		return p.parseEndEvent(ev)
	case evText:
		text, err := p.unescapeBytes(ev.data)
		if err != nil {
			return err
		}
		return p.parseTextEvent(text)
	case evCData:
		// Upstream escapes the CDATA content and unescapes it back.
		text, err := decodeUTF8(ev.data)
		if err != nil {
			return err
		}
		return p.parseTextEvent(text)
	case evComment, evPI:
		return nil
	case evDecl:
		it := newAttrIter(ev, false)
		for {
			a, ok, err := it.next()
			if !ok {
				return nil
			}
			if err != nil {
				return err
			}
			if string(a.key) == "encoding" {
				if !isUTF8(a.value) {
					return errMsg("Only UTF-8 is supported by the RDF/XML parser")
				}
				return nil
			}
		}
	case evDocType:
		return p.parseDoctype(ev.data)
	case evEOF:
		p.isEnd = true
	}
	return nil
}

func (p *ReaderParser) parseDoctype(dt []byte) error {
	// we extract entities
	doc, err := decodeUTF8(dt)
	if err != nil {
		return err
	}
	pieces := strings.Split(doc, "<")
	for _, input := range pieces[1:] {
		input, ok := strings.CutPrefix(input, "!ENTITY")
		if !ok {
			continue
		}
		if rest, ok := strings.CutPrefix(trimStart(input), "%"); ok {
			input = rest
		}
		input = trimStart(input)
		i := strings.IndexFunc(input, isASCIIWhitespace)
		if i < 0 {
			return errMsg("<!ENTITY declarations should contain both an entity name and an entity value")
		}
		_, w := utf8.DecodeRuneInString(input[i:])
		name, input := input[:i], input[i+w:]
		input, ok = strings.CutPrefix(trimStart(input), "\"")
		if !ok {
			return errMsg("<!ENTITY values should be enclosed in double quotes")
		}
		value, input, ok := strings.Cut(input, "\"")
		if !ok {
			return errMsg("<!ENTITY declarations values should be enclosed in double quotes")
		}
		if !strings.HasPrefix(trimStart(input), ">") {
			return errMsg("<!ENTITY declarations values should end with >")
		}
		// Resolves custom entities within the current entity definition.
		value, err := unescapeWith(value, p.resolveEntity)
		if err != nil {
			return err
		}
		p.customEntities[name] = value
	}
	return nil
}

// trimStart is Rust's str::trim_start (Unicode White_Space).
func trimStart(s string) string { return strings.TrimLeftFunc(s, unicode.IsSpace) }

// isASCIIWhitespace is Rust's char::is_ascii_whitespace.
func isASCIIWhitespace(c rune) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\x0C' || c == '\r'
}

type parseType uint8

const (
	parseTypeDefault parseType = iota
	parseTypeCollection
	parseTypeLiteral
	parseTypeResource
	parseTypeTriple
	parseTypeOther
)

type propertyAttr struct {
	predicate rdf.NamedNode
	value     string
}

func (p *ReaderParser) parseStartEvent(ev *xmlEvent) error {
	// Literal case
	if top := p.top(); top != nil && top.kind == stateParseTypeLiteralPropertyElt {
		name, err := decodeUTF8(ev.name())
		if err != nil {
			return err
		}
		w := append(top.writer, '<')
		w = append(w, name...)
		it := newAttrIter(ev, true)
		for {
			a, ok, err := it.next()
			if !ok {
				break
			}
			if err != nil {
				return err
			}
			w = append(w, ' ')
			w = append(w, a.key...)
			w = append(w, '=', '"')
			w = append(w, a.value...) // raw, as quick-xml copies it
			w = append(w, '"')
		}
		if p.inLiteralDepth == 0 {
			p.x.ns.prefixes(func(prefix, ns string) bool {
				if prefix == "" {
					w = append(w, " xmlns=\""...)
				} else {
					w = append(w, " xmlns:"...)
					w = append(w, prefix...)
					w = append(w, '=', '"')
				}
				w = append(w, ns...)
				w = append(w, '"')
				return true
			})
		}
		top.writer = append(w, '>')
		p.inLiteralDepth++
		return nil
	}

	tagNS, tagLocal := p.x.ns.resolve(ev.name(), true)
	tagName, err := p.resolveNSName(tagNS, tagLocal)
	if err != nil {
		return err
	}

	// We read attributes
	var (
		language                                                  optLang
		baseIRI                                                   optIRI
		idAttr                                                    string
		hasIDAttr                                                 bool
		nodeIDAttr                                                optBlankNode
		aboutAttr, resourceAttr, datatypeAttr, typeAttr           *attr
		propertyAttrs                                             []propertyAttr
		pType                                                     = parseTypeDefault
		baseDirectionAttr, annotationAttrRaw, annotationNodeIDRaw *attr
		version                                                   rdfVersion
	)

	it := newAttrIter(ev, true)
	for {
		a, ok, err := it.next()
		if !ok {
			break
		}
		if err != nil {
			return err
		}
		attrNS, attrLocal := p.x.ns.resolve(a.key, false)
		switch {
		case attrNS.kind == resolveBound && attrNS.ns == xmlNamespace:
			switch string(attrLocal) {
			case "lang":
				v, err := p.convertAttribute(&a)
				if err != nil {
					return err
				}
				tag := asciiLower(v)
				if !p.lenient {
					if _, err := langtag.Parse(tag); err != nil {
						return errInvalidLanguageTag(tag, err)
					}
				}
				language = optLang{tag, true}
			case "base":
				v, err := p.convertAttribute(&a)
				if err != nil {
					return err
				}
				if p.lenient {
					baseIRI = optIRI{iri.ParseUnchecked(v), true}
				} else {
					b, err := iri.Parse(v)
					if err != nil {
						return errInvalidIRI(v, err)
					}
					baseIRI = optIRI{b, true}
				}
			}
			// We ignore other xml attributes
		case bytes.HasPrefix(a.key, []byte("xml")):
			// We ignore other xml attributes
		case attrNS.kind == resolveBound && attrNS.ns == itsNamespace && string(attrLocal) == "dir":
			baseDirectionAttr = &a
		case attrNS.kind == resolveBound && attrNS.ns == itsNamespace && string(attrLocal) == "version":
			// We ignore its:version
		default:
			attributeURL, err := p.resolveNSName(attrNS, attrLocal)
			if err != nil {
				return err
			}
			switch attributeURL {
			case rdfID:
				id, err := p.convertAttribute(&a)
				if err != nil {
					return err
				}
				if !isNCName(id) {
					return errMsgf("%s is not a valid rdf:ID value", id)
				}
				idAttr, hasIDAttr = "#"+id, true
			case rdfBagID:
				bagID, err := p.convertAttribute(&a)
				if err != nil {
					return err
				}
				if !isNCName(bagID) {
					return errMsgf("%s is not a valid rdf:bagID value", bagID)
				}
			case rdfNodeID:
				id, err := p.convertAttribute(&a)
				if err != nil {
					return err
				}
				if !isNCName(id) {
					return errMsgf("%s is not a valid rdf:nodeID value", id)
				}
				nodeIDAttr = optBlankNode{rdf.NewBlankNodeUnchecked(id), true}
			case rdfAbout:
				aboutAttr = &a
			case rdfResource:
				resourceAttr = &a
			case rdfDatatype:
				datatypeAttr = &a
			case rdfParseType:
				v, err := p.convertAttribute(&a)
				if err != nil {
					return err
				}
				switch v {
				case "Collection":
					pType = parseTypeCollection
				case "Literal":
					pType = parseTypeLiteral
				case "Resource":
					pType = parseTypeResource
				case "Triple":
					pType = parseTypeTriple
				default:
					pType = parseTypeOther
				}
			case rdfVersionIRI:
				v, err := p.convertAttribute(&a)
				if err != nil {
					return err
				}
				if version, err = parseRDFVersion(v); err != nil {
					return err
				}
			case rdfAnnotation:
				annotationAttrRaw = &a
			case rdfAnnotationNodeID:
				annotationNodeIDRaw = &a
			case rdf.RDFType.IRI():
				typeAttr = &a
			default:
				if isReservedRDFAttribute(attributeURL) {
					return errMsgf("%s is not a valid attribute", attributeURL)
				}
				predicate, err := p.parseIRI(attributeURL)
				if err != nil {
					return err
				}
				v, err := p.convertAttribute(&a)
				if err != nil {
					return err
				}
				propertyAttrs = append(propertyAttrs, propertyAttr{predicate, v})
			}
		}
	}

	// Parsing with the base URI
	var id optNamedNode
	if hasIDAttr {
		n, err := p.resolveIRI(baseIRI, idAttr)
		if err != nil {
			return err
		}
		if !p.lenient {
			if _, seen := p.knownRDFID[n.IRI()]; seen {
				return errMsgf("%s has already been used as rdf:ID value", n)
			}
			p.knownRDFID[n.IRI()] = struct{}{}
		}
		id = optNamedNode{n, true}
	}
	about, err := p.convertOptIRIAttribute(baseIRI, aboutAttr)
	if err != nil {
		return err
	}
	resource, err := p.convertOptIRIAttribute(baseIRI, resourceAttr)
	if err != nil {
		return err
	}
	datatype, err := p.convertOptIRIAttribute(baseIRI, datatypeAttr)
	if err != nil {
		return err
	}
	typ, err := p.convertOptIRIAttribute(baseIRI, typeAttr)
	if err != nil {
		return err
	}
	baseDirection := rdf.NoDirection
	if version.or(p.currentRDFVersion).supportsItsDir() && baseDirectionAttr != nil {
		v, err := p.convertAttribute(baseDirectionAttr)
		if err != nil {
			return err
		}
		switch v {
		case "ltr":
			baseDirection = rdf.LTR
		case "rtl":
			baseDirection = rdf.RTL
		default:
			return errMsgf("Invalid base direction: '%s'", v)
		}
	}
	annotation, err := p.convertOptIRIAttribute(baseIRI, annotationAttrRaw)
	if err != nil {
		return err
	}
	var annotationNodeID optBlankNode
	if annotationNodeIDRaw != nil {
		v, err := p.convertAttribute(annotationNodeIDRaw)
		if err != nil {
			return err
		}
		if !isNCName(v) {
			return errMsgf("%s is not a valid rdf:annotationNodeID value", v)
		}
		annotationNodeID = optBlankNode{rdf.NewBlankNodeUnchecked(v), true}
	}

	top := p.top()
	if top == nil {
		return errMsg(errStateNotBalanced)
	}
	var newState state
	switch top.kind {
	case stateDoc:
		switch {
		case tagName == rdfRDF:
			newState = state{kind: stateRDF, baseIRI: baseIRI, language: language, baseDirection: baseDirection, rdfVersion: version}
		case isReservedRDFElement(tagName):
			return errMsgf("Invalid node element tag name: %s", tagName)
		default:
			n, err := p.parseIRI(tagName)
			if err != nil {
				return err
			}
			if newState, err = p.buildNodeElt(n, baseIRI, language, baseDirection, id, nodeIDAttr, about, typ, propertyAttrs, version); err != nil {
				return err
			}
		}
	case stateRDF, statePropertyElt, stateParseTypeCollectionPropertyElt, stateParseTypeTriplePropertyElt:
		if isReservedRDFElement(tagName) {
			return errMsgf("Invalid property element tag name: %s", tagName)
		}
		n, err := p.parseIRI(tagName)
		if err != nil {
			return err
		}
		if newState, err = p.buildNodeElt(n, baseIRI, language, baseDirection, id, nodeIDAttr, about, typ, propertyAttrs, version); err != nil {
			return err
		}
	case stateNodeElt:
		subject := top.subject
		var predicate rdf.NamedNode
		switch {
		case tagName == rdfLi:
			top.liCounter++
			predicate = rdf.NewNamedNodeUnchecked(rdfNS + "_" + strconv.FormatUint(top.liCounter, 10))
		case isReservedRDFElement(tagName) || tagName == rdfDescription:
			return errMsgf("Invalid property element tag name: %s", tagName)
		default:
			if predicate, err = p.parseIRI(tagName); err != nil {
				return err
			}
		}
		base := state{
			iri: predicate, baseIRI: baseIRI, language: language, baseDirection: baseDirection,
			subject: subject, idAttr: id, annotationAttr: annotation, annotationNodeIDAttr: annotationNodeID,
			rdfVersion: version,
		}
		switch pType {
		case parseTypeDefault:
			newState = base
			newState.kind = statePropertyElt
			newState.datatypeAttr = datatype
			if resource.ok || nodeIDAttr.ok || len(propertyAttrs) > 0 {
				var object rdf.Subject
				switch {
				case resource.ok && nodeIDAttr.ok:
					return errMsg("Not both rdf:resource and rdf:nodeID could be set at the same time")
				case resource.ok:
					object = resource.node
				case nodeIDAttr.ok:
					object = nodeIDAttr.node
				default:
					object = rdf.FreshBlankNode()
				}
				p.emitPropertyAttrs(object, propertyAttrs, language, baseDirection)
				if typ.ok {
					p.emitTriple(rdf.Triple{Subject: object, Predicate: rdf.RDFType, Object: typ.node})
				}
				newState.objectKind, newState.objectNode = objectNode, object
			}
		case parseTypeLiteral, parseTypeOther:
			newState = base
			newState.kind = stateParseTypeLiteralPropertyElt
			newState.writer = []byte{}
			newState.emit = pType == parseTypeLiteral
		case parseTypeResource:
			newState = p.buildParseTypeResourcePropertyElt(predicate, baseIRI, language, baseDirection, version, subject, id, annotation, annotationNodeID)
		case parseTypeCollection:
			newState = base
			newState.kind = stateParseTypeCollectionPropertyElt
		case parseTypeTriple:
			newState = base
			newState.kind = stateParseTypeTriplePropertyElt
		}
	case stateParseTypeLiteralPropertyElt:
		return errMsg("ParseTypeLiteralPropertyElt production children should never be considered as a RDF/XML content")
	}
	p.state = append(p.state, newState)
	return nil
}

func (p *ReaderParser) parseEndEvent(ev *xmlEvent) error {
	// Literal case
	if p.inLiteralDepth > 0 {
		top := p.top()
		if top == nil || top.kind != stateParseTypeLiteralPropertyElt {
			// divergence: unreachable!() upstream; an error here.
			return errMsg(errStateNotBalanced)
		}
		name, err := decodeUTF8(ev.data)
		if err != nil {
			return err
		}
		top.writer = append(append(append(top.writer, '<', '/'), name...), '>')
		p.inLiteralDepth--
		return nil
	}
	if n := len(p.state); n > 0 {
		current := p.state[n-1]
		p.state = p.state[:n-1]
		return p.endState(&current)
	}
	return nil
}

func (p *ReaderParser) parseTextEvent(text string) error {
	top := p.top()
	if top != nil {
		switch top.kind {
		case statePropertyElt:
			if top.isObjectDefined() {
				if allWhitespace(text) {
					return nil // whitespace anyway, we ignore
				}
				return errMsgf("Unexpected text event: '%s'", text)
			}
			top.objectKind, top.objectNode, top.objectText = objectText, nil, text
			return nil
		case stateParseTypeLiteralPropertyElt:
			top.writer = appendEscaped(top.writer, text)
			return nil
		}
	}
	if allWhitespace(text) {
		return nil
	}
	return errMsgf("Unexpected text event: '%s'", text)
}

func (p *ReaderParser) resolveNSName(ns resolved, local []byte) (string, error) {
	switch ns.kind {
	case resolveBound:
		v, err := decodeUTF8(append([]byte(ns.ns), local...))
		if err != nil {
			return "", err
		}
		return unescapeWith(v, p.resolveEntity)
	case resolveUnknown:
		prefix, err := decodeUTF8([]byte(ns.ns))
		if err != nil {
			return "", err
		}
		return "", errMsgf("Unknown prefix %s:", prefix)
	}
	return "", errMsg(errNamespaceRequired)
}

func (p *ReaderParser) buildNodeElt(
	n rdf.NamedNode,
	baseIRI optIRI,
	language optLang,
	baseDirection rdf.BaseDirection,
	idAttr optNamedNode,
	nodeIDAttr optBlankNode,
	aboutAttr optNamedNode,
	typeAttr optNamedNode,
	propertyAttrs []propertyAttr,
	version rdfVersion,
) (state, error) {
	var subject rdf.Subject
	switch {
	case idAttr.ok && nodeIDAttr.ok:
		return state{}, errMsg("Not both rdf:ID and rdf:nodeID could be set at the same time")
	case nodeIDAttr.ok && aboutAttr.ok:
		return state{}, errMsg("Not both rdf:nodeID and rdf:resource could be set at the same time")
	case idAttr.ok && aboutAttr.ok:
		return state{}, errMsg("Not both rdf:ID and rdf:resource could be set at the same time")
	case idAttr.ok:
		subject = idAttr.node
	case nodeIDAttr.ok:
		subject = nodeIDAttr.node
	case aboutAttr.ok:
		subject = aboutAttr.node
	default:
		subject = rdf.FreshBlankNode()
	}

	p.emitPropertyAttrs(subject, propertyAttrs, language, baseDirection)

	if typeAttr.ok {
		p.emitTriple(rdf.Triple{Subject: subject, Predicate: rdf.RDFType, Object: typeAttr.node})
	}

	if n.IRI() != rdfDescription {
		p.emitTriple(rdf.Triple{Subject: subject, Predicate: rdf.RDFType, Object: n})
	}
	return state{
		kind:          stateNodeElt,
		baseIRI:       baseIRI,
		language:      language,
		baseDirection: baseDirection,
		subject:       subject,
		rdfVersion:    version,
	}, nil
}

func (p *ReaderParser) buildParseTypeResourcePropertyElt(
	predicate rdf.NamedNode,
	baseIRI optIRI,
	language optLang,
	baseDirection rdf.BaseDirection,
	version rdfVersion,
	subject rdf.Subject,
	idAttr optNamedNode,
	annotationAttr optNamedNode,
	annotationNodeIDAttr optBlankNode,
) state {
	object := rdf.FreshBlankNode()
	triple := rdf.Triple{Subject: subject, Predicate: predicate, Object: object}
	p.reifyAndAnnotation(triple, idAttr, annotationAttr, annotationNodeIDAttr)
	p.emitTriple(triple)
	return state{
		kind:          stateNodeElt,
		baseIRI:       baseIRI,
		language:      language,
		baseDirection: baseDirection,
		subject:       object,
		rdfVersion:    version,
	}
}

func (p *ReaderParser) endState(s *state) error {
	switch s.kind {
	case statePropertyElt:
		var object rdf.Term
		switch s.objectKind {
		case objectNode:
			object = s.objectNode
		case objectText:
			object = p.newLiteral(s.objectText, s.language, s.baseDirection, s.datatypeAttr)
		default:
			object = p.newLiteral("", s.language, s.baseDirection, s.datatypeAttr)
		}
		triple := rdf.Triple{Subject: s.subject, Predicate: s.iri, Object: object}
		p.reifyAndAnnotation(triple, s.idAttr, s.annotationAttr, s.annotationNodeIDAttr)
		p.emitTriple(triple)
	case stateParseTypeCollectionPropertyElt:
		var current rdf.Subject = rdf.RDFNil
		for i := len(s.objects) - 1; i >= 0; i-- {
			subject := rdf.FreshBlankNode()
			p.emitTriple(rdf.Triple{Subject: subject, Predicate: rdf.RDFFirst, Object: s.objects[i]})
			p.emitTriple(rdf.Triple{Subject: subject, Predicate: rdf.RDFRest, Object: current})
			current = subject
		}
		triple := rdf.Triple{Subject: s.subject, Predicate: s.iri, Object: current}
		p.reifyAndAnnotation(triple, s.idAttr, s.annotationAttr, s.annotationNodeIDAttr)
		p.emitTriple(triple)
	case stateParseTypeLiteralPropertyElt:
		if s.emit {
			if len(s.writer) == 0 {
				return errMsgf("No value found for rdf:XMLLiteral value of property %s", s.iri)
			}
			if !utf8.Valid(s.writer) {
				return errMsg("The XML literal is not in valid UTF-8")
			}
			triple := rdf.Triple{
				Subject:   s.subject,
				Predicate: s.iri,
				Object:    rdf.NewTypedLiteral(string(s.writer), rdf.RDFXMLLiteral),
			}
			p.reifyAndAnnotation(triple, s.idAttr, s.annotationAttr, s.annotationNodeIDAttr)
			p.emitTriple(triple)
		}
	case stateNodeElt:
		if top := p.top(); top != nil {
			switch top.kind {
			case statePropertyElt:
				if top.isObjectDefined() {
					return errMsg("Unexpected node, a text value is already present")
				}
				top.objectKind, top.objectNode, top.objectText = objectNode, s.subject, ""
			case stateParseTypeCollectionPropertyElt:
				top.objects = append(top.objects, s.subject)
			}
		}
	case stateParseTypeTriplePropertyElt:
		if s.rdfVersion.or(p.currentRDFVersion).supportsTripleTerm() {
			if len(s.triples) != 1 {
				return errMsg("rdf:parseType=\"Triple\" can only include a single triple")
			}
			triple := rdf.Triple{Subject: s.subject, Predicate: s.iri, Object: rdf.TripleTerm{Triple: s.triples[0]}}
			p.reifyAndAnnotation(triple, s.idAttr, s.annotationAttr, s.annotationNodeIDAttr)
			p.emitTriple(triple)
		}
	}
	return nil
}

func (p *ReaderParser) newLiteral(value string, language optLang, baseDirection rdf.BaseDirection, datatype optNamedNode) rdf.Literal {
	if datatype.ok {
		return rdf.NewTypedLiteral(value, datatype.node)
	}
	if !language.ok {
		language = p.currentLanguage()
	}
	if language.ok {
		// divergence: oxrdf can hold a language-tagged string with an
		// empty tag (lenient mode, xml:lang=""); gordf's Literal cannot,
		// so that becomes a simple literal.
		if baseDirection != rdf.NoDirection {
			return rdf.NewDirectionalLanguageTaggedLiteralUnchecked(value, language.tag, baseDirection)
		}
		return rdf.NewLanguageTaggedLiteralUnchecked(value, language.tag)
	}
	return rdf.NewSimpleLiteral(value)
}

func (p *ReaderParser) reifyAndAnnotation(triple rdf.Triple, statementID, annotation optNamedNode, annotationNodeID optBlankNode) {
	if statementID.ok {
		id := statementID.node
		p.emitTriple(rdf.Triple{Subject: id, Predicate: rdf.RDFType, Object: rdf.RDFStatement})
		p.emitTriple(rdf.Triple{Subject: id, Predicate: rdf.RDFSubject, Object: triple.Subject})
		p.emitTriple(rdf.Triple{Subject: id, Predicate: rdf.RDFPredicate, Object: triple.Predicate})
		p.emitTriple(rdf.Triple{Subject: id, Predicate: rdf.RDFObject, Object: triple.Object})
	}
	if annotation.ok {
		p.emitTriple(rdf.Triple{Subject: annotation.node, Predicate: rdf.RDFReifies, Object: rdf.TripleTerm{Triple: triple}})
	}
	if annotationNodeID.ok {
		p.emitTriple(rdf.Triple{Subject: annotationNodeID.node, Predicate: rdf.RDFReifies, Object: rdf.TripleTerm{Triple: triple}})
	}
}

func (p *ReaderParser) emitPropertyAttrs(subject rdf.Subject, attrs []propertyAttr, language optLang, baseDirection rdf.BaseDirection) {
	for _, a := range attrs {
		var object rdf.Literal
		lang := language
		if !lang.ok {
			lang = p.currentLanguage()
		}
		if lang.ok {
			dir := baseDirection
			if dir == rdf.NoDirection {
				dir = p.currentBaseDirection()
			}
			if dir != rdf.NoDirection {
				object = rdf.NewDirectionalLanguageTaggedLiteralUnchecked(a.value, lang.tag, dir)
			} else {
				object = rdf.NewLanguageTaggedLiteralUnchecked(a.value, lang.tag)
			}
		} else {
			object = rdf.NewSimpleLiteral(a.value)
		}
		p.emitTriple(rdf.Triple{Subject: subject, Predicate: a.predicate, Object: object})
	}
}

func (p *ReaderParser) emitTriple(t rdf.Triple) {
	for i := len(p.state) - 1; i >= 0; i-- {
		if s := &p.state[i]; s.kind == stateParseTypeTriplePropertyElt {
			s.triples = append(s.triples, t)
			return
		}
	}
	p.results = append(p.results, t)
}

func (p *ReaderParser) unescapeBytes(b []byte) (string, error) {
	s, err := decodeUTF8(b)
	if err != nil {
		return "", err
	}
	return unescapeWith(s, p.resolveEntity)
}

func (p *ReaderParser) convertAttribute(a *attr) (string, error) {
	return p.unescapeBytes(a.value)
}

func (p *ReaderParser) convertOptIRIAttribute(base optIRI, a *attr) (optNamedNode, error) {
	if a == nil {
		return optNamedNode{}, nil
	}
	v, err := p.convertAttribute(a)
	if err != nil {
		return optNamedNode{}, err
	}
	n, err := p.resolveIRI(base, v)
	if err != nil {
		return optNamedNode{}, err
	}
	return optNamedNode{n, true}, nil
}

func (p *ReaderParser) resolveIRI(base optIRI, relative string) (rdf.NamedNode, error) {
	if !base.ok {
		base = p.currentBaseIRI()
	}
	if !base.ok {
		return p.parseIRI(relative)
	}
	if p.lenient {
		return rdf.NewNamedNodeUnchecked(base.iri.ResolveUnchecked(relative).String()), nil
	}
	resolved, err := base.iri.Resolve(relative)
	if err != nil {
		return rdf.NamedNode{}, errInvalidIRI(relative, err)
	}
	return rdf.NewNamedNodeUnchecked(resolved.String()), nil
}

func (p *ReaderParser) parseIRI(relative string) (rdf.NamedNode, error) {
	if !p.lenient {
		if _, err := iri.Parse(relative); err != nil {
			return rdf.NamedNode{}, errInvalidIRI(relative, err)
		}
	}
	return rdf.NewNamedNodeUnchecked(relative), nil
}

func (p *ReaderParser) currentLanguage() optLang {
	for i := len(p.state) - 1; i >= 0; i-- {
		if s := &p.state[i]; s.kind != stateDoc && s.language.ok {
			return s.language
		}
	}
	return optLang{}
}

func (p *ReaderParser) currentBaseDirection() rdf.BaseDirection {
	for i := len(p.state) - 1; i >= 0; i-- {
		if s := &p.state[i]; s.kind != stateDoc && s.baseDirection != rdf.NoDirection {
			return s.baseDirection
		}
	}
	return rdf.NoDirection
}

func (p *ReaderParser) currentBaseIRI() optIRI {
	for i := len(p.state) - 1; i >= 0; i-- {
		if s := &p.state[i]; s.baseIRI.ok {
			return s.baseIRI
		}
	}
	return optIRI{}
}

func (p *ReaderParser) currentRDFVersion() rdfVersion {
	for i := len(p.state) - 1; i >= 0; i-- {
		if s := &p.state[i]; s.kind != stateDoc && s.rdfVersion != versionNone {
			return s.rdfVersion
		}
	}
	return versionV11
}

func (p *ReaderParser) resolveEntity(e string) (string, bool) {
	if v, ok := resolvePredefinedEntity(e); ok {
		return v, true
	}
	v, ok := p.customEntities[e]
	return v, ok
}

func isUTF8(encoding []byte) bool {
	switch asciiLower(string(encoding)) {
	case "unicode-1-1-utf-8", "unicode11utf8", "unicode20utf8", "utf-8", "utf8", "x-unicode20utf8":
		return true
	}
	return false
}

// asciiLower is Rust's str::to_ascii_lowercase.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}
