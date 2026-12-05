package ttl

import (
	"github.com/stigsb/gordf/rdf"
)

// Port of oxttl's line_formats.rs: the shared recognizer of N-Triples and
// N-Quads.

type nquadsStateKind uint8

const (
	nqExpectSubject nquadsStateKind = iota
	nqExpectPredicate
	nqExpectedObject
	nqExpectPossibleGraphOrEndOfQuotedTriple
	nqExpectDot
	nqExpectLiteralAnnotationOrGraphNameOrDot
	nqExpectLiteralDatatype
	nqExpectLineJump
	nqRecoverToLineJump
	nqAfterQuotedTriple
)

type nquadsState struct {
	kind  nquadsStateKind
	value string // literal value
}

type nquadsRecognizer struct {
	stack      []nquadsState
	subjects   []rdf.Subject
	predicates []rdf.NamedNode
	objects    []rdf.Term
	lenient    bool
	// context
	withGraphName bool
	options       lexerOptions
}

func newNQuadsParser(data []byte, isEnding, withGraphName, lenient bool) parser {
	return parser{
		lexer: newLexer(n3Lexer{mode: modeNTriples, lenient: lenient}, data, isEnding, []byte("#")),
		rules: &nquadsRecognizer{
			stack:         []nquadsState{{kind: nqExpectSubject}},
			lenient:       lenient,
			withGraphName: withGraphName,
		},
	}
}

func (r *nquadsRecognizer) lexerOptions() *lexerOptions { return &r.options }

func (r *nquadsRecognizer) errorRecoveryState() {
	r.stack = append(r.stack[:0], nquadsState{kind: nqRecoverToLineJump})
	r.subjects = r.subjects[:0]
	r.predicates = r.predicates[:0]
	r.objects = r.objects[:0]
}

func (r *nquadsRecognizer) push(k nquadsStateKind) {
	r.stack = append(r.stack, nquadsState{kind: k})
}

func (r *nquadsRecognizer) error(tok token, lineJump bool, results *[]rdf.Quad, errors *[]string, msg string) {
	*errors = append(*errors, msg)
	r.errorRecoveryState()
	if lineJump {
		r.recognizeNext(tok, lineJump, results, errors) // We immediately recover
	}
}

func (r *nquadsRecognizer) recognizeNext(tok token, lineJump bool, results *[]rdf.Quad, errors *[]string) {
	state := nquadsState{kind: nqExpectSubject}
	if n := len(r.stack); n > 0 {
		state = r.stack[n-1]
		r.stack = r.stack[:n-1]
	}
	switch state.kind {
	case nqExpectSubject:
		if lineJump {
			if len(r.stack) > 0 {
				r.error(tok, lineJump, results, errors, "line jumps are not allowed inside of quoted triples")
			}
			return
		}
		switch tok.kind {
		case tokIRIRef:
			r.subjects = append(r.subjects, rdf.NewNamedNodeUnchecked(tok.value))
			r.push(nqExpectPredicate)
		case tokBlankNodeLabel:
			r.subjects = append(r.subjects, rdf.NewBlankNodeUnchecked(tok.value))
			r.push(nqExpectPredicate)
		default:
			r.error(tok, lineJump, results, errors, "The subject of a triple must be an IRI or a blank node")
		}
	case nqExpectPredicate:
		if lineJump {
			r.error(tok, lineJump, results, errors, "line jumps are not allowed in the middle of triples")
			return
		}
		if tok.kind == tokIRIRef {
			r.predicates = append(r.predicates, rdf.NewNamedNodeUnchecked(tok.value))
			r.push(nqExpectedObject)
		} else {
			r.error(tok, lineJump, results, errors, "The predicate of a triple must be an IRI")
		}
	case nqExpectedObject:
		if lineJump {
			r.error(tok, lineJump, results, errors, "line jumps are not allowed in the middle of triples")
			return
		}
		switch {
		case tok.kind == tokIRIRef:
			r.objects = append(r.objects, rdf.NewNamedNodeUnchecked(tok.value))
			r.push(nqExpectPossibleGraphOrEndOfQuotedTriple)
		case tok.kind == tokBlankNodeLabel:
			r.objects = append(r.objects, rdf.NewBlankNodeUnchecked(tok.value))
			r.push(nqExpectPossibleGraphOrEndOfQuotedTriple)
		case tok.kind == tokString:
			r.stack = append(r.stack, nquadsState{kind: nqExpectLiteralAnnotationOrGraphNameOrDot, value: tok.value})
		case tok.isPunct("<<("):
			r.push(nqAfterQuotedTriple)
			r.push(nqExpectSubject)
		default:
			r.error(tok, lineJump, results, errors, "The object of a triple must be an IRI, a blank node or a literal")
		}
	case nqExpectLiteralAnnotationOrGraphNameOrDot:
		switch {
		case !lineJump && tok.kind == tokLangTag:
			r.objects = append(r.objects, langLiteral(state.value, tok))
			r.push(nqExpectPossibleGraphOrEndOfQuotedTriple)
		case !lineJump && tok.isPunct("^^"):
			r.stack = append(r.stack, nquadsState{kind: nqExpectLiteralDatatype, value: state.value})
		default:
			r.objects = append(r.objects, rdf.NewSimpleLiteral(state.value))
			r.push(nqExpectPossibleGraphOrEndOfQuotedTriple)
			r.recognizeNext(tok, lineJump, results, errors)
		}
	case nqExpectLiteralDatatype:
		if lineJump {
			r.error(tok, lineJump, results, errors, "line jumps are not allowed in the middle of triples")
			return
		}
		if tok.kind == tokIRIRef {
			if !r.lenient && tok.value == rdf.RDFLangString.IRI() {
				*errors = append(*errors, "The datatype of a literal without a language tag must not be rdf:langString")
			}
			if !r.lenient && tok.value == rdf.RDFDirLangString.IRI() {
				*errors = append(*errors, "The datatype of a literal without a base direction must not be rdf:dirLangString")
			}
			r.objects = append(r.objects, rdf.NewTypedLiteral(state.value, rdf.NewNamedNodeUnchecked(tok.value)))
			r.push(nqExpectPossibleGraphOrEndOfQuotedTriple)
		} else {
			r.error(tok, lineJump, results, errors, "A literal datatype must be an IRI")
		}
	case nqExpectPossibleGraphOrEndOfQuotedTriple:
		switch {
		case len(r.stack) == 0:
			switch {
			case !lineJump && tok.kind == tokIRIRef && r.withGraphName:
				r.emitQuad(results, rdf.NewNamedNodeUnchecked(tok.value))
				r.push(nqExpectDot)
			case !lineJump && tok.kind == tokBlankNodeLabel && r.withGraphName:
				r.emitQuad(results, rdf.NewBlankNodeUnchecked(tok.value))
				r.push(nqExpectDot)
			default:
				r.emitQuad(results, rdf.DefaultGraph{})
				r.push(nqExpectDot)
				r.recognizeNext(tok, lineJump, results, errors)
			}
		case !lineJump && tok.isPunct(")>>"):
		default:
			r.error(tok, lineJump, results, errors, "Expecting the end of a quoted triple ')>>'")
		}
	case nqExpectDot:
		if lineJump {
			r.error(tok, lineJump, results, errors, "Quads must be followed by a dot")
			r.recognizeNext(tok, true, results, errors)
			return
		}
		if tok.isPunct(".") {
			r.push(nqExpectLineJump)
		} else {
			*errors = append(*errors, "Quads must be followed by a dot")
			r.recognizeNext(tok, false, results, errors)
		}
	case nqExpectLineJump:
		if lineJump {
			return
		}
		*errors = append(*errors, "Only a single triple or quad can be written in a line, found "+tok.debugString())
		r.recognizeNext(tok, false, results, errors)
	case nqAfterQuotedTriple:
		n := len(r.objects) - 1
		triple := rdf.Triple{
			Subject:   pop(&r.subjects),
			Predicate: pop(&r.predicates),
			Object:    r.objects[n],
		}
		r.objects[n] = rdf.TripleTerm{Triple: triple}
		r.push(nqExpectPossibleGraphOrEndOfQuotedTriple)
		r.recognizeNext(tok, lineJump, results, errors)
	case nqRecoverToLineJump:
		if !lineJump {
			r.push(nqRecoverToLineJump)
		}
	}
}

func (r *nquadsRecognizer) recognizeEnd(results *[]rdf.Quad, errors *[]string) {
	if len(r.stack) > 1 {
		*errors = append(*errors, "Unexpected end")
		return
	}
	if len(r.stack) == 0 {
		return
	}
	switch s := r.stack[0]; s.kind {
	case nqExpectSubject, nqExpectLineJump:
	case nqExpectDot:
		*errors = append(*errors, "Triples must be followed by a dot")
	case nqExpectPossibleGraphOrEndOfQuotedTriple:
		r.emitQuad(results, rdf.DefaultGraph{})
		*errors = append(*errors, "Triples must be followed by a dot")
	case nqExpectLiteralAnnotationOrGraphNameOrDot:
		r.objects = append(r.objects, rdf.NewSimpleLiteral(s.value))
		r.emitQuad(results, rdf.DefaultGraph{})
		*errors = append(*errors, "Triples must be followed by a dot")
	default:
		*errors = append(*errors, "Unexpected end")
	}
}

func (r *nquadsRecognizer) emitQuad(results *[]rdf.Quad, graph rdf.GraphName) {
	*results = append(*results, rdf.Quad{
		Subject:   pop(&r.subjects),
		Predicate: pop(&r.predicates),
		Object:    pop(&r.objects),
		Graph:     graph,
	})
}

func pop[T any](s *[]T) T {
	n := len(*s) - 1
	v := (*s)[n]
	var zero T
	(*s)[n] = zero
	*s = (*s)[:n]
	return v
}

func last[T any](s []T) T { return s[len(s)-1] }

// langLiteral builds a (directional) language-tagged string from a lang
// tag token, lower-casing the tag as upstream.
func langLiteral(value string, tok token) rdf.Literal {
	language := asciiLower(tok.value)
	if tok.direction != rdf.NoDirection {
		return rdf.NewDirectionalLanguageTaggedLiteralUnchecked(value, language, tok.direction)
	}
	return rdf.NewLanguageTaggedLiteralUnchecked(value, language)
}

func asciiLower(s string) string {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 'A' && c <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				if b[j] >= 'A' && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
			}
			return string(b)
		}
	}
	return s
}
