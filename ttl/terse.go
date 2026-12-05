package ttl

import (
	"strings"

	iri "github.com/stigsb/goiri"
	"github.com/stigsb/gordf/rdf"
)

// Port of oxttl's terse.rs: the shared recognizer of Turtle and TriG.

type trigStateKind uint8

const (
	tsTriGDoc trigStateKind = iota
	tsExpectDot
	tsBaseExpectIRI
	tsPrefixExpectPrefix
	tsPrefixExpectIRI
	tsVersionExpectVersion
	tsTriplesOrGraph
	tsWrappedGraphBlankNodePropertyListCurrent
	tsSubjectBlankNodePropertyListEnd
	tsSubjectBlankNodePropertyListAfter
	tsSubjectCollectionBeginning
	tsSubjectCollectionPossibleEnd
	tsWrappedGraphOrPredicateObjectList
	tsWrappedGraph
	tsWrappedGraphPossibleEnd
	tsGraphName
	tsGraphNameAnonEnd
	tsTriples
	tsTriplesBlankNodePropertyListCurrent
	tsMaybePredicateObjectList
	tsPredicateObjectList
	tsPredicateObjectListEnd
	tsPredicateObjectListPossibleContinuation
	tsObjectsList
	tsAnnotationBlock
	tsAnnotationEnd
	tsVerb
	tsObject
	tsObjectBlankNodePropertyListCurrent
	tsObjectBlankNodePropertyListEnd
	tsObjectCollectionBeginning
	tsObjectCollectionPossibleEnd
	tsLiteralPossibleSuffix
	tsLiteralExpectDatatype
	tsSubjectReifiedTripleEnd
	tsObjectReifiedTripleEnd
	tsTripleTermEnd
	tsEndOfReifiedTripleBeforeReifier
	tsReifier
	tsReifiedTripleSubject
	tsReifiedTripleObject
	tsQuotedAnonEnd
)

// trigState is one TriGState. Only the fields of its variant are set:
// term (WrappedGraphOrPredicateObjectList), name (PrefixExpectIri), value
// and flag=emit (LiteralPossibleSuffix, LiteralExpectDatatype), flag=emit
// (ObjectReifiedTripleEnd, TripleTermEnd), flag=with_reifier
// (AnnotationBlock, AnnotationEnd), flag=is_reified
// (ReifiedTripleSubject, ReifiedTripleObject), triple (Reifier).
type trigState struct {
	kind   trigStateKind
	flag   bool
	term   rdf.Subject
	name   string
	value  string
	triple rdf.Triple
}

type trigRecognizer struct {
	stack        []trigState
	curSubject   []rdf.Subject
	curPredicate []rdf.NamedNode
	curObject    []rdf.Term
	curGraph     rdf.GraphName
	curReifier   []rdf.Subject
	lenient      bool
	// context
	options       lexerOptions
	withGraphName bool
	prefixes      map[string]iri.IRI
}

func newTriGParser(data []byte, isEnding, withGraphName, lenient bool, base *iri.IRI, prefixes map[string]iri.IRI) parser {
	r := &trigRecognizer{
		stack:         []trigState{{kind: tsTriGDoc}},
		curGraph:      rdf.DefaultGraph{},
		lenient:       lenient,
		withGraphName: withGraphName,
		prefixes:      make(map[string]iri.IRI, len(prefixes)),
	}
	for k, v := range prefixes {
		r.prefixes[k] = v
	}
	if base != nil {
		r.options = lexerOptions{baseIRI: *base, hasBaseIRI: true}
	}
	return parser{
		lexer: newLexer(n3Lexer{mode: modeTurtle, lenient: lenient}, data, isEnding, []byte("#")),
		rules: r,
	}
}

func (r *trigRecognizer) lexerOptions() *lexerOptions { return &r.options }

func (r *trigRecognizer) errorRecoveryState() {
	r.stack = r.stack[:0]
	r.curSubject = r.curSubject[:0]
	r.curPredicate = r.curPredicate[:0]
	r.curObject = r.curObject[:0]
	r.curReifier = r.curReifier[:0]
	r.curGraph = rdf.DefaultGraph{}
}

// error is upstream's TriGRecognizer::error. Unlike errorRecoveryState it
// keeps cur_reifier, as upstream.
func (r *trigRecognizer) error(errors *[]string, msg string) {
	*errors = append(*errors, msg)
	r.stack = r.stack[:0]
	r.curSubject = r.curSubject[:0]
	r.curPredicate = r.curPredicate[:0]
	r.curObject = r.curObject[:0]
	r.curGraph = rdf.DefaultGraph{}
}

func (r *trigRecognizer) push(k trigStateKind) { r.stack = append(r.stack, trigState{kind: k}) }

func (r *trigRecognizer) pushFlag(k trigStateKind, flag bool) {
	r.stack = append(r.stack, trigState{kind: k, flag: flag})
}

// pushReifiedTriple pushes the states that read "rtSubject verb rtObject
// reifier?" after '<<'.
func (r *trigRecognizer) pushReifiedTriple() {
	r.push(tsEndOfReifiedTripleBeforeReifier)
	r.pushFlag(tsReifiedTripleObject, true)
	r.push(tsVerb)
	r.pushFlag(tsReifiedTripleSubject, true)
}

// pushTripleTerm pushes the states that read "ttSubject verb ttObject"
// after '<<('.
func (r *trigRecognizer) pushTripleTerm(emit bool) {
	r.pushFlag(tsTripleTermEnd, emit)
	r.pushFlag(tsReifiedTripleObject, false)
	r.push(tsVerb)
	r.pushFlag(tsReifiedTripleSubject, false)
}

func (r *trigRecognizer) resolve(tok token) (rdf.NamedNode, string) {
	return resolveLocalName(tok.prefix, tok.value, tok.mightBeInvalidIRI, r.prefixes)
}

func (r *trigRecognizer) emitQuad(results *[]rdf.Quad) {
	*results = append(*results, rdf.Quad{
		Subject:   last(r.curSubject),
		Predicate: last(r.curPredicate),
		Object:    last(r.curObject),
		Graph:     r.curGraph,
	})
}

func (r *trigRecognizer) curTriple() rdf.Triple {
	return rdf.Triple{Subject: last(r.curSubject), Predicate: last(r.curPredicate), Object: last(r.curObject)}
}

func (r *trigRecognizer) emitReifies(results *[]rdf.Quad, reifier rdf.Subject, triple rdf.Triple) {
	*results = append(*results, rdf.Quad{
		Subject:   reifier,
		Predicate: rdf.RDFReifies,
		Object:    rdf.TripleTerm{Triple: triple},
		Graph:     r.curGraph,
	})
}

func (r *trigRecognizer) datatypeChecks(errors *[]string, datatype string) {
	if !r.lenient && datatype == rdf.RDFLangString.IRI() {
		*errors = append(*errors, "The datatype of a literal without a language tag must not be rdf:langString")
	}
	if !r.lenient && datatype == rdf.RDFDirLangString.IRI() {
		*errors = append(*errors, "The datatype of a literal without a base direction must not be rdf:dirLangString")
	}
}

// literalObject returns the literal of a numeric or boolean token.
func literalObject(tok token) (rdf.Literal, bool) {
	switch tok.kind {
	case tokInteger:
		return rdf.NewTypedLiteral(tok.value, rdf.XSDInteger), true
	case tokDecimal:
		return rdf.NewTypedLiteral(tok.value, rdf.XSDDecimal), true
	case tokDouble:
		return rdf.NewTypedLiteral(tok.value, rdf.XSDDouble), true
	case tokPlainKeyword:
		if tok.value == "true" || tok.value == "false" {
			return rdf.NewTypedLiteral(tok.value, rdf.XSDBoolean), true
		}
	}
	return rdf.Literal{}, false
}

func (r *trigRecognizer) recognizeNext(tok token, lineJump bool, results *[]rdf.Quad, errors *[]string) {
	if lineJump {
		return
	}
	n := len(r.stack)
	if n == 0 {
		if tok.isPunct(".") || tok.isPunct("}") {
			// TODO upstream: be smarter depending if we are in '{' or not
			r.push(tsTriGDoc)
		}
		return
	}
	rule := r.stack[n-1]
	r.stack[n-1] = trigState{}
	r.stack = r.stack[:n-1]
	again := func() { r.recognizeNext(tok, false, results, errors) }

	switch rule.kind {
	// [1] 	trigDoc 	::= 	(directive | block)*
	// [2] 	block 	::= 	triplesOrGraph | wrappedGraph | triples2 | ("GRAPH" labelOrSubject wrappedGraph)
	// [8] 	directive 	::= 	prefixID | base | version | sparqlPrefix | sparqlBase | sparqlVersion
	// [9] 	prefixID 	::= 	'@prefix' PNAME_NS IRIREF '.'
	// [10] base 	::= 	'@base' IRIREF '.'
	// [11] version 	::= 	'@version' VersionSpecifier '.'
	// [12] sparqlPrefix 	::= 	"PREFIX" PNAME_NS IRIREF
	// [13] sparqlBase 	::= 	"BASE" IRIREF
	// [14] sparqlVersion 	::= 	"VERSION" VersionSpecifier
	case tsTriGDoc:
		r.curGraph = rdf.DefaultGraph{}
		r.push(tsTriGDoc)
		switch {
		case tok.kind == tokPlainKeyword && strings.EqualFold(tok.value, "base"):
			r.push(tsBaseExpectIRI)
		case tok.kind == tokPlainKeyword && strings.EqualFold(tok.value, "prefix"):
			r.push(tsPrefixExpectPrefix)
		case tok.kind == tokPlainKeyword && strings.EqualFold(tok.value, "version"):
			r.push(tsVersionExpectVersion)
		case tok.kind == tokLangTag && tok.value == "prefix" && tok.direction == rdf.NoDirection:
			r.push(tsExpectDot)
			r.push(tsPrefixExpectPrefix)
		case tok.kind == tokLangTag && tok.value == "base" && tok.direction == rdf.NoDirection:
			r.push(tsExpectDot)
			r.push(tsBaseExpectIRI)
		case tok.kind == tokLangTag && tok.value == "version" && tok.direction == rdf.NoDirection:
			r.push(tsExpectDot)
			r.push(tsVersionExpectVersion)
		case tok.kind == tokPlainKeyword && strings.EqualFold(tok.value, "graph") && r.withGraphName:
			r.push(tsWrappedGraph)
			r.push(tsGraphName)
		case tok.isPunct("{") && r.withGraphName:
			r.push(tsWrappedGraph)
			again()
		default:
			r.push(tsTriplesOrGraph)
			again()
		}
	case tsExpectDot:
		if len(r.curSubject) > 0 {
			pop(&r.curSubject)
		}
		if !tok.isPunct(".") {
			*errors = append(*errors, "A dot is expected at the end of statements")
			again()
		}
	case tsBaseExpectIRI:
		if tok.kind == tokIRIRef {
			r.options = lexerOptions{baseIRI: iri.ParseUnchecked(tok.value), hasBaseIRI: true}
		} else {
			r.error(errors, "The BASE keyword should be followed by an IRI")
		}
	case tsPrefixExpectPrefix:
		if tok.kind == tokPrefixedName && tok.value == "" {
			r.stack = append(r.stack, trigState{kind: tsPrefixExpectIRI, name: tok.prefix})
		} else {
			r.error(errors, "The PREFIX keyword should be followed by a prefix like 'ex:'")
		}
	case tsPrefixExpectIRI:
		if tok.kind == tokIRIRef {
			r.prefixes[rule.name] = iri.ParseUnchecked(tok.value)
		} else {
			r.error(errors, "The PREFIX declaration should be followed by a prefix and its value as an IRI")
		}
	case tsVersionExpectVersion:
		if tok.kind != tokString {
			r.error(errors, "The VERSION keyword should be followed by a single quoted string like \"1.2\"")
		}
	// [3] 	triplesOrGraph 	::= 	(labelOrSubject (wrappedGraph | (predicateObjectList '.'))) | (reifiedTriple predicateObjectList? '.')
	// [4] 	triples2 	::= 	(blankNodePropertyList predicateObjectList? '.') | (collection predicateObjectList '.')'
	case tsTriplesOrGraph:
		switch {
		case tok.kind == tokIRIRef:
			r.stack = append(r.stack, trigState{kind: tsWrappedGraphOrPredicateObjectList, term: rdf.NewNamedNodeUnchecked(tok.value)})
		case tok.kind == tokPrefixedName:
			t, err := r.resolve(tok)
			if err != "" {
				r.error(errors, err)
				return
			}
			r.stack = append(r.stack, trigState{kind: tsWrappedGraphOrPredicateObjectList, term: t})
		case tok.kind == tokBlankNodeLabel:
			r.stack = append(r.stack, trigState{kind: tsWrappedGraphOrPredicateObjectList, term: rdf.NewBlankNodeUnchecked(tok.value)})
		case tok.isPunct("["):
			r.push(tsWrappedGraphBlankNodePropertyListCurrent)
		case tok.isPunct("("):
			r.push(tsExpectDot)
			r.push(tsPredicateObjectList)
			r.push(tsSubjectCollectionBeginning)
		case tok.isPunct("<<"):
			r.push(tsExpectDot)
			r.push(tsMaybePredicateObjectList)
			r.push(tsSubjectReifiedTripleEnd)
			r.pushReifiedTriple()
		default:
			r.error(errors, "TOKEN is not a valid subject or graph name")
		}
	case tsWrappedGraphOrPredicateObjectList:
		if tok.isPunct("{") && r.withGraphName {
			r.curGraph = rule.term.(rdf.GraphName)
			r.push(tsWrappedGraph)
		} else {
			r.curSubject = append(r.curSubject, rule.term)
			r.push(tsExpectDot)
			r.push(tsPredicateObjectList)
		}
		again()
	case tsWrappedGraphBlankNodePropertyListCurrent:
		if tok.isPunct("]") {
			r.stack = append(r.stack, trigState{kind: tsWrappedGraphOrPredicateObjectList, term: rdf.FreshBlankNode()})
		} else {
			r.curSubject = append(r.curSubject, rdf.FreshBlankNode())
			r.push(tsExpectDot)
			r.push(tsSubjectBlankNodePropertyListEnd)
			r.push(tsPredicateObjectList)
			again()
		}
	case tsSubjectBlankNodePropertyListEnd:
		if tok.isPunct("]") {
			r.push(tsSubjectBlankNodePropertyListAfter)
		} else {
			*errors = append(*errors, "blank node property lists should end with a ']'")
			r.push(tsSubjectBlankNodePropertyListAfter)
			again()
		}
	case tsSubjectBlankNodePropertyListAfter:
		if !tok.isPunct(".") && !tok.isPunct("}") {
			r.push(tsPredicateObjectList)
		}
		again()
	case tsSubjectCollectionBeginning:
		if tok.isPunct(")") {
			r.curSubject = append(r.curSubject, rdf.RDFNil)
		} else {
			root := rdf.FreshBlankNode()
			r.curSubject = append(r.curSubject, root, root)
			r.curPredicate = append(r.curPredicate, rdf.RDFFirst)
			r.push(tsSubjectCollectionPossibleEnd)
			r.push(tsObject)
			again()
		}
	case tsSubjectCollectionPossibleEnd:
		old := pop(&r.curSubject)
		if len(r.curObject) > 0 {
			pop(&r.curObject)
		}
		if tok.isPunct(")") {
			if len(r.curPredicate) > 0 {
				pop(&r.curPredicate)
			}
			*results = append(*results, rdf.Quad{Subject: old, Predicate: rdf.RDFRest, Object: rdf.RDFNil, Graph: r.curGraph})
		} else {
			next := rdf.FreshBlankNode()
			*results = append(*results, rdf.Quad{Subject: old, Predicate: rdf.RDFRest, Object: next, Graph: r.curGraph})
			r.curSubject = append(r.curSubject, next)
			r.push(tsObjectCollectionPossibleEnd)
			r.push(tsObject)
			again()
		}
	// [5]  wrappedGraph  ::=  '{' triplesBlock? '}'
	// [6]  triplesBlock  ::=  triples ('.' triplesBlock?)?
	case tsWrappedGraph:
		if tok.isPunct("{") {
			r.push(tsWrappedGraphPossibleEnd)
			r.push(tsTriples)
		} else {
			r.error(errors, "The GRAPH keyword should be followed by a graph name and a value in '{'")
		}
	case tsWrappedGraphPossibleEnd:
		if len(r.curSubject) > 0 {
			pop(&r.curSubject)
		}
		switch {
		case tok.isPunct("}"):
		case tok.isPunct("."):
			r.push(tsWrappedGraphPossibleEnd)
			r.push(tsTriples)
		default:
			*errors = append(*errors, "A '}' or a '.' is expected at the end of a graph block")
			again()
		}
	// [16] triples 	::= 	(subject predicateObjectList) | (blankNodePropertyList predicateObjectList?) | (reifiedTriple predicateObjectList?)
	// [20] 	subject 	::= 	iri | BlankNode | collection
	case tsTriples:
		switch {
		case tok.isPunct("}"):
			again() // Early end
		case tok.isPunct("["):
			r.curSubject = append(r.curSubject, rdf.FreshBlankNode())
			r.push(tsTriplesBlankNodePropertyListCurrent)
		case tok.kind == tokIRIRef:
			r.curSubject = append(r.curSubject, rdf.NewNamedNodeUnchecked(tok.value))
			r.push(tsPredicateObjectList)
		case tok.kind == tokPrefixedName:
			t, err := r.resolve(tok)
			if err != "" {
				r.error(errors, err)
				return
			}
			r.curSubject = append(r.curSubject, t)
			r.push(tsPredicateObjectList)
		case tok.kind == tokBlankNodeLabel:
			r.curSubject = append(r.curSubject, rdf.NewBlankNodeUnchecked(tok.value))
			r.push(tsPredicateObjectList)
		case tok.isPunct("("):
			r.push(tsPredicateObjectList)
			r.push(tsSubjectCollectionBeginning)
		case tok.isPunct("<<"):
			r.push(tsMaybePredicateObjectList)
			r.push(tsSubjectReifiedTripleEnd)
			r.pushReifiedTriple()
		default:
			r.error(errors, "TOKEN is not a valid RDF subject")
		}
	case tsTriplesBlankNodePropertyListCurrent:
		if tok.isPunct("]") {
			r.push(tsPredicateObjectList)
		} else {
			r.push(tsSubjectBlankNodePropertyListEnd)
			r.push(tsPredicateObjectList)
			again()
		}
	// [7]  labelOrSubject  ::=  iri | BlankNode
	case tsGraphName:
		switch {
		case tok.kind == tokIRIRef:
			r.curGraph = rdf.NewNamedNodeUnchecked(tok.value)
		case tok.kind == tokPrefixedName:
			t, err := r.resolve(tok)
			if err != "" {
				r.error(errors, err)
				return
			}
			r.curGraph = t
		case tok.kind == tokBlankNodeLabel:
			r.curGraph = rdf.NewBlankNodeUnchecked(tok.value)
		case tok.isPunct("["):
			r.push(tsGraphNameAnonEnd)
		default:
			r.error(errors, "TOKEN is not a valid graph name")
		}
	case tsGraphNameAnonEnd:
		if tok.isPunct("]") {
			r.curGraph = rdf.FreshBlankNode()
		} else {
			r.error(errors, "Anonymous blank node with a property list are not allowed as graph name")
		}
	// [17] 	predicateObjectList 	::= 	verb objectList (';' (verb objectList)?)*
	case tsMaybePredicateObjectList:
		if !tok.isPunct(".") {
			r.push(tsPredicateObjectList)
		}
		again()
	case tsPredicateObjectList:
		r.push(tsPredicateObjectListEnd)
		r.push(tsObjectsList)
		r.push(tsVerb)
		again()
	case tsPredicateObjectListEnd:
		if len(r.curPredicate) > 0 {
			pop(&r.curPredicate)
		}
		if tok.isPunct(";") {
			r.push(tsPredicateObjectListPossibleContinuation)
		} else {
			again()
		}
	case tsPredicateObjectListPossibleContinuation:
		switch {
		case tok.isPunct(";"):
			r.push(tsPredicateObjectListPossibleContinuation)
		case tok.isPunct(".") || tok.isPunct("}") || tok.isPunct("]") || tok.isPunct("|}"):
			again()
		default:
			r.push(tsPredicateObjectListEnd)
			r.push(tsObjectsList)
			r.push(tsVerb)
			again()
		}
	// [18] 	objectList 	::= 	object annotation (',' object annotation)*
	// [40] 	annotation 	::= 	(reifier | annotationBlock)*
	// [41] 	annotationBlock 	::= 	'{|' predicateObjectList '|}'
	case tsObjectsList:
		r.pushFlag(tsAnnotationBlock, false)
		r.push(tsObject)
		again()
	case tsAnnotationBlock:
		withReifier := rule.flag
		switch {
		case tok.isPunct(","):
			if len(r.curObject) > 0 {
				pop(&r.curObject)
			}
			if withReifier && len(r.curReifier) > 0 {
				pop(&r.curReifier)
			}
			r.pushFlag(tsAnnotationBlock, false)
			r.push(tsObject)
		case tok.isPunct("~"):
			r.pushFlag(tsAnnotationBlock, true)
			r.stack = append(r.stack, trigState{kind: tsReifier, triple: r.curTriple()})
		case tok.isPunct("{|"):
			var reifier rdf.Subject
			if withReifier {
				reifier = last(r.curReifier)
			} else {
				b := rdf.FreshBlankNode()
				r.emitReifies(results, b, r.curTriple())
				reifier = b
			}
			r.curSubject = append(r.curSubject, reifier)
			r.pushFlag(tsAnnotationEnd, withReifier)
			r.push(tsPredicateObjectList)
		default:
			if len(r.curObject) > 0 {
				pop(&r.curObject)
			}
			if withReifier && len(r.curReifier) > 0 {
				pop(&r.curReifier)
			}
			again()
		}
	case tsAnnotationEnd:
		if len(r.curSubject) > 0 {
			pop(&r.curSubject)
		}
		r.pushFlag(tsAnnotationBlock, rule.flag)
		if !tok.isPunct("|}") {
			r.error(errors, "Annotations should end with '|}'")
			again()
		}
	// [19] 	verb 	::= 	predicate | 'a'
	// [21] 	predicate 	::= 	iri
	case tsVerb:
		switch {
		case tok.isKeyword("a"):
			r.curPredicate = append(r.curPredicate, rdf.RDFType)
		case tok.kind == tokIRIRef:
			r.curPredicate = append(r.curPredicate, rdf.NewNamedNodeUnchecked(tok.value))
		case tok.kind == tokPrefixedName:
			t, err := r.resolve(tok)
			if err != "" {
				r.error(errors, err)
				return
			}
			r.curPredicate = append(r.curPredicate, t)
		default:
			r.error(errors, "TOKEN is not a valid predicate")
		}
	// [22] object 	::= 	iri | BlankNode | collection | blankNodePropertyList | literal | tripleTerm | reifiedTriple
	// [23] literal 	::= 	RDFLiteral | NumericLiteral | BooleanLiteral
	// [24] blankNodePropertyList 	::= 	'[' predicateObjectList ']'
	// [25] collection 	::= 	'(' object* ')'
	// [26] NumericLiteral 	::= 	INTEGER | DECIMAL | DOUBLE
	// [27] RDFLiteral 	::= 	String (LANG_DIR | ('^^' iri))?
	// [28] BooleanLiteral 	::= 	'true' | 'false'
	// [29] String 	::= 	STRING_LITERAL_QUOTE | STRING_LITERAL_SINGLE_QUOTE | STRING_LITERAL_LONG_SINGLE_QUOTE | STRING_LITERAL_LONG_QUOTE
	// [30] iri 	::= 	IRIREF | PrefixedName
	// [31] PrefixedName 	::= 	PNAME_LN | PNAME_NS
	// [32] BlankNode 	::= 	BLANK_NODE_LABEL | ANON
	case tsObject:
		if lit, ok := literalObject(tok); ok {
			r.curObject = append(r.curObject, lit)
			r.emitQuad(results)
			return
		}
		switch {
		case tok.kind == tokIRIRef:
			r.curObject = append(r.curObject, rdf.NewNamedNodeUnchecked(tok.value))
			r.emitQuad(results)
		case tok.kind == tokPrefixedName:
			t, err := r.resolve(tok)
			if err != "" {
				r.error(errors, err)
				return
			}
			r.curObject = append(r.curObject, t)
			r.emitQuad(results)
		case tok.kind == tokBlankNodeLabel:
			r.curObject = append(r.curObject, rdf.NewBlankNodeUnchecked(tok.value))
			r.emitQuad(results)
		case tok.isPunct("["):
			r.push(tsObjectBlankNodePropertyListCurrent)
		case tok.isPunct("("):
			r.push(tsObjectCollectionBeginning)
		case tok.kind == tokString || tok.kind == tokLongString:
			r.stack = append(r.stack, trigState{kind: tsLiteralPossibleSuffix, value: tok.value, flag: true})
		case tok.isPunct("<<"):
			r.pushFlag(tsObjectReifiedTripleEnd, true)
			r.pushReifiedTriple()
		case tok.isPunct("<<("):
			r.pushTripleTerm(true)
		default:
			r.error(errors, "TOKEN is not a valid RDF object")
		}
	case tsObjectBlankNodePropertyListCurrent:
		if tok.isPunct("]") {
			r.curObject = append(r.curObject, rdf.FreshBlankNode())
			r.emitQuad(results)
		} else {
			r.curSubject = append(r.curSubject, rdf.FreshBlankNode())
			r.push(tsObjectBlankNodePropertyListEnd)
			r.push(tsPredicateObjectList)
			again()
		}
	case tsObjectBlankNodePropertyListEnd:
		if tok.isPunct("]") {
			r.curObject = append(r.curObject, pop(&r.curSubject))
			r.emitQuad(results)
		} else {
			r.error(errors, "blank node property lists should end with a ']'")
		}
	case tsObjectCollectionBeginning:
		if tok.isPunct(")") {
			r.curObject = append(r.curObject, rdf.RDFNil)
			r.emitQuad(results)
		} else {
			root := rdf.FreshBlankNode()
			r.curObject = append(r.curObject, root)
			r.emitQuad(results)
			r.curSubject = append(r.curSubject, root)
			r.curPredicate = append(r.curPredicate, rdf.RDFFirst)
			r.push(tsObjectCollectionPossibleEnd)
			r.push(tsObject)
			again()
		}
	case tsObjectCollectionPossibleEnd:
		old := pop(&r.curSubject)
		if len(r.curObject) > 0 {
			pop(&r.curObject)
		}
		if tok.isPunct(")") {
			if len(r.curPredicate) > 0 {
				pop(&r.curPredicate)
			}
			*results = append(*results, rdf.Quad{Subject: old, Predicate: rdf.RDFRest, Object: rdf.RDFNil, Graph: r.curGraph})
		} else {
			next := rdf.FreshBlankNode()
			*results = append(*results, rdf.Quad{Subject: old, Predicate: rdf.RDFRest, Object: next, Graph: r.curGraph})
			r.curSubject = append(r.curSubject, next)
			r.push(tsObjectCollectionPossibleEnd)
			r.push(tsObject)
			again()
		}
	case tsLiteralPossibleSuffix:
		switch {
		case tok.kind == tokLangTag:
			r.curObject = append(r.curObject, langLiteral(rule.value, tok))
			if rule.flag {
				r.emitQuad(results)
			}
		case tok.isPunct("^^"):
			r.stack = append(r.stack, trigState{kind: tsLiteralExpectDatatype, value: rule.value, flag: rule.flag})
		default:
			r.curObject = append(r.curObject, rdf.NewSimpleLiteral(rule.value))
			if rule.flag {
				r.emitQuad(results)
			}
			again()
		}
	case tsLiteralExpectDatatype:
		switch tok.kind {
		case tokIRIRef:
			r.datatypeChecks(errors, tok.value)
			r.curObject = append(r.curObject, rdf.NewTypedLiteral(rule.value, rdf.NewNamedNodeUnchecked(tok.value)))
			if rule.flag {
				r.emitQuad(results)
			}
		case tokPrefixedName:
			t, err := r.resolve(tok)
			if err != "" {
				r.error(errors, err)
				return
			}
			r.datatypeChecks(errors, t.IRI())
			r.curObject = append(r.curObject, rdf.NewTypedLiteral(rule.value, t))
			if rule.flag {
				r.emitQuad(results)
			}
		default:
			r.error(errors, "Expecting a datatype IRI after ^^, found TOKEN")
			again()
		}
	// [29] reifiedTriple 	::= 	'<<' rtSubject verb rtObject reifier? '>>'
	case tsSubjectReifiedTripleEnd:
		r.curSubject = append(r.curSubject, pop(&r.curReifier))
		if !tok.isPunct(">>") {
			r.error(errors, "Expecting '>>' to close a reified triple, found TOKEN")
			again()
		}
	case tsObjectReifiedTripleEnd:
		r.curObject = append(r.curObject, pop(&r.curReifier))
		if rule.flag {
			r.emitQuad(results)
		}
		if !tok.isPunct(">>") {
			r.error(errors, "Expecting '>>' to close a reified triple, found TOKEN")
			again()
		}
	case tsTripleTermEnd:
		triple := rdf.Triple{
			Subject:   pop(&r.curSubject),
			Predicate: pop(&r.curPredicate),
			Object:    pop(&r.curObject),
		}
		r.curObject = append(r.curObject, rdf.TripleTerm{Triple: triple})
		if rule.flag {
			r.emitQuad(results)
		}
		if !tok.isPunct(")>>") {
			r.error(errors, "Expecting ')>>' to close a triple term, found TOKEN")
			again()
		}
	case tsEndOfReifiedTripleBeforeReifier:
		triple := rdf.Triple{
			Subject:   pop(&r.curSubject),
			Predicate: pop(&r.curPredicate),
			Object:    pop(&r.curObject),
		}
		if tok.isPunct("~") {
			r.stack = append(r.stack, trigState{kind: tsReifier, triple: triple})
		} else {
			reifier := rdf.FreshBlankNode()
			r.emitReifies(results, reifier, triple)
			r.curReifier = append(r.curReifier, reifier)
			again()
		}
	case tsReifier:
		switch tok.kind {
		case tokIRIRef:
			reifier := rdf.NewNamedNodeUnchecked(tok.value)
			r.emitReifies(results, reifier, rule.triple)
			r.curReifier = append(r.curReifier, reifier)
		case tokPrefixedName:
			reifier, err := r.resolve(tok)
			if err != "" {
				b := rdf.FreshBlankNode()
				r.emitReifies(results, b, rule.triple)
				r.curReifier = append(r.curReifier, b)
				r.error(errors, err)
				return
			}
			r.emitReifies(results, reifier, rule.triple)
			r.curReifier = append(r.curReifier, reifier)
		case tokBlankNodeLabel:
			reifier := rdf.NewBlankNodeUnchecked(tok.value)
			r.emitReifies(results, reifier, rule.triple)
			r.curReifier = append(r.curReifier, reifier)
		default:
			reifier := rdf.FreshBlankNode()
			r.emitReifies(results, reifier, rule.triple)
			r.curReifier = append(r.curReifier, reifier)
			again()
		}
	// [30] 	rtSubject 	::= 	iri | BlankNode | reifiedTriple
	// [33] 	ttSubject 	::= 	iri | BlankNode
	case tsReifiedTripleSubject:
		switch {
		case tok.isPunct("["):
			r.curSubject = append(r.curSubject, rdf.FreshBlankNode())
			r.push(tsQuotedAnonEnd)
		case tok.kind == tokIRIRef:
			r.curSubject = append(r.curSubject, rdf.NewNamedNodeUnchecked(tok.value))
		case tok.kind == tokPrefixedName:
			t, err := r.resolve(tok)
			if err != "" {
				r.error(errors, err)
				return
			}
			r.curSubject = append(r.curSubject, t)
		case tok.kind == tokBlankNodeLabel:
			r.curSubject = append(r.curSubject, rdf.NewBlankNodeUnchecked(tok.value))
		case tok.isPunct("<<") && rule.flag:
			r.push(tsSubjectReifiedTripleEnd)
			r.pushReifiedTriple()
		default:
			r.error(errors, "TOKEN is not a valid RDF quoted triple subject: TOKEN")
		}
	// [31] 	rtObject 	::= 	iri | BlankNode | literal | tripleTerm | reifiedTriple
	// [34] 	ttObject 	::= 	iri | BlankNode | literal | tripleTerm
	case tsReifiedTripleObject:
		if lit, ok := literalObject(tok); ok {
			r.curObject = append(r.curObject, lit)
			return
		}
		switch {
		case tok.isPunct("["):
			r.curObject = append(r.curObject, rdf.FreshBlankNode())
			r.push(tsQuotedAnonEnd)
		case tok.kind == tokIRIRef:
			r.curObject = append(r.curObject, rdf.NewNamedNodeUnchecked(tok.value))
		case tok.kind == tokPrefixedName:
			t, err := r.resolve(tok)
			if err != "" {
				r.error(errors, err)
				return
			}
			r.curObject = append(r.curObject, t)
		case tok.kind == tokBlankNodeLabel:
			r.curObject = append(r.curObject, rdf.NewBlankNodeUnchecked(tok.value))
		case tok.kind == tokString:
			r.stack = append(r.stack, trigState{kind: tsLiteralPossibleSuffix, value: tok.value, flag: false})
		case tok.isPunct("<<("):
			r.pushTripleTerm(false)
		case tok.isPunct("<<") && rule.flag:
			r.pushFlag(tsObjectReifiedTripleEnd, false)
			r.pushReifiedTriple()
		default:
			r.error(errors, "TOKEN is not a valid RDF quoted triple object")
		}
	case tsQuotedAnonEnd:
		if !tok.isPunct("]") {
			r.error(errors, "Anonymous blank node with a property list are not allowed in quoted triples")
		}
	}
}

func (r *trigRecognizer) recognizeEnd(results *[]rdf.Quad, errors *[]string) {
	switch {
	case len(r.stack) == 0 || len(r.stack) == 1 && r.stack[0].kind == tsTriGDoc:
	case last(r.stack).kind == tsLiteralPossibleSuffix && last(r.stack).flag:
		r.curObject = append(r.curObject, rdf.NewSimpleLiteral(last(r.stack).value))
		r.emitQuad(results)
		*errors = append(*errors, "Triples should be followed by a dot")
	default:
		*errors = append(*errors, "Unexpected end") // TODO upstream
	}
}
