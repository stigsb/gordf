package sparql

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	iri "github.com/stigsb/goiri"
	"github.com/stigsb/gordf/langtag"
	"github.com/stigsb/gordf/rdf"
)

// Port of spargebra's parser.rs (queries only).
//
// spargebra's grammar is a rust-peg PEG. This parser mirrors it rule by
// rule: every rule is a method that returns ok=false and leaves p.pos where
// it started when it does not match, choices are ordered and commit to the
// first alternative that matches, repetitions are greedy, and the side
// effects on the parser state (prefixes, blank node scopes, the aggregate
// stack) happen at the same points as in the PEG, including in
// alternatives that are later abandoned. A rust-peg action that returns
// Err makes its alternative fail like any other mismatch; that is mirrored
// with p.reject.

// Parser parses SPARQL queries. The zero value is ready to use. Port of
// spargebra's SparqlParser.
type Parser struct {
	base     *iri.IRI
	prefixes map[string]string
}

// NewParser returns a parser without base IRI or prefixes.
func NewParser() *Parser { return &Parser{} }

// WithBaseIRI returns a copy of the parser that resolves relative IRIs
// against base.
func (p *Parser) WithBaseIRI(base string) (*Parser, error) {
	b, err := iri.Parse(base)
	if err != nil {
		return nil, fmt.Errorf("Invalid SPARQL base IRI provided: %w", err)
	}
	c := p.clone()
	c.base = &b
	return c, nil
}

// WithPrefix returns a copy of the parser with a default prefix
// declaration.
func (p *Parser) WithPrefix(name, prefixIRI string) (*Parser, error) {
	i, err := iri.Parse(prefixIRI)
	if err != nil {
		return nil, err
	}
	c := p.clone()
	c.prefixes[name] = i.String()
	return c, nil
}

func (p *Parser) clone() *Parser {
	c := &Parser{base: p.base, prefixes: make(map[string]string, len(p.prefixes))}
	for k, v := range p.prefixes {
		c.prefixes[k] = v
	}
	return c
}

// ParseQuery parses a query with the parser's options.
func (p *Parser) ParseQuery(query string) (*Query, error) {
	st := &parser{
		in:            query,
		base:          p.base,
		prefixes:      make(map[string]string, len(p.prefixes)),
		usedBnodes:    map[string]struct{}{},
		currentBnodes: map[string]struct{}{},
	}
	for k, v := range p.prefixes {
		st.prefixes[k] = v
	}
	if !utf8.ValidString(query) {
		// divergence: spargebra takes a Rust &str, which is always UTF-8.
		return nil, &SyntaxError{Msg: "the query is not valid UTF-8"}
	}
	q, ok := st.queryUnit()
	if !ok {
		return nil, st.syntaxError()
	}
	return q, nil
}

// ParseQuery parses a query without base IRI or default prefixes.
func ParseQuery(query string) (*Query, error) { return NewParser().ParseQuery(query) }

// SyntaxError is a SPARQL parse error. Offset is in bytes; Line and Column
// count from 1, Column in characters.
//
// divergence: the message is not the same as spargebra's.
type SyntaxError struct {
	Offset, Line, Column int
	Msg                  string
}

func (e *SyntaxError) Error() string {
	if e.Line == 0 {
		return e.Msg
	}
	return fmt.Sprintf("error at %d:%d: %s", e.Line, e.Column, e.Msg)
}

type parser struct {
	in  string
	pos int

	// The furthest position a rule failed at, and what was expected
	// there, for the error message.
	errPos  int
	errWhat []string

	base          *iri.IRI
	prefixes      map[string]string
	usedBnodes    map[string]struct{}
	currentBnodes map[string]struct{}
	aggregates    [][]GroupAggregate
}

func (p *parser) syntaxError() *SyntaxError {
	line, col := 1, 1
	for _, c := range p.in[:p.errPos] {
		if c == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	msg := "unexpected end of input"
	if p.errPos < len(p.in) {
		r, _ := utf8.DecodeRuneInString(p.in[p.errPos:])
		msg = fmt.Sprintf("unexpected %q", r)
	}
	if len(p.errWhat) > 0 {
		msg += ", expected " + strings.Join(p.errWhat, " or ")
	}
	return &SyntaxError{Offset: p.errPos, Line: line, Column: col, Msg: msg}
}

// expect records that what was expected at the current position.
func (p *parser) expect(what string) {
	switch {
	case p.pos > p.errPos:
		p.errPos = p.pos
		p.errWhat = append(p.errWhat[:0], what)
	case p.pos == p.errPos && len(p.errWhat) < 8 && !slices.Contains(p.errWhat, what):
		p.errWhat = append(p.errWhat, what)
	}
}

// reject records a failed rust-peg `{? Err(msg) }` action at the current
// position. The caller then fails its alternative.
func (p *parser) reject(msg string) { p.expect(msg) }

// Terminals.

func (p *parser) lit(s string) bool {
	if strings.HasPrefix(p.in[p.pos:], s) {
		p.pos += len(s)
		return true
	}
	p.expect(strconv.Quote(s))
	return false
}

func (p *parser) at(s string) bool { return strings.HasPrefix(p.in[p.pos:], s) }

// kw is the grammar's i(literal) rule: as many characters as the literal,
// compared ignoring ASCII case. There is no word-boundary check.
func (p *parser) kw(s string) bool {
	if len(p.in)-p.pos >= len(s) {
		t := p.in[p.pos : p.pos+len(s)]
		ok := true
		for i := 0; i < len(s); i++ {
			a, b := t[i], s[i]
			if a >= 'A' && a <= 'Z' {
				a += 'a' - 'A'
			}
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if a != b {
				ok = false
				break
			}
		}
		if ok {
			p.pos += len(s)
			return true
		}
	}
	p.expect(s)
	return false
}

func (p *parser) rune() (rune, int) {
	if p.pos >= len(p.in) {
		return -1, 0
	}
	c := p.in[p.pos]
	if c < utf8.RuneSelf {
		return rune(c), 1
	}
	return utf8.DecodeRuneInString(p.in[p.pos:])
}

func (p *parser) runeAt(i int) (rune, int) {
	if i >= len(p.in) {
		return -1, 0
	}
	c := p.in[i]
	if c < utf8.RuneSelf {
		return rune(c), 1
	}
	return utf8.DecodeRuneInString(p.in[i:])
}

// ws is the grammar's `_` rule: spaces and comments.
func (p *parser) ws() {
	for p.pos < len(p.in) {
		switch p.in[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		case '#':
			p.pos++
			for p.pos < len(p.in) && p.in[p.pos] != '\r' && p.in[p.pos] != '\n' {
				p.pos++
			}
		default:
			return
		}
	}
}

// wsOnly is WS()*: spaces without comments.
func (p *parser) wsOnly() {
	for p.pos < len(p.in) {
		switch p.in[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

// Generated names.

// newVariable is spargebra's variable(): a random u128 in lower case hex.
func newVariable() rdf.Variable {
	hi, lo := rand.Uint64(), rand.Uint64()
	var s string
	if hi == 0 {
		s = strconv.FormatUint(lo, 16)
	} else {
		l := strconv.FormatUint(lo, 16)
		s = strconv.FormatUint(hi, 16) + strings.Repeat("0", 16-len(l)) + l
	}
	return rdf.NewVariableUnchecked(s)
}

func newBlankNode() TermPattern { return rdf.FreshBlankNode() }

// Query rules.

func (p *parser) queryUnit() (*Query, bool) {
	p.ws()
	p.prologue()
	p.ws()
	q, ok := p.selectQuery()
	if !ok {
		q, ok = p.constructQuery()
	}
	if !ok {
		q, ok = p.describeQuery()
	}
	if !ok {
		q, ok = p.askQuery()
	}
	if !ok {
		return nil, false
	}
	p.ws()
	if p.pos != len(p.in) {
		p.expect("end of input")
		return nil, false
	}
	return q, true
}

func (p *parser) baseIRIString() string {
	if p.base == nil {
		return ""
	}
	return p.base.String()
}

func (p *parser) prologue() {
	for {
		if p.baseDecl() || p.prefixDecl() || p.versionDecl() {
			p.ws()
			continue
		}
		return
	}
}

func (p *parser) baseDecl() bool {
	start := p.pos
	if !p.kw("BASE") {
		return false
	}
	p.ws()
	i, ok := p.iriRef()
	if !ok {
		p.pos = start
		return false
	}
	p.base = &i
	return true
}

func (p *parser) prefixDecl() bool {
	start := p.pos
	if !p.kw("PREFIX") {
		return false
	}
	p.ws()
	ns, ok := p.pnameNS()
	if !ok {
		p.pos = start
		return false
	}
	p.ws()
	i, ok := p.iriRef()
	if !ok {
		p.pos = start
		return false
	}
	p.prefixes[ns] = i.String()
	return true
}

func (p *parser) versionDecl() bool {
	start := p.pos
	if !p.kw("VERSION") {
		return false
	}
	p.ws()
	if _, ok := p.stringLiteralShort('\''); ok {
		return true
	}
	if _, ok := p.stringLiteralShort('"'); ok {
		return true
	}
	p.pos = start
	return false
}

// solution modifiers shared by the query forms.
type modifiers struct {
	group    *groupSpec
	having   Expression
	order    []OrderExpression
	hasOrder bool
	limit    *offsetLimit
	values   GraphPattern
}

type groupSpec struct {
	vars  []rdf.Variable
	binds []bind
}

type bind struct {
	expr Expression
	v    rdf.Variable
}

type offsetLimit struct {
	start     uint64
	length    uint64
	hasLength bool
}

// solutionModifiers parses
// `GroupClause()? _ HavingClause()? _ OrderClause()? _ LimitOffsetClauses()? _ ValuesClause()`.
func (p *parser) solutionModifiers() modifiers {
	var m modifiers
	if g, ok := p.groupClause(); ok {
		m.group = &g
	}
	p.ws()
	if h, ok := p.havingClause(); ok {
		m.having = h
	}
	p.ws()
	if o, ok := p.orderClause(); ok {
		m.order, m.hasOrder = o, true
	}
	p.ws()
	if l, ok := p.limitOffsetClauses(); ok {
		m.limit = &l
	}
	p.ws()
	m.values = p.valuesClause()
	return m
}

func (p *parser) selectQuery() (*Query, bool) {
	start := p.pos
	s, ok := p.selectClause()
	if !ok {
		return nil, false
	}
	p.ws()
	d := p.datasetClauses()
	p.ws()
	w, ok := p.whereClause()
	if !ok {
		p.pos = start
		return nil, false
	}
	p.ws()
	m := p.solutionModifiers()
	pattern, err := p.buildSelect(s, w, m)
	if err != nil {
		p.reject(err.Error())
		p.pos = start
		return nil, false
	}
	return &Query{Form: SelectForm, Dataset: d, Pattern: pattern, BaseIRI: p.baseIRIString()}, true
}

func (p *parser) subSelect() (GraphPattern, bool) {
	start := p.pos
	s, ok := p.selectClause()
	if !ok {
		return nil, false
	}
	p.ws()
	w, ok := p.whereClause()
	if !ok {
		p.pos = start
		return nil, false
	}
	p.ws()
	m := p.solutionModifiers()
	pattern, err := p.buildSelect(s, w, m)
	if err != nil {
		p.reject(err.Error())
		p.pos = start
		return nil, false
	}
	return pattern, true
}

type selectionOption uint8

const (
	selectDefault selectionOption = iota
	selectDistinct
	selectReduced
)

type selection struct {
	option  selectionOption
	star    bool
	members []selectionMember
}

type selectionMember struct {
	v    rdf.Variable
	expr Expression // nil for a plain variable
}

func (p *parser) selectClause() (selection, bool) {
	start := p.pos
	if !p.kw("SELECT") {
		return selection{}, false
	}
	p.ws()
	// Selection_init
	p.aggregates = append(p.aggregates, nil)
	var s selection
	switch {
	case p.kw("DISTINCT"):
		s.option = selectDistinct
	case p.kw("REDUCED"):
		s.option = selectReduced
	}
	p.ws()
	if p.lit("*") {
		s.star = true
		return s, true
	}
	for {
		m, ok := p.selectClauseMember()
		if !ok {
			break
		}
		s.members = append(s.members, m)
	}
	if len(s.members) == 0 {
		p.pos = start
		return selection{}, false
	}
	return s, true
}

func (p *parser) selectClauseMember() (selectionMember, bool) {
	start := p.pos
	if v, ok := p.variable(); ok {
		p.ws()
		return selectionMember{v: v}, true
	}
	if !p.lit("(") {
		return selectionMember{}, false
	}
	p.ws()
	e, ok := p.expression()
	if !ok {
		p.pos = start
		return selectionMember{}, false
	}
	p.ws()
	if !p.kw("AS") {
		p.pos = start
		return selectionMember{}, false
	}
	p.ws()
	v, ok := p.variable()
	if !ok {
		p.pos = start
		return selectionMember{}, false
	}
	p.ws()
	if !p.lit(")") {
		p.pos = start
		return selectionMember{}, false
	}
	p.ws()
	return selectionMember{v: v, expr: e}, true
}

func (p *parser) constructQuery() (*Query, bool) {
	start := p.pos
	if !p.kw("CONSTRUCT") {
		return nil, false
	}
	p.ws()
	if c, ok := p.constructTemplate(); ok {
		// ConstructQuery_clear
		clear(p.currentBnodes)
		p.ws()
		d := p.datasetClauses()
		p.ws()
		if w, ok := p.whereClause(); ok {
			p.ws()
			m := p.solutionModifiers()
			pattern, err := p.buildSelect(selection{star: true}, w, m)
			if err == nil {
				return &Query{Form: ConstructForm, Template: c, Dataset: d, Pattern: pattern, BaseIRI: p.baseIRIString()}, true
			}
			p.reject(err.Error())
		}
	}
	p.pos = start
	if !p.kw("CONSTRUCT") {
		return nil, false
	}
	p.ws()
	d := p.datasetClauses()
	p.ws()
	if !p.kw("WHERE") {
		p.pos = start
		return nil, false
	}
	p.ws()
	if !p.lit("{") {
		p.pos = start
		return nil, false
	}
	p.ws()
	c, _ := p.triplesTemplate()
	p.ws()
	if !p.lit("}") {
		p.pos = start
		return nil, false
	}
	p.ws()
	m := p.solutionModifiers()
	pattern, err := p.buildSelect(selection{star: true}, BGP{Patterns: c}, m)
	if err != nil {
		p.reject(err.Error())
		p.pos = start
		return nil, false
	}
	return &Query{Form: ConstructForm, Template: slices.Clone(c), Dataset: d, Pattern: pattern, BaseIRI: p.baseIRIString()}, true
}

func (p *parser) describeQuery() (*Query, bool) {
	start := p.pos
	if !p.kw("DESCRIBE") {
		return nil, false
	}
	p.ws()
	if p.lit("*") {
		p.ws()
		d := p.datasetClauses()
		p.ws()
		w, ok := p.whereClause()
		if !ok {
			w = BGP{}
		}
		p.ws()
		m := p.solutionModifiers()
		pattern, err := p.buildSelect(selection{star: true}, w, m)
		if err == nil {
			return &Query{Form: DescribeForm, Dataset: d, Pattern: pattern, BaseIRI: p.baseIRIString()}, true
		}
		p.reject(err.Error())
	}
	p.pos = start
	if !p.kw("DESCRIBE") {
		return nil, false
	}
	p.ws()
	var items []NamedNodePattern
	for {
		i, ok := p.varOrIri()
		if !ok {
			break
		}
		p.ws()
		items = append(items, i)
	}
	if len(items) == 0 {
		p.pos = start
		return nil, false
	}
	p.ws()
	d := p.datasetClauses()
	p.ws()
	w, ok := p.whereClause()
	if !ok {
		w = BGP{}
	}
	p.ws()
	m := p.solutionModifiers()
	s := selection{}
	for _, i := range items {
		switch i := i.(type) {
		case rdf.NamedNode:
			s.members = append(s.members, selectionMember{v: newVariable(), expr: NamedNodeExpr{i}})
		case rdf.Variable:
			s.members = append(s.members, selectionMember{v: i})
		}
	}
	pattern, err := p.buildSelect(s, w, m)
	if err != nil {
		p.reject(err.Error())
		p.pos = start
		return nil, false
	}
	return &Query{Form: DescribeForm, Dataset: d, Pattern: pattern, BaseIRI: p.baseIRIString()}, true
}

func (p *parser) askQuery() (*Query, bool) {
	start := p.pos
	if !p.kw("ASK") {
		return nil, false
	}
	p.ws()
	d := p.datasetClauses()
	p.ws()
	w, ok := p.whereClause()
	if !ok {
		p.pos = start
		return nil, false
	}
	p.ws()
	m := p.solutionModifiers()
	pattern, err := p.buildSelect(selection{star: true}, w, m)
	if err != nil {
		p.reject(err.Error())
		p.pos = start
		return nil, false
	}
	return &Query{Form: AskForm, Dataset: d, Pattern: pattern, BaseIRI: p.baseIRIString()}, true
}

// datasetClauses is `DatasetClause() ** (_)`.
func (p *parser) datasetClauses() *QueryDataset {
	var d *QueryDataset
	add := func(g rdf.NamedNode, named bool) {
		if d == nil {
			d = &QueryDataset{Named: []rdf.NamedNode{}}
		}
		if named {
			d.Named = append(d.Named, g)
		} else {
			d.Default = append(d.Default, g)
		}
	}
	g, named, ok := p.datasetClause()
	if !ok {
		return nil
	}
	add(g, named)
	for {
		save := p.pos
		p.ws()
		g, named, ok := p.datasetClause()
		if !ok {
			p.pos = save
			return d
		}
		add(g, named)
	}
}

func (p *parser) datasetClause() (rdf.NamedNode, bool, bool) {
	start := p.pos
	if !p.kw("FROM") {
		return rdf.NamedNode{}, false, false
	}
	p.ws()
	if g, ok := p.iri(); ok {
		return g, false, true
	}
	if p.kw("NAMED") {
		p.ws()
		if g, ok := p.iri(); ok {
			return g, true, true
		}
	}
	p.pos = start
	return rdf.NamedNode{}, false, false
}

func (p *parser) whereClause() (GraphPattern, bool) {
	start := p.pos
	p.kw("WHERE")
	p.ws()
	g, ok := p.groupGraphPattern()
	if !ok {
		p.pos = start
		return nil, false
	}
	return g, true
}

func (p *parser) groupClause() (groupSpec, bool) {
	start := p.pos
	if !p.kw("GROUP") {
		return groupSpec{}, false
	}
	p.ws()
	if !p.kw("BY") {
		p.pos = start
		return groupSpec{}, false
	}
	p.ws()
	var g groupSpec
	n := 0
	for {
		e, v, ok := p.groupCondition()
		if !ok {
			break
		}
		p.ws()
		n++
		if ve, isVar := e.(VariableExpr); isVar {
			g.vars = append(g.vars, ve.Var)
		} else {
			if v == nil {
				nv := newVariable()
				v = &nv
			}
			g.binds = append(g.binds, bind{expr: e, v: *v})
			g.vars = append(g.vars, *v)
		}
	}
	if n == 0 {
		p.pos = start
		return groupSpec{}, false
	}
	return g, true
}

func (p *parser) groupCondition() (Expression, *rdf.Variable, bool) {
	if e, ok := p.builtInCall(); ok {
		return e, nil, true
	}
	if e, ok := p.functionCall(); ok {
		return e, nil, true
	}
	start := p.pos
	if p.lit("(") {
		p.ws()
		if e, ok := p.expression(); ok {
			p.ws()
			var v *rdf.Variable
			save := p.pos
			if p.kw("AS") {
				p.ws()
				if vv, ok := p.variable(); ok {
					p.ws()
					v = &vv
				} else {
					p.pos = save
				}
			}
			if p.lit(")") {
				return e, v, true
			}
		}
		p.pos = start
	}
	if v, ok := p.variable(); ok {
		return VariableExpr{v}, nil, true
	}
	return nil, nil, false
}

func (p *parser) havingClause() (Expression, bool) {
	start := p.pos
	if !p.kw("HAVING") {
		return nil, false
	}
	p.ws()
	var e Expression
	for {
		c, ok := p.constraint()
		if !ok {
			break
		}
		p.ws()
		if e == nil {
			e = c
		} else {
			e = AndExpr{e, c}
		}
	}
	if e == nil {
		p.pos = start
		return nil, false
	}
	return e, true
}

func (p *parser) orderClause() ([]OrderExpression, bool) {
	start := p.pos
	if !p.kw("ORDER") {
		return nil, false
	}
	p.ws()
	if !p.kw("BY") {
		p.pos = start
		return nil, false
	}
	p.ws()
	var out []OrderExpression
	for {
		c, ok := p.orderCondition()
		if !ok {
			break
		}
		p.ws()
		out = append(out, c)
	}
	if len(out) == 0 {
		p.pos = start
		return nil, false
	}
	return out, true
}

func (p *parser) orderCondition() (OrderExpression, bool) {
	start := p.pos
	if p.kw("ASC") {
		p.ws()
		if e, ok := p.brackettedExpression(); ok {
			return OrderExpression{Expr: e}, true
		}
		p.pos = start
	}
	if p.kw("DESC") {
		p.ws()
		if e, ok := p.brackettedExpression(); ok {
			return OrderExpression{Expr: e, Desc: true}, true
		}
		p.pos = start
	}
	if e, ok := p.constraint(); ok {
		return OrderExpression{Expr: e}, true
	}
	if v, ok := p.variable(); ok {
		return OrderExpression{Expr: VariableExpr{v}}, true
	}
	return OrderExpression{}, false
}

func (p *parser) limitOffsetClauses() (offsetLimit, bool) {
	if l, ok := p.integerClause("LIMIT", "The query limit should be a non negative integer"); ok {
		p.ws()
		o, _ := p.integerClause("OFFSET", "The query offset should be a non negative integer")
		return offsetLimit{start: o, length: l, hasLength: true}, true
	}
	if o, ok := p.integerClause("OFFSET", "The query offset should be a non negative integer"); ok {
		p.ws()
		l, ok := p.integerClause("LIMIT", "The query limit should be a non negative integer")
		return offsetLimit{start: o, length: l, hasLength: ok}, true
	}
	return offsetLimit{}, false
}

func (p *parser) integerClause(kw, msg string) (uint64, bool) {
	start := p.pos
	if !p.kw(kw) {
		return 0, false
	}
	p.ws()
	end := scanInteger(p.in, p.pos)
	if end < 0 {
		p.expect("integer")
		p.pos = start
		return 0, false
	}
	n, err := strconv.ParseUint(p.in[p.pos:end], 10, 64)
	if err != nil {
		p.reject(msg)
		p.pos = start
		return 0, false
	}
	p.pos = end
	return n, true
}

func (p *parser) valuesClause() GraphPattern {
	start := p.pos
	if p.kw("VALUES") {
		p.ws()
		if d, ok := p.dataBlock(); ok {
			return d
		}
	}
	p.pos = start
	return nil
}

// Algebra construction.

// buildSelect is spargebra's build_select.
func (p *parser) buildSelect(sel selection, where GraphPattern, m modifiers) (GraphPattern, error) {
	gp := where
	withAggregate := false

	// GROUP BY
	var aggregates []GroupAggregate
	if n := len(p.aggregates); n > 0 {
		aggregates = p.aggregates[n-1]
		p.aggregates = p.aggregates[:n-1]
	}
	group := m.group
	if group == nil && len(aggregates) > 0 {
		group = &groupSpec{}
	}
	if group != nil {
		for _, b := range group.binds {
			gp = Extend{Inner: gp, Var: b.v, Expr: b.expr}
		}
		gp = Group{Inner: gp, Vars: group.vars, Aggregates: aggregates}
		withAggregate = true
	}

	// HAVING
	if m.having != nil {
		gp = Filter{Expr: m.having, Inner: gp}
	}

	// VALUES
	if m.values != nil {
		gp = newJoin(gp, m.values)
	}

	// SELECT
	var pv []rdf.Variable
	if !sel.star {
		visible := map[rdf.Variable]struct{}{}
		lookupInScopeVariables(gp, func(v rdf.Variable) { visible[v] = struct{}{} })
		for _, item := range sel.members {
			v := item.v
			if item.expr == nil {
				if _, ok := visible[v]; withAggregate && !ok {
					// We validate projection variables if there is an
					// aggregate.
					return nil, errors.New("The SELECT contains a variable that is unbound")
				}
			} else {
				if _, ok := visible[v]; ok {
					// We disallow to override an existing variable with an
					// expression.
					return nil, errors.New("The SELECT overrides an existing variable using an expression")
				}
				if withAggregate && !areVariablesBound(item.expr, visible) {
					// We validate projection variables if there is an
					// aggregate.
					return nil, errors.New("The SELECT contains an expression with a variable that is unbound")
				}
				gp = Extend{Inner: gp, Var: v, Expr: item.expr}
			}
			if slices.Contains(pv, v) {
				return nil, errors.New("Duplicated variable name in SELECT")
			}
			pv = append(pv, v)
		}
	} else {
		if withAggregate {
			return nil, errors.New("SELECT * is not authorized with GROUP BY")
		}
		lookupInScopeVariables(gp, func(v rdf.Variable) {
			if !slices.Contains(pv, v) {
				pv = append(pv, v)
			}
		})
		slices.SortFunc(pv, func(a, b rdf.Variable) int { return strings.Compare(a.Name(), b.Name()) })
	}

	out := gp

	// ORDER BY
	if m.hasOrder {
		out = OrderBy{Inner: out, Exprs: m.order}
	}

	// PROJECT
	out = Project{Inner: out, Vars: pv}
	switch sel.option {
	case selectDistinct:
		out = Distinct{Inner: out}
	case selectReduced:
		out = Reduced{Inner: out}
	}

	// OFFSET LIMIT
	if m.limit != nil {
		out = Slice{Inner: out, Start: m.limit.start, Length: m.limit.length, HasLength: m.limit.hasLength}
	}
	return out, nil
}

// areVariablesBound is spargebra's are_variables_bound.
func areVariablesBound(e Expression, vars map[rdf.Variable]struct{}) bool {
	switch e := e.(type) {
	case NamedNodeExpr, LiteralExpr, BoundExpr, CoalesceExpr, ExistsExpr:
		return true
	case VariableExpr:
		_, ok := vars[e.Var]
		return ok
	case UnaryPlusExpr:
		return areVariablesBound(e.Expr, vars)
	case UnaryMinusExpr:
		return areVariablesBound(e.Expr, vars)
	case NotExpr:
		return areVariablesBound(e.Expr, vars)
	case OrExpr:
		return areVariablesBound(e.Left, vars) && areVariablesBound(e.Right, vars)
	case AndExpr:
		return areVariablesBound(e.Left, vars) && areVariablesBound(e.Right, vars)
	case EqualExpr:
		return areVariablesBound(e.Left, vars) && areVariablesBound(e.Right, vars)
	case SameTermExpr:
		return areVariablesBound(e.Left, vars) && areVariablesBound(e.Right, vars)
	case GreaterExpr:
		return areVariablesBound(e.Left, vars) && areVariablesBound(e.Right, vars)
	case GreaterOrEqualExpr:
		return areVariablesBound(e.Left, vars) && areVariablesBound(e.Right, vars)
	case LessExpr:
		return areVariablesBound(e.Left, vars) && areVariablesBound(e.Right, vars)
	case LessOrEqualExpr:
		return areVariablesBound(e.Left, vars) && areVariablesBound(e.Right, vars)
	case AddExpr:
		return areVariablesBound(e.Left, vars) && areVariablesBound(e.Right, vars)
	case SubtractExpr:
		return areVariablesBound(e.Left, vars) && areVariablesBound(e.Right, vars)
	case MultiplyExpr:
		return areVariablesBound(e.Left, vars) && areVariablesBound(e.Right, vars)
	case DivideExpr:
		return areVariablesBound(e.Left, vars) && areVariablesBound(e.Right, vars)
	case InExpr:
		if !areVariablesBound(e.Expr, vars) {
			return false
		}
		for _, a := range e.List {
			if !areVariablesBound(a, vars) {
				return false
			}
		}
		return true
	case FunctionCallExpr:
		for _, a := range e.Args {
			if !areVariablesBound(a, vars) {
				return false
			}
		}
		return true
	case IfExpr:
		return areVariablesBound(e.Cond, vars) && areVariablesBound(e.Then, vars) && areVariablesBound(e.Else, vars)
	}
	return true
}

func isEmptyBGP(g GraphPattern) bool {
	b, ok := g.(BGP)
	return ok && len(b.Patterns) == 0
}

// newJoin is spargebra's new_join.
func newJoin(l, r GraphPattern) GraphPattern {
	// Avoid to output empty BGPs
	if isEmptyBGP(l) {
		return r
	}
	if isEmptyBGP(r) {
		return l
	}
	if lb, ok := l.(BGP); ok {
		if rb, ok := r.(BGP); ok {
			patterns := make([]TriplePattern, 0, len(lb.Patterns)+len(rb.Patterns))
			patterns = append(patterns, lb.Patterns...)
			return BGP{Patterns: append(patterns, rb.Patterns...)}
		}
	}
	return Join{Left: l, Right: r}
}

// tripleOrPath is spargebra's TripleOrPathPattern: a triple pattern, or a
// path pattern when path is set (then triple.Predicate is unused).
type tripleOrPath struct {
	triple TriplePattern
	path   PropertyPathExpression
}

// buildBGP is spargebra's build_bgp.
func buildBGP(patterns []tripleOrPath) GraphPattern {
	var bgp []TriplePattern
	var elements []GraphPattern
	for _, t := range patterns {
		if t.path == nil {
			bgp = append(bgp, t.triple)
			continue
		}
		if len(bgp) > 0 {
			elements = append(elements, BGP{Patterns: bgp})
			bgp = nil
		}
		elements = append(elements, PathPattern{Subject: t.triple.Subject, Path: t.path, Object: t.triple.Object})
	}
	if len(bgp) > 0 {
		elements = append(elements, BGP{Patterns: bgp})
	}
	if len(elements) == 0 {
		return BGP{}
	}
	g := elements[0]
	for _, e := range elements[1:] {
		g = newJoin(g, e)
	}
	return g
}

type reifiedTerm struct {
	term     TermPattern
	reifiers []TermPattern
}

// varOrPath is spargebra's VariableOrPropertyPath: a property path, or a
// variable when path is nil.
type varOrPath struct {
	v    rdf.Variable
	path PropertyPathExpression
}

func addToTriplePatterns(s TermPattern, pred NamedNodePattern, o reifiedTerm, patterns *[]TriplePattern) {
	triple := TriplePattern{Subject: s, Predicate: pred, Object: o.term}
	for _, r := range o.reifiers {
		*patterns = append(*patterns, TriplePattern{Subject: r, Predicate: rdf.RDFReifies, Object: TripleTermPattern{triple}})
	}
	*patterns = append(*patterns, triple)
}

var errReifierOnPath = errors.New("Reifiers are not allowed on property paths")

func addToTripleOrPathPatterns(s TermPattern, pred varOrPath, o reifiedTerm, patterns *[]tripleOrPath) error {
	switch path := pred.path.(type) {
	case nil:
		addTripleToTripleOrPathPatterns(s, pred.v, o, patterns)
	case PathNamedNode:
		addTripleToTripleOrPathPatterns(s, path.IRI, o, patterns)
	case PathReverse:
		return addToTripleOrPathPatterns(o.term, varOrPath{path: path.Path}, reifiedTerm{term: s, reifiers: o.reifiers}, patterns)
	case PathSequence:
		if len(o.reifiers) > 0 {
			return errReifierOnPath
		}
		middle := newBlankNode()
		if err := addToTripleOrPathPatterns(s, varOrPath{path: path.Left}, reifiedTerm{term: middle}, patterns); err != nil {
			return err
		}
		return addToTripleOrPathPatterns(middle, varOrPath{path: path.Right}, reifiedTerm{term: o.term}, patterns)
	default:
		if len(o.reifiers) > 0 {
			return errReifierOnPath
		}
		*patterns = append(*patterns, tripleOrPath{triple: TriplePattern{Subject: s, Object: o.term}, path: path})
	}
	return nil
}

func addTripleToTripleOrPathPatterns(s TermPattern, pred NamedNodePattern, o reifiedTerm, patterns *[]tripleOrPath) {
	triple := TriplePattern{Subject: s, Predicate: pred, Object: o.term}
	for _, r := range o.reifiers {
		*patterns = append(*patterns, tripleOrPath{triple: TriplePattern{Subject: r, Predicate: rdf.RDFReifies, Object: TripleTermPattern{triple}}})
	}
	*patterns = append(*patterns, tripleOrPath{triple: triple})
}

func toPaths(ts []TriplePattern) []tripleOrPath {
	out := make([]tripleOrPath, len(ts))
	for i, t := range ts {
		out[i] = tripleOrPath{triple: t}
	}
	return out
}

// Group graph patterns.

// clearBnodeScope is GroupGraphPattern_clear: blank node labels used in
// the block just closed may not be used again.
func (p *parser) clearBnodeScope() {
	for b := range p.currentBnodes {
		p.usedBnodes[b] = struct{}{}
	}
	clear(p.currentBnodes)
}

func (p *parser) groupGraphPattern() (GraphPattern, bool) {
	start := p.pos
	if !p.lit("{") {
		return nil, false
	}
	p.ws()
	p.clearBnodeScope()
	if g, ok := p.groupGraphPatternSub(); ok {
		p.clearBnodeScope()
		p.ws()
		if p.lit("}") {
			return g, true
		}
	}
	p.pos = start
	p.lit("{")
	p.ws()
	p.clearBnodeScope()
	if g, ok := p.subSelect(); ok {
		p.clearBnodeScope()
		p.ws()
		if p.lit("}") {
			return g, true
		}
	}
	p.pos = start
	return nil, false
}

type partialKind uint8

const (
	partialOptional partialKind = iota
	partialMinus
	partialBind
	partialFilter
	partialOther
)

// partial is spargebra's PartialGraphPattern.
type partial struct {
	kind partialKind
	g    GraphPattern
	expr Expression
	v    rdf.Variable
}

func (p *parser) groupGraphPatternSub() (GraphPattern, bool) {
	start := p.pos
	a, hasA := p.triplesBlock()
	p.ws()
	var items []partial
	for {
		b, ok := p.groupGraphPatternSubItem()
		if !ok {
			break
		}
		items = append(items, b...)
	}
	var filter Expression
	var g GraphPattern = BGP{}
	if hasA {
		g = buildBGP(a)
	}
	for _, e := range items {
		switch e.kind {
		case partialOptional:
			g = LeftJoin{Left: g, Right: e.g, Expr: e.expr}
		case partialMinus:
			g = Minus{Left: g, Right: e.g}
		case partialBind:
			contains := false
			lookupInScopeVariables(g, func(v rdf.Variable) {
				if v == e.v {
					contains = true
				}
			})
			if contains {
				p.reject("BIND is overriding an existing variable")
				p.pos = start
				return nil, false
			}
			g = Extend{Inner: g, Var: e.v, Expr: e.expr}
		case partialFilter:
			if filter != nil {
				filter = AndExpr{filter, e.expr}
			} else {
				filter = e.expr
			}
		case partialOther:
			g = newJoin(g, e.g)
		}
	}
	if filter != nil {
		return Filter{Expr: filter, Inner: g}, true
	}
	return g, true
}

func (p *parser) groupGraphPatternSubItem() ([]partial, bool) {
	a, ok := p.graphPatternNotTriples()
	if !ok {
		return nil, false
	}
	p.ws()
	if p.lit(".") {
		p.ws()
	}
	result := []partial{a}
	if b, ok := p.triplesBlock(); ok {
		result = append(result, partial{kind: partialOther, g: buildBGP(b)})
	}
	p.ws()
	return result, true
}

// triplesBlock is `TriplesBlock_inner() ++ (".") ("." _)?` with
// `TriplesBlock_inner() = _ TriplesSameSubjectPath() _`.
func (p *parser) triplesBlock() ([]tripleOrPath, bool) {
	start := p.pos
	p.ws()
	first, ok := p.triplesSameSubjectPath()
	if !ok {
		p.pos = start
		return nil, false
	}
	p.ws()
	out := first
	for {
		save := p.pos
		if !p.lit(".") {
			break
		}
		p.ws()
		t, ok := p.triplesSameSubjectPath()
		if !ok {
			p.pos = save
			break
		}
		p.ws()
		out = append(out, t...)
	}
	if p.lit(".") {
		p.ws()
	}
	return out, true
}

// triplesTemplate is `TriplesTemplate_inner() ++ (".") ("." _)?`.
func (p *parser) triplesTemplate() ([]TriplePattern, bool) {
	start := p.pos
	p.ws()
	first, ok := p.triplesSameSubject()
	if !ok {
		p.pos = start
		return nil, false
	}
	p.ws()
	out := first
	for {
		save := p.pos
		if !p.lit(".") {
			break
		}
		p.ws()
		t, ok := p.triplesSameSubject()
		if !ok {
			p.pos = save
			break
		}
		p.ws()
		out = append(out, t...)
	}
	if p.lit(".") {
		p.ws()
	}
	return out, true
}

func (p *parser) graphPatternNotTriples() (partial, bool) {
	if g, ok := p.groupOrUnionGraphPattern(); ok {
		return partial{kind: partialOther, g: g}, true
	}
	if r, ok := p.optionalGraphPattern(); ok {
		return r, true
	}
	p.lateralGraphPattern()
	if g, ok := p.keywordGroup("MINUS"); ok {
		return partial{kind: partialMinus, g: g}, true
	}
	if g, ok := p.graphGraphPattern(); ok {
		return partial{kind: partialOther, g: g}, true
	}
	if g, ok := p.serviceGraphPattern(); ok {
		return partial{kind: partialOther, g: g}, true
	}
	if e, ok := p.filter(); ok {
		return partial{kind: partialFilter, expr: e}, true
	}
	if r, ok := p.bind(); ok {
		return r, true
	}
	start := p.pos
	if p.kw("VALUES") {
		p.ws()
		if d, ok := p.dataBlock(); ok {
			return partial{kind: partialOther, g: d}, true
		}
		p.pos = start
	}
	return partial{}, false
}

func (p *parser) optionalGraphPattern() (partial, bool) {
	g, ok := p.keywordGroup("OPTIONAL")
	if !ok {
		return partial{}, false
	}
	if f, ok := g.(Filter); ok {
		return partial{kind: partialOptional, g: f.Inner, expr: f.Expr}, true
	}
	return partial{kind: partialOptional, g: g}, true
}

// lateralGraphPattern parses LATERAL and then always fails: spargebra is
// built without sep-0006. The pattern is still parsed for its side effects
// on the parser state.
func (p *parser) lateralGraphPattern() {
	start := p.pos
	if _, ok := p.keywordGroup("LATERAL"); ok {
		p.reject("The LATERAL modifier is not supported")
	}
	p.pos = start
}

// keywordGroup is `i(kw) _ GroupGraphPattern()`.
func (p *parser) keywordGroup(kw string) (GraphPattern, bool) {
	start := p.pos
	if !p.kw(kw) {
		return nil, false
	}
	p.ws()
	g, ok := p.groupGraphPattern()
	if !ok {
		p.pos = start
		return nil, false
	}
	return g, true
}

func (p *parser) graphGraphPattern() (GraphPattern, bool) {
	start := p.pos
	if !p.kw("GRAPH") {
		return nil, false
	}
	p.ws()
	name, ok := p.varOrIri()
	if !ok {
		p.pos = start
		return nil, false
	}
	p.ws()
	g, ok := p.groupGraphPattern()
	if !ok {
		p.pos = start
		return nil, false
	}
	return Graph{Name: name, Inner: g}, true
}

func (p *parser) serviceGraphPattern() (GraphPattern, bool) {
	start := p.pos
	if !p.kw("SERVICE") {
		return nil, false
	}
	p.ws()
	if p.kw("SILENT") {
		p.ws()
		if name, ok := p.varOrIri(); ok {
			p.ws()
			if g, ok := p.groupGraphPattern(); ok {
				return Service{Name: name, Inner: g, Silent: true}, true
			}
		}
	}
	p.pos = start
	p.kw("SERVICE")
	p.ws()
	if name, ok := p.varOrIri(); ok {
		p.ws()
		if g, ok := p.groupGraphPattern(); ok {
			return Service{Name: name, Inner: g}, true
		}
	}
	p.pos = start
	return nil, false
}

func (p *parser) bind() (partial, bool) {
	start := p.pos
	if !p.kw("BIND") {
		return partial{}, false
	}
	p.ws()
	if p.lit("(") {
		p.ws()
		if e, ok := p.expression(); ok {
			p.ws()
			if p.kw("AS") {
				p.ws()
				if v, ok := p.variable(); ok {
					p.ws()
					if p.lit(")") {
						return partial{kind: partialBind, expr: e, v: v}, true
					}
				}
			}
		}
	}
	p.pos = start
	return partial{}, false
}

func (p *parser) dataBlock() (GraphPattern, bool) {
	if g, ok := p.inlineDataOneVar(); ok {
		return g, true
	}
	return p.inlineDataFull()
}

func (p *parser) inlineDataOneVar() (GraphPattern, bool) {
	start := p.pos
	v, ok := p.variable()
	if !ok {
		return nil, false
	}
	p.ws()
	if !p.lit("{") {
		p.pos = start
		return nil, false
	}
	p.ws()
	bindings := [][]GroundTerm{}
	for {
		t, ok := p.dataBlockValue()
		if !ok {
			break
		}
		p.ws()
		bindings = append(bindings, []GroundTerm{t})
	}
	if !p.lit("}") {
		p.pos = start
		return nil, false
	}
	return Values{Vars: []rdf.Variable{v}, Bindings: bindings}, true
}

func (p *parser) inlineDataFull() (GraphPattern, bool) {
	start := p.pos
	if !p.lit("(") {
		return nil, false
	}
	p.ws()
	vars := []rdf.Variable{}
	for {
		v, ok := p.variable()
		if !ok {
			break
		}
		p.ws()
		vars = append(vars, v)
	}
	p.ws()
	if !p.lit(")") {
		p.pos = start
		return nil, false
	}
	p.ws()
	if !p.lit("{") {
		p.pos = start
		return nil, false
	}
	p.ws()
	vals := [][]GroundTerm{}
	for {
		row, ok := p.inlineDataFullValues()
		if !ok {
			break
		}
		vals = append(vals, row)
	}
	if !p.lit("}") {
		p.pos = start
		return nil, false
	}
	for i, v := range vars {
		if slices.Contains(vars[i+1:], v) {
			p.reject("Repeated variables are not allowed in VALUES clauses.")
			p.pos = start
			return nil, false
		}
	}
	for _, row := range vals {
		if len(row) != len(vars) {
			p.reject("The VALUES clause rows should have exactly the same number of values as there are variables. To set a value to undefined use UNDEF.")
			p.pos = start
			return nil, false
		}
	}
	return Values{Vars: vars, Bindings: vals}, true
}

func (p *parser) inlineDataFullValues() ([]GroundTerm, bool) {
	start := p.pos
	if !p.lit("(") {
		return nil, false
	}
	p.ws()
	row := []GroundTerm{}
	for {
		t, ok := p.dataBlockValue()
		if !ok {
			break
		}
		p.ws()
		row = append(row, t)
	}
	p.ws()
	if !p.lit(")") {
		p.pos = start
		return nil, false
	}
	p.ws()
	return row, true
}

// dataBlockValue returns a nil term for UNDEF.
func (p *parser) dataBlockValue() (GroundTerm, bool) {
	if t, ok := p.tripleTermData(); ok {
		return t, true
	}
	if i, ok := p.iri(); ok {
		return i, true
	}
	if l, ok := p.rdfLiteral(); ok {
		return l, true
	}
	if l, ok := p.numericLiteral(); ok {
		return l, true
	}
	if l, ok := p.booleanLiteral(); ok {
		return l, true
	}
	if p.kw("UNDEF") {
		return nil, true
	}
	return nil, false
}

func (p *parser) reifier() (TermPattern, bool) {
	if !p.lit("~") {
		return nil, false
	}
	p.ws()
	if v, ok := p.varOrReifierID(); ok {
		return v, true
	}
	return newBlankNode(), true
}

func (p *parser) varOrReifierID() (TermPattern, bool) {
	if v, ok := p.variable(); ok {
		return v, true
	}
	if i, ok := p.iri(); ok {
		return i, true
	}
	if b, ok := p.blankNode(); ok {
		return b, true
	}
	return nil, false
}

func (p *parser) groupOrUnionGraphPattern() (GraphPattern, bool) {
	g, ok := p.groupGraphPattern()
	if !ok {
		return nil, false
	}
	p.ws()
	for {
		save := p.pos
		if !p.kw("UNION") {
			break
		}
		p.ws()
		r, ok := p.groupGraphPattern()
		if !ok {
			p.pos = save
			break
		}
		p.ws()
		g = Union{Left: g, Right: r}
	}
	return g, true
}

func (p *parser) filter() (Expression, bool) {
	start := p.pos
	if !p.kw("FILTER") {
		return nil, false
	}
	p.ws()
	e, ok := p.constraint()
	if !ok {
		p.pos = start
		return nil, false
	}
	return e, true
}

func (p *parser) constraint() (Expression, bool) {
	if e, ok := p.brackettedExpression(); ok {
		return e, true
	}
	if e, ok := p.functionCall(); ok {
		return e, true
	}
	return p.builtInCall()
}

func (p *parser) functionCall() (Expression, bool) {
	start := p.pos
	f, ok := p.iri()
	if !ok {
		return nil, false
	}
	p.ws()
	args, ok := p.argList()
	if !ok {
		p.pos = start
		return nil, false
	}
	return FunctionCallExpr{Func: CustomFunction{f}, Args: args}, true
}

// argList is `"(" _ ArgList_item() **<1,> ("," _) _ ")" / NIL()`.
func (p *parser) argList() ([]Expression, bool) {
	start := p.pos
	if p.lit("(") {
		p.ws()
		if args, ok := p.commaExpressions(); ok {
			p.ws()
			if p.lit(")") {
				return args, true
			}
		}
		p.pos = start
	}
	if p.nil() {
		return []Expression{}, true
	}
	return nil, false
}

// expressionList is `"(" _ ExpressionList_item() **<1,> ("," _) ")" / NIL()`.
func (p *parser) expressionList() ([]Expression, bool) {
	start := p.pos
	if p.lit("(") {
		p.ws()
		if args, ok := p.commaExpressions(); ok {
			if p.lit(")") {
				return args, true
			}
		}
		p.pos = start
	}
	if p.nil() {
		return []Expression{}, true
	}
	return nil, false
}

// commaExpressions is `(Expression() _) **<1,> ("," _)`.
func (p *parser) commaExpressions() ([]Expression, bool) {
	e, ok := p.expression()
	if !ok {
		return nil, false
	}
	p.ws()
	out := []Expression{e}
	for {
		save := p.pos
		if !p.lit(",") {
			break
		}
		p.ws()
		e, ok := p.expression()
		if !ok {
			p.pos = save
			break
		}
		p.ws()
		out = append(out, e)
	}
	return out, true
}

// Triples.

func (p *parser) constructTemplate() ([]TriplePattern, bool) {
	start := p.pos
	if !p.lit("{") {
		return nil, false
	}
	p.ws()
	t := p.constructTriples()
	p.ws()
	if !p.lit("}") {
		p.pos = start
		return nil, false
	}
	return t, true
}

// constructTriples is `ConstructTriples_item() ** ("." _) "."?`.
func (p *parser) constructTriples() []TriplePattern {
	var out []TriplePattern
	if t, ok := p.triplesSameSubject(); ok {
		p.ws()
		out = append(out, t...)
		for {
			save := p.pos
			if !p.lit(".") {
				break
			}
			p.ws()
			t, ok := p.triplesSameSubject()
			if !ok {
				p.pos = save
				break
			}
			p.ws()
			out = append(out, t...)
		}
	}
	p.lit(".")
	return out
}

type predObjects struct {
	pred NamedNodePattern
	objs []reifiedTerm
}

type propertyList struct {
	focus    []predObjects
	patterns []TriplePattern
}

type predObjectsPath struct {
	pred varOrPath
	objs []reifiedTerm
}

type propertyListPath struct {
	focus    []predObjectsPath
	patterns []tripleOrPath
}

type focusedTerm struct {
	focus    TermPattern
	patterns []TriplePattern
}

type focusedTermPath struct {
	focus    TermPattern
	patterns []tripleOrPath
}

type focusedObject struct {
	focus    reifiedTerm
	patterns []TriplePattern
}

type focusedObjectPath struct {
	focus    reifiedTerm
	patterns []tripleOrPath
}

func (p *parser) triplesSameSubject() ([]TriplePattern, bool) {
	if t, ok := p.reifiedTripleBlock(); ok {
		return t, true
	}
	start := p.pos
	if s, ok := p.varOrTerm(); ok {
		p.ws()
		if po, ok := p.propertyListNotEmpty(); ok {
			patterns := po.patterns
			for _, f := range po.focus {
				for _, o := range f.objs {
					addToTriplePatterns(s, f.pred, o, &patterns)
				}
			}
			return patterns, true
		}
		p.pos = start
	}
	if s, ok := p.triplesNode(); ok {
		p.ws()
		po := p.propertyList()
		patterns := s.patterns
		patterns = append(patterns, po.patterns...)
		for _, f := range po.focus {
			for _, o := range f.objs {
				addToTriplePatterns(s.focus, f.pred, o, &patterns)
			}
		}
		return patterns, true
	}
	return nil, false
}

func (p *parser) reifiedTripleBlock() ([]TriplePattern, bool) {
	s, ok := p.reifiedTriple()
	if !ok {
		return nil, false
	}
	p.ws()
	po := p.propertyList()
	patterns := po.patterns
	patterns = append(patterns, s.patterns...)
	for _, f := range po.focus {
		for _, o := range f.objs {
			addToTriplePatterns(s.focus, f.pred, o, &patterns)
		}
	}
	return patterns, true
}

func (p *parser) reifiedTripleBlockPath() ([]tripleOrPath, bool) {
	start := p.pos
	s, ok := p.reifiedTriple()
	if !ok {
		return nil, false
	}
	p.ws()
	po := p.propertyListPath()
	patterns := po.patterns
	patterns = append(patterns, toPaths(s.patterns)...)
	for _, f := range po.focus {
		for _, o := range f.objs {
			if err := addToTripleOrPathPatterns(s.focus, f.pred, o, &patterns); err != nil {
				p.reject(err.Error())
				p.pos = start
				return nil, false
			}
		}
	}
	return patterns, true
}

func (p *parser) propertyList() propertyList {
	if po, ok := p.propertyListNotEmpty(); ok {
		return po
	}
	return propertyList{}
}

func (p *parser) propertyListNotEmpty() (propertyList, bool) {
	start := p.pos
	pred, ok := p.verb()
	if !ok {
		return propertyList{}, false
	}
	p.ws()
	objs, ok := p.objectList()
	if !ok {
		p.pos = start
		return propertyList{}, false
	}
	p.ws()
	out := propertyList{focus: []predObjects{{pred, objs.focus}}, patterns: objs.patterns}
	for p.lit(";") {
		p.ws()
		save := p.pos
		pred, ok := p.verb()
		if !ok {
			continue
		}
		p.ws()
		objs, ok := p.objectList()
		if !ok {
			p.pos = save
			continue
		}
		p.ws()
		out.focus = append(out.focus, predObjects{pred, objs.focus})
		out.patterns = append(out.patterns, objs.patterns...)
	}
	return out, true
}

func (p *parser) verb() (NamedNodePattern, bool) {
	if v, ok := p.varOrIri(); ok {
		return v, true
	}
	if p.lit("a") {
		return rdf.RDFType, true
	}
	return nil, false
}

type objectList struct {
	focus    []reifiedTerm
	patterns []TriplePattern
}

func (p *parser) objectList() (objectList, bool) {
	o, ok := p.object()
	if !ok {
		return objectList{}, false
	}
	p.ws()
	out := objectList{focus: []reifiedTerm{o.focus}, patterns: o.patterns}
	for {
		save := p.pos
		if !p.lit(",") {
			break
		}
		p.ws()
		o, ok := p.object()
		if !ok {
			p.pos = save
			break
		}
		p.ws()
		out.focus = append(out.focus, o.focus)
		out.patterns = append(out.patterns, o.patterns...)
	}
	return out, true
}

func (p *parser) object() (focusedObject, bool) {
	g, ok := p.graphNode()
	if !ok {
		return focusedObject{}, false
	}
	p.ws()
	reifiers, apatterns := p.annotation()
	patterns := append(g.patterns, apatterns...)
	return focusedObject{focus: reifiedTerm{term: g.focus, reifiers: reifiers}, patterns: patterns}, true
}

func (p *parser) triplesSameSubjectPath() ([]tripleOrPath, bool) {
	if t, ok := p.reifiedTripleBlockPath(); ok {
		return t, true
	}
	start := p.pos
	if s, ok := p.varOrTerm(); ok {
		p.ws()
		if po, ok := p.propertyListPathNotEmpty(); ok {
			patterns := po.patterns
			var err error
			for _, f := range po.focus {
				for _, o := range f.objs {
					if err == nil {
						err = addToTripleOrPathPatterns(s, f.pred, o, &patterns)
					}
				}
			}
			if err == nil {
				return patterns, true
			}
			p.reject(err.Error())
		}
		p.pos = start
	}
	if s, ok := p.triplesNodePath(); ok {
		p.ws()
		po := p.propertyListPath()
		patterns := s.patterns
		patterns = append(patterns, po.patterns...)
		var err error
		for _, f := range po.focus {
			for _, o := range f.objs {
				if err == nil {
					err = addToTripleOrPathPatterns(s.focus, f.pred, o, &patterns)
				}
			}
		}
		if err == nil {
			return patterns, true
		}
		p.reject(err.Error())
		p.pos = start
	}
	return nil, false
}

func (p *parser) propertyListPath() propertyListPath {
	if po, ok := p.propertyListPathNotEmpty(); ok {
		return po
	}
	return propertyListPath{}
}

// verbPathOrSimple is `VerbPath() / VerbSimple()`.
func (p *parser) verbPathOrSimple() (varOrPath, bool) {
	if path, ok := p.path(); ok {
		return varOrPath{path: path}, true
	}
	if v, ok := p.variable(); ok {
		return varOrPath{v: v}, true
	}
	return varOrPath{}, false
}

func (p *parser) propertyListPathNotEmpty() (propertyListPath, bool) {
	start := p.pos
	pred, ok := p.verbPathOrSimple()
	if !ok {
		return propertyListPath{}, false
	}
	p.ws()
	objs, ok := p.objectListPath()
	if !ok {
		p.pos = start
		return propertyListPath{}, false
	}
	p.ws()
	out := propertyListPath{focus: []predObjectsPath{{pred, objs.focus}}, patterns: objs.patterns}
	for p.lit(";") {
		p.ws()
		save := p.pos
		pred, ok := p.verbPathOrSimple()
		if !ok {
			continue
		}
		p.ws()
		objs, ok := p.objectListPath()
		if !ok {
			p.pos = save
			continue
		}
		p.ws()
		out.focus = append(out.focus, predObjectsPath{pred, objs.focus})
		out.patterns = append(out.patterns, objs.patterns...)
	}
	return out, true
}

type objectListPath struct {
	focus    []reifiedTerm
	patterns []tripleOrPath
}

func (p *parser) objectListPath() (objectListPath, bool) {
	o, ok := p.objectPath()
	if !ok {
		return objectListPath{}, false
	}
	p.ws()
	out := objectListPath{focus: []reifiedTerm{o.focus}, patterns: o.patterns}
	for {
		save := p.pos
		if !p.lit(",") {
			break
		}
		p.ws()
		o, ok := p.objectPath()
		if !ok {
			p.pos = save
			break
		}
		p.ws()
		out.focus = append(out.focus, o.focus)
		out.patterns = append(out.patterns, o.patterns...)
	}
	return out, true
}

func (p *parser) objectPath() (focusedObjectPath, bool) {
	g, ok := p.graphNodePath()
	if !ok {
		return focusedObjectPath{}, false
	}
	p.ws()
	reifiers, apatterns := p.annotationPath()
	patterns := append(g.patterns, apatterns...)
	return focusedObjectPath{focus: reifiedTerm{term: g.focus, reifiers: reifiers}, patterns: patterns}, true
}

// Property paths.

func (p *parser) path() (PropertyPathExpression, bool) {
	a, ok := p.pathSequence()
	if !ok {
		return nil, false
	}
	p.ws()
	for {
		save := p.pos
		if !p.lit("|") {
			break
		}
		p.ws()
		b, ok := p.pathSequence()
		if !ok {
			p.pos = save
			break
		}
		p.ws()
		a = PathAlternative{a, b}
	}
	return a, true
}

func (p *parser) pathSequence() (PropertyPathExpression, bool) {
	a, ok := p.pathEltOrInverse()
	if !ok {
		return nil, false
	}
	p.ws()
	for {
		save := p.pos
		if !p.lit("/") {
			break
		}
		p.ws()
		b, ok := p.pathEltOrInverse()
		if !ok {
			p.pos = save
			break
		}
		p.ws()
		a = PathSequence{a, b}
	}
	return a, true
}

func (p *parser) pathElt() (PropertyPathExpression, bool) {
	prim, ok := p.pathPrimary()
	if !ok {
		return nil, false
	}
	p.ws()
	switch {
	case p.lit("*"):
		return PathZeroOrMore{prim}, true
	case p.lit("+"):
		return PathOneOrMore{prim}, true
	case p.at("?"):
		// We mandate that this is not a variable
		c, _ := p.runeAt(p.pos + 1)
		if !(c >= '0' && c <= '9' || isPNCharsU(c)) {
			p.pos++
			return PathZeroOrOne{prim}, true
		}
	}
	return prim, true
}

func (p *parser) pathEltOrInverse() (PropertyPathExpression, bool) {
	start := p.pos
	if p.lit("^") {
		p.ws()
		if e, ok := p.pathElt(); ok {
			return PathReverse{e}, true
		}
		p.pos = start
	}
	return p.pathElt()
}

func (p *parser) pathPrimary() (PropertyPathExpression, bool) {
	if i, ok := p.iri(); ok {
		return PathNamedNode{i}, true
	}
	if p.lit("a") {
		return PathNamedNode{rdf.RDFType}, true
	}
	start := p.pos
	if p.lit("!") {
		p.ws()
		if e, ok := p.pathNegatedPropertySet(); ok {
			return e, true
		}
		p.pos = start
	}
	if p.lit("(") {
		p.ws()
		if e, ok := p.path(); ok {
			p.ws()
			if p.lit(")") {
				return e, true
			}
		}
		p.pos = start
	}
	return nil, false
}

func (p *parser) pathNegatedPropertySet() (PropertyPathExpression, bool) {
	start := p.pos
	if p.lit("(") {
		p.ws()
		if first, inv, ok := p.pathOneInPropertySet(); ok {
			p.ws()
			var direct, inverse []rdf.NamedNode
			add := func(n rdf.NamedNode, inv bool) {
				if inv {
					inverse = append(inverse, n)
				} else {
					direct = append(direct, n)
				}
			}
			add(first, inv)
			for {
				save := p.pos
				if !p.lit("|") {
					break
				}
				p.ws()
				n, inv, ok := p.pathOneInPropertySet()
				if !ok {
					p.pos = save
					break
				}
				p.ws()
				add(n, inv)
			}
			if p.lit(")") {
				switch {
				case len(inverse) == 0:
					return PathNegatedPropertySet{direct}, true
				case len(direct) == 0:
					return PathReverse{PathNegatedPropertySet{inverse}}, true
				}
				return PathAlternative{PathNegatedPropertySet{direct}, PathReverse{PathNegatedPropertySet{inverse}}}, true
			}
		}
		p.pos = start
	}
	n, inv, ok := p.pathOneInPropertySet()
	if !ok {
		return nil, false
	}
	if inv {
		return PathReverse{PathNegatedPropertySet{[]rdf.NamedNode{n}}}, true
	}
	return PathNegatedPropertySet{[]rdf.NamedNode{n}}, true
}

// pathOneInPropertySet returns the IRI and whether it is inverted.
func (p *parser) pathOneInPropertySet() (rdf.NamedNode, bool, bool) {
	start := p.pos
	if p.lit("^") {
		p.ws()
		if i, ok := p.iri(); ok {
			return i, true, true
		}
		if p.lit("a") {
			return rdf.RDFType, true, true
		}
		p.pos = start
	}
	if i, ok := p.iri(); ok {
		return i, false, true
	}
	if p.lit("a") {
		return rdf.RDFType, false, true
	}
	return rdf.NamedNode{}, false, false
}

// Nodes.

func (p *parser) triplesNode() (focusedTerm, bool) {
	if c, ok := p.collection(); ok {
		return c, true
	}
	return p.blankNodePropertyList()
}

func (p *parser) blankNodePropertyList() (focusedTerm, bool) {
	start := p.pos
	if !p.lit("[") {
		return focusedTerm{}, false
	}
	p.ws()
	po, ok := p.propertyListNotEmpty()
	if !ok {
		p.pos = start
		return focusedTerm{}, false
	}
	p.ws()
	if !p.lit("]") {
		p.pos = start
		return focusedTerm{}, false
	}
	patterns := po.patterns
	bnode := newBlankNode()
	for _, f := range po.focus {
		for _, o := range f.objs {
			addToTriplePatterns(bnode, f.pred, o, &patterns)
		}
	}
	return focusedTerm{focus: bnode, patterns: patterns}, true
}

func (p *parser) triplesNodePath() (focusedTermPath, bool) {
	if c, ok := p.collectionPath(); ok {
		return c, true
	}
	return p.blankNodePropertyListPath()
}

func (p *parser) blankNodePropertyListPath() (focusedTermPath, bool) {
	start := p.pos
	if !p.lit("[") {
		return focusedTermPath{}, false
	}
	p.ws()
	po, ok := p.propertyListPathNotEmpty()
	if !ok {
		p.pos = start
		return focusedTermPath{}, false
	}
	p.ws()
	if !p.lit("]") {
		p.pos = start
		return focusedTermPath{}, false
	}
	patterns := po.patterns
	bnode := newBlankNode()
	for _, f := range po.focus {
		for _, o := range f.objs {
			if err := addToTripleOrPathPatterns(bnode, f.pred, o, &patterns); err != nil {
				p.reject(err.Error())
				p.pos = start
				return focusedTermPath{}, false
			}
		}
	}
	return focusedTermPath{focus: bnode, patterns: patterns}, true
}

func (p *parser) collection() (focusedTerm, bool) {
	start := p.pos
	if !p.lit("(") {
		return focusedTerm{}, false
	}
	p.ws()
	var items []focusedTerm
	for {
		o, ok := p.graphNode()
		if !ok {
			break
		}
		p.ws()
		items = append(items, o)
	}
	if len(items) == 0 || !p.lit(")") {
		p.pos = start
		return focusedTerm{}, false
	}
	var patterns []TriplePattern
	var current TermPattern = rdf.RDFNil
	for i := len(items) - 1; i >= 0; i-- {
		bn := newBlankNode()
		patterns = append(patterns,
			TriplePattern{Subject: bn, Predicate: rdf.RDFFirst, Object: items[i].focus},
			TriplePattern{Subject: bn, Predicate: rdf.RDFRest, Object: current})
		current = bn
		patterns = append(patterns, items[i].patterns...)
	}
	return focusedTerm{focus: current, patterns: patterns}, true
}

func (p *parser) collectionPath() (focusedTermPath, bool) {
	start := p.pos
	if !p.lit("(") {
		return focusedTermPath{}, false
	}
	p.ws()
	var items []focusedTermPath
	for {
		o, ok := p.graphNodePath()
		if !ok {
			break
		}
		p.ws()
		items = append(items, o)
	}
	p.ws()
	if len(items) == 0 || !p.lit(")") {
		p.pos = start
		return focusedTermPath{}, false
	}
	var patterns []tripleOrPath
	var current TermPattern = rdf.RDFNil
	for i := len(items) - 1; i >= 0; i-- {
		bn := newBlankNode()
		patterns = append(patterns,
			tripleOrPath{triple: TriplePattern{Subject: bn, Predicate: rdf.RDFFirst, Object: items[i].focus}},
			tripleOrPath{triple: TriplePattern{Subject: bn, Predicate: rdf.RDFRest, Object: current}})
		current = bn
		patterns = append(patterns, items[i].patterns...)
	}
	return focusedTermPath{focus: current, patterns: patterns}, true
}

func (p *parser) varOrTerm() (TermPattern, bool) {
	if v, ok := p.variable(); ok {
		return v, true
	}
	if t, ok := p.tripleTerm(); ok {
		return TripleTermPattern{t}, true
	}
	if i, ok := p.iri(); ok {
		return i, true
	}
	if l, ok := p.rdfLiteral(); ok {
		return l, true
	}
	if l, ok := p.numericLiteral(); ok {
		return l, true
	}
	if l, ok := p.booleanLiteral(); ok {
		return l, true
	}
	if b, ok := p.blankNode(); ok {
		return b, true
	}
	if p.nil() {
		return rdf.RDFNil, true
	}
	return nil, false
}

// annotation returns the reifiers and the patterns of `Annotation_e()*`.
func (p *parser) annotation() ([]TermPattern, []TriplePattern) {
	focus := []TermPattern{}
	var patterns []TriplePattern
	for {
		start := p.pos
		var r TermPattern
		var block *propertyList
		if rr, ok := p.reifier(); ok {
			r = rr
			p.ws()
			if b, ok := p.annotationBlock(); ok {
				block = &b
			}
			p.ws()
		} else if b, ok := p.annotationBlock(); ok {
			r = newBlankNode()
			block = &b
			p.ws()
		} else {
			p.pos = start
			return focus, patterns
		}
		var out []TriplePattern
		if block != nil {
			for _, f := range block.focus {
				for _, o := range f.objs {
					addToTriplePatterns(r, f.pred, o, &out)
				}
			}
			out = append(out, block.patterns...)
		}
		focus = append(focus, r)
		patterns = append(patterns, out...)
	}
}

func (p *parser) annotationBlock() (propertyList, bool) {
	start := p.pos
	if !p.lit("{|") {
		return propertyList{}, false
	}
	p.ws()
	a, ok := p.propertyListNotEmpty()
	if !ok {
		p.pos = start
		return propertyList{}, false
	}
	p.ws()
	if !p.lit("|}") {
		p.pos = start
		return propertyList{}, false
	}
	return a, true
}

func (p *parser) annotationPath() ([]TermPattern, []tripleOrPath) {
	focus := []TermPattern{}
	var patterns []tripleOrPath
	for {
		start := p.pos
		var r TermPattern
		var block *propertyListPath
		if rr, ok := p.reifier(); ok {
			r = rr
			p.ws()
			if b, ok := p.annotationBlockPath(); ok {
				block = &b
			}
			p.ws()
		} else if b, ok := p.annotationBlockPath(); ok {
			r = newBlankNode()
			block = &b
			p.ws()
		} else {
			p.pos = start
			return focus, patterns
		}
		var out []tripleOrPath
		if block != nil {
			var err error
			for _, f := range block.focus {
				for _, o := range f.objs {
					if err == nil {
						err = addToTripleOrPathPatterns(r, f.pred, o, &out)
					}
				}
			}
			if err != nil {
				// The other alternative of AnnotationPath_e needs "{|"
				// where this one found "~" or "{|" with the same
				// content, so it fails too.
				p.reject(err.Error())
				p.pos = start
				return focus, patterns
			}
			out = append(out, block.patterns...)
		}
		focus = append(focus, r)
		patterns = append(patterns, out...)
	}
}

func (p *parser) annotationBlockPath() (propertyListPath, bool) {
	start := p.pos
	if !p.lit("{|") {
		return propertyListPath{}, false
	}
	p.ws()
	a, ok := p.propertyListPathNotEmpty()
	if !ok {
		p.pos = start
		return propertyListPath{}, false
	}
	p.ws()
	if !p.lit("|}") {
		p.pos = start
		return propertyListPath{}, false
	}
	return a, true
}

func (p *parser) graphNode() (focusedTerm, bool) {
	if t, ok := p.reifiedTriple(); ok {
		return t, true
	}
	if t, ok := p.varOrTerm(); ok {
		return focusedTerm{focus: t}, true
	}
	return p.triplesNode()
}

func (p *parser) graphNodePath() (focusedTermPath, bool) {
	if t, ok := p.reifiedTriple(); ok {
		return focusedTermPath{focus: t.focus, patterns: toPaths(t.patterns)}, true
	}
	if t, ok := p.varOrTerm(); ok {
		return focusedTermPath{focus: t}, true
	}
	return p.triplesNodePath()
}

func (p *parser) reifiedTriple() (focusedTerm, bool) {
	start := p.pos
	if !p.lit("<<") {
		return focusedTerm{}, false
	}
	p.ws()
	s, ok := p.reifiedTripleObject()
	if !ok {
		p.pos = start
		return focusedTerm{}, false
	}
	p.ws()
	pred, ok := p.verb()
	if !ok {
		p.pos = start
		return focusedTerm{}, false
	}
	p.ws()
	o, ok := p.reifiedTripleObject()
	if !ok {
		p.pos = start
		return focusedTerm{}, false
	}
	p.ws()
	r, hasR := p.reifier()
	p.ws()
	if !p.lit(">>") {
		p.pos = start
		return focusedTerm{}, false
	}
	if !hasR {
		r = newBlankNode()
	}
	patterns := []TriplePattern{{
		Subject:   r,
		Predicate: rdf.RDFReifies,
		Object:    TripleTermPattern{TriplePattern{Subject: s.focus, Predicate: pred, Object: o.focus}},
	}}
	patterns = append(patterns, s.patterns...)
	patterns = append(patterns, o.patterns...)
	return focusedTerm{focus: r, patterns: patterns}, true
}

func (p *parser) reifiedTripleObject() (focusedTerm, bool) {
	if v, ok := p.variable(); ok {
		return focusedTerm{focus: v}, true
	}
	if t, ok := p.tripleTerm(); ok {
		return focusedTerm{focus: TripleTermPattern{t}}, true
	}
	if t, ok := p.reifiedTriple(); ok {
		return t, true
	}
	if t, ok := p.tripleTermObjectTerm(); ok {
		return focusedTerm{focus: t}, true
	}
	return focusedTerm{}, false
}

// tripleTermObjectTerm is `iri() / RDFLiteral() / NumericLiteral() /
// BooleanLiteral() / BlankNode()`, the tail shared by several rules.
func (p *parser) tripleTermObjectTerm() (TermPattern, bool) {
	if i, ok := p.iri(); ok {
		return i, true
	}
	if l, ok := p.rdfLiteral(); ok {
		return l, true
	}
	if l, ok := p.numericLiteral(); ok {
		return l, true
	}
	if l, ok := p.booleanLiteral(); ok {
		return l, true
	}
	if b, ok := p.blankNode(); ok {
		return b, true
	}
	return nil, false
}

func (p *parser) tripleTerm() (TriplePattern, bool) {
	start := p.pos
	if !p.lit("<<(") {
		return TriplePattern{}, false
	}
	p.ws()
	s, ok := p.tripleTermObject()
	if !ok {
		p.pos = start
		return TriplePattern{}, false
	}
	p.ws()
	pred, ok := p.verb()
	if !ok {
		p.pos = start
		return TriplePattern{}, false
	}
	p.ws()
	o, ok := p.tripleTermObject()
	if !ok {
		p.pos = start
		return TriplePattern{}, false
	}
	p.ws()
	if !p.lit(")>>") {
		p.pos = start
		return TriplePattern{}, false
	}
	return TriplePattern{Subject: s, Predicate: pred, Object: o}, true
}

func (p *parser) tripleTermObject() (TermPattern, bool) {
	if v, ok := p.variable(); ok {
		return v, true
	}
	if t, ok := p.tripleTerm(); ok {
		return TripleTermPattern{t}, true
	}
	return p.tripleTermObjectTerm()
}

func (p *parser) tripleTermData() (rdf.TripleTerm, bool) {
	start := p.pos
	if !p.lit("<<(") {
		return rdf.TripleTerm{}, false
	}
	p.ws()
	s, ok := p.tripleTermDataObject()
	if !ok {
		p.pos = start
		return rdf.TripleTerm{}, false
	}
	p.ws()
	var pred rdf.NamedNode
	if i, ok := p.iri(); ok {
		pred = i
	} else if p.lit("a") {
		pred = rdf.RDFType
	} else {
		p.pos = start
		return rdf.TripleTerm{}, false
	}
	p.ws()
	o, ok := p.tripleTermDataObject()
	if !ok {
		p.pos = start
		return rdf.TripleTerm{}, false
	}
	p.ws()
	if !p.lit(")>>") {
		p.pos = start
		return rdf.TripleTerm{}, false
	}
	subject, ok := s.(rdf.NamedNode)
	if !ok {
		p.reject("Literals or triple terms are not allowed in subject position of nested patterns")
		p.pos = start
		return rdf.TripleTerm{}, false
	}
	return rdf.TripleTerm{Triple: rdf.Triple{Subject: subject, Predicate: pred, Object: o}}, true
}

func (p *parser) tripleTermDataObject() (rdf.Term, bool) {
	if t, ok := p.tripleTermData(); ok {
		return t, true
	}
	if i, ok := p.iri(); ok {
		return i, true
	}
	if l, ok := p.rdfLiteral(); ok {
		return l, true
	}
	if l, ok := p.numericLiteral(); ok {
		return l, true
	}
	if l, ok := p.booleanLiteral(); ok {
		return l, true
	}
	return nil, false
}

func (p *parser) varOrIri() (NamedNodePattern, bool) {
	if v, ok := p.variable(); ok {
		return v, true
	}
	if i, ok := p.iri(); ok {
		return i, true
	}
	return nil, false
}

// variable is the grammar's Var(): VAR1 or VAR2.
func (p *parser) variable() (rdf.Variable, bool) {
	if p.pos >= len(p.in) || p.in[p.pos] != '?' && p.in[p.pos] != '$' {
		p.expect("variable")
		return rdf.Variable{}, false
	}
	i := p.pos + 1
	c, n := p.runeAt(i)
	if !isVarnameStart(c) {
		p.expect("variable")
		return rdf.Variable{}, false
	}
	i += n
	for {
		c, n := p.runeAt(i)
		if !isVarnameRest(c) {
			break
		}
		i += n
	}
	name := p.in[p.pos+1 : i]
	p.pos = i
	return rdf.NewVariableUnchecked(name), true
}

// Expressions.

func (p *parser) expression() (Expression, bool) {
	a, ok := p.conditionalAndExpression()
	if !ok {
		return nil, false
	}
	p.ws()
	for {
		save := p.pos
		if !p.lit("||") {
			break
		}
		p.ws()
		b, ok := p.conditionalAndExpression()
		if !ok {
			p.pos = save
			break
		}
		p.ws()
		a = OrExpr{a, b}
	}
	return a, true
}

func (p *parser) conditionalAndExpression() (Expression, bool) {
	a, ok := p.relationalExpression()
	if !ok {
		return nil, false
	}
	p.ws()
	for {
		save := p.pos
		if !p.lit("&&") {
			break
		}
		p.ws()
		b, ok := p.relationalExpression()
		if !ok {
			p.pos = save
			break
		}
		p.ws()
		a = AndExpr{a, b}
	}
	return a, true
}

func (p *parser) relationalExpression() (Expression, bool) {
	a, ok := p.additiveExpression()
	if !ok {
		return nil, false
	}
	p.ws()
	save := p.pos
	for _, op := range [...]string{"=", "!=", ">=", ">", "<=", "<"} {
		if !p.lit(op) {
			continue
		}
		p.ws()
		b, ok := p.additiveExpression()
		if !ok {
			p.pos = save
			break
		}
		switch op {
		case "=":
			return EqualExpr{a, b}, true
		case "!=":
			return NotExpr{EqualExpr{a, b}}, true
		case ">=":
			return GreaterOrEqualExpr{a, b}, true
		case ">":
			return GreaterExpr{a, b}, true
		case "<=":
			return LessOrEqualExpr{a, b}, true
		default:
			return LessExpr{a, b}, true
		}
	}
	if p.kw("IN") {
		p.ws()
		if l, ok := p.expressionList(); ok {
			return InExpr{a, l}, true
		}
		p.pos = save
	}
	if p.kw("NOT") {
		p.ws()
		if p.kw("IN") {
			p.ws()
			if l, ok := p.expressionList(); ok {
				return NotExpr{InExpr{a, l}}, true
			}
		}
		p.pos = save
	}
	return a, true
}

func (p *parser) additiveExpression() (Expression, bool) {
	a, ok := p.multiplicativeExpression()
	if !ok {
		return nil, false
	}
	p.ws()
	save := p.pos
	if p.lit("+") || p.lit("-") {
		op := p.in[p.pos-1]
		p.ws()
		if b, ok := p.additiveExpression(); ok {
			if op == '+' {
				return AddExpr{a, b}, true
			}
			return SubtractExpr{a, b}, true
		}
		p.pos = save
	}
	return a, true
}

func (p *parser) multiplicativeExpression() (Expression, bool) {
	a, ok := p.unaryExpression()
	if !ok {
		return nil, false
	}
	p.ws()
	save := p.pos
	if p.lit("*") || p.lit("/") {
		op := p.in[p.pos-1]
		p.ws()
		if b, ok := p.multiplicativeExpression(); ok {
			if op == '*' {
				return MultiplyExpr{a, b}, true
			}
			return DivideExpr{a, b}, true
		}
		p.pos = save
	}
	return a, true
}

func (p *parser) unaryExpression() (Expression, bool) {
	start := p.pos
	if p.lit("!") {
		p.ws()
		if e, ok := p.unaryExpression(); ok {
			return NotExpr{e}, true
		}
		p.pos = start
	}
	var sign byte
	if p.lit("!") || p.lit("+") || p.lit("-") {
		sign = p.in[p.pos-1]
	}
	p.ws()
	e, ok := p.primaryExpression()
	if !ok {
		p.pos = start
		return nil, false
	}
	switch sign {
	case '!':
		return NotExpr{e}, true
	case '+':
		return UnaryPlusExpr{e}, true
	case '-':
		return UnaryMinusExpr{e}, true
	}
	return e, true
}

func (p *parser) primaryExpression() (Expression, bool) {
	if e, ok := p.brackettedExpression(); ok {
		return e, true
	}
	if e, ok := p.exprTripleTerm(); ok {
		return e, true
	}
	if e, ok := p.iriOrFunction(); ok {
		return e, true
	}
	if v, ok := p.variable(); ok {
		return VariableExpr{v}, true
	}
	if l, ok := p.rdfLiteral(); ok {
		return LiteralExpr{l}, true
	}
	if l, ok := p.numericLiteral(); ok {
		return LiteralExpr{l}, true
	}
	if l, ok := p.booleanLiteral(); ok {
		return LiteralExpr{l}, true
	}
	return p.builtInCall()
}

func namedNodePatternExpr(n NamedNodePattern) Expression {
	if v, ok := n.(rdf.Variable); ok {
		return VariableExpr{v}
	}
	return NamedNodeExpr{n.(rdf.NamedNode)}
}

func (p *parser) exprTripleTerm() (Expression, bool) {
	start := p.pos
	if !p.lit("<<(") {
		return nil, false
	}
	p.ws()
	s, ok := p.exprTripleTermObject()
	if !ok {
		p.pos = start
		return nil, false
	}
	p.ws()
	pred, ok := p.verb()
	if !ok {
		p.pos = start
		return nil, false
	}
	p.ws()
	o, ok := p.exprTripleTermObject()
	if !ok {
		p.pos = start
		return nil, false
	}
	p.ws()
	if !p.lit(")>>") {
		p.pos = start
		return nil, false
	}
	return FunctionCallExpr{Func: FuncTriple, Args: []Expression{s, namedNodePatternExpr(pred), o}}, true
}

func (p *parser) exprTripleTermObject() (Expression, bool) {
	if e, ok := p.exprTripleTerm(); ok {
		return e, true
	}
	if i, ok := p.iri(); ok {
		return NamedNodeExpr{i}, true
	}
	if l, ok := p.rdfLiteral(); ok {
		return LiteralExpr{l}, true
	}
	if l, ok := p.numericLiteral(); ok {
		return LiteralExpr{l}, true
	}
	if l, ok := p.booleanLiteral(); ok {
		return LiteralExpr{l}, true
	}
	if v, ok := p.variable(); ok {
		return VariableExpr{v}, true
	}
	return nil, false
}

func (p *parser) brackettedExpression() (Expression, bool) {
	start := p.pos
	if !p.lit("(") {
		return nil, false
	}
	p.ws()
	e, ok := p.expression()
	if !ok {
		p.pos = start
		return nil, false
	}
	p.ws()
	if !p.lit(")") {
		p.pos = start
		return nil, false
	}
	return e, true
}

// callArgs parses `i(name) _ "(" _ a _ "," _ b ... _ ")"` with n
// expressions.
func (p *parser) callArgs(name string, n int) ([]Expression, bool) {
	start := p.pos
	if !p.kw(name) {
		return nil, false
	}
	p.ws()
	if !p.lit("(") {
		p.pos = start
		return nil, false
	}
	p.ws()
	args := make([]Expression, 0, n)
	for i := 0; i < n; i++ {
		if i > 0 {
			if !p.lit(",") {
				p.pos = start
				return nil, false
			}
			p.ws()
		}
		e, ok := p.expression()
		if !ok {
			p.pos = start
			return nil, false
		}
		p.ws()
		args = append(args, e)
	}
	if !p.lit(")") {
		p.pos = start
		return nil, false
	}
	return args, true
}

// call is callArgs for a built-in function.
func (p *parser) call(name string, n int, f BuiltinFunction) (Expression, bool) {
	args, ok := p.callArgs(name, n)
	if !ok {
		return nil, false
	}
	return FunctionCallExpr{Func: f, Args: args}, true
}

// callNil is `i(name) _ NIL()`.
func (p *parser) callNil(name string, f BuiltinFunction) (Expression, bool) {
	start := p.pos
	if !p.kw(name) {
		return nil, false
	}
	p.ws()
	if !p.nil() {
		p.pos = start
		return nil, false
	}
	return FunctionCallExpr{Func: f, Args: []Expression{}}, true
}

func (p *parser) builtInCall() (Expression, bool) {
	start := p.pos
	if a, ok := p.aggregate(); ok {
		v, err := p.newAggregation(a)
		if err == nil {
			return VariableExpr{v}, true
		}
		p.reject(err.Error())
		p.pos = start
	}
	type simple struct {
		name string
		n    int
		f    BuiltinFunction
	}
	try := func(list ...simple) (Expression, bool) {
		for _, s := range list {
			if e, ok := p.call(s.name, s.n, s.f); ok {
				return e, true
			}
		}
		return nil, false
	}
	if e, ok := try(
		simple{"STR", 1, FuncStr},
		simple{"LANG", 1, FuncLang},
		simple{"LANGMATCHES", 2, FuncLangMatches},
		simple{"LANGDIR", 1, FuncLangDir},
		simple{"DATATYPE", 1, FuncDatatype},
	); ok {
		return e, true
	}
	if p.kw("BOUND") {
		p.ws()
		if p.lit("(") {
			p.ws()
			if v, ok := p.variable(); ok {
				p.ws()
				if p.lit(")") {
					return BoundExpr{v}, true
				}
			}
		}
		p.pos = start
	}
	if e, ok := try(
		simple{"IRI", 1, FuncIRI},
		simple{"URI", 1, FuncIRI},
		simple{"BNODE", 1, FuncBNode},
	); ok {
		return e, true
	}
	if p.kw("BNODE") {
		if p.nil() {
			return FunctionCallExpr{Func: FuncBNode, Args: []Expression{}}, true
		}
		p.pos = start
	}
	if e, ok := p.callNil("RAND", FuncRand); ok {
		return e, true
	}
	if e, ok := try(
		simple{"ABS", 1, FuncAbs},
		simple{"CEIL", 1, FuncCeil},
		simple{"FLOOR", 1, FuncFloor},
		simple{"ROUND", 1, FuncRound},
	); ok {
		return e, true
	}
	if p.kw("CONCAT") {
		if l, ok := p.expressionList(); ok {
			return FunctionCallExpr{Func: FuncConcat, Args: l}, true
		}
		p.pos = start
	}
	if e, ok := try(
		simple{"SUBSTR", 3, FuncSubStr},
		simple{"SUBSTR", 2, FuncSubStr},
		simple{"STRLEN", 1, FuncStrLen},
		simple{"REPLACE", 4, FuncReplace},
		simple{"REPLACE", 3, FuncReplace},
		simple{"UCASE", 1, FuncUCase},
		simple{"LCASE", 1, FuncLCase},
		simple{"ENCODE_FOR_URI", 1, FuncEncodeForURI},
		simple{"CONTAINS", 2, FuncContains},
		simple{"STRSTARTS", 2, FuncStrStarts},
		simple{"STRENDS", 2, FuncStrEnds},
		simple{"STRBEFORE", 2, FuncStrBefore},
		simple{"STRAFTER", 2, FuncStrAfter},
		simple{"YEAR", 1, FuncYear},
		simple{"MONTH", 1, FuncMonth},
		simple{"DAY", 1, FuncDay},
		simple{"HOURS", 1, FuncHours},
		simple{"MINUTES", 1, FuncMinutes},
		simple{"SECONDS", 1, FuncSeconds},
		simple{"TIMEZONE", 1, FuncTimezone},
		simple{"TZ", 1, FuncTz},
	); ok {
		return e, true
	}
	if e, ok := p.callNil("NOW", FuncNow); ok {
		return e, true
	}
	if e, ok := p.callNil("UUID", FuncUUID); ok {
		return e, true
	}
	if e, ok := p.callNil("STRUUID", FuncStrUUID); ok {
		return e, true
	}
	if e, ok := try(
		simple{"MD5", 1, FuncMD5},
		simple{"SHA1", 1, FuncSHA1},
		simple{"SHA256", 1, FuncSHA256},
		simple{"SHA384", 1, FuncSHA384},
		simple{"SHA512", 1, FuncSHA512},
	); ok {
		return e, true
	}
	if p.kw("COALESCE") {
		if l, ok := p.expressionList(); ok {
			return CoalesceExpr{l}, true
		}
		p.pos = start
	}
	if args, ok := p.callArgs("IF", 3); ok {
		return IfExpr{args[0], args[1], args[2]}, true
	}
	if e, ok := try(
		simple{"STRLANG", 2, FuncStrLang},
		simple{"STRLANGDIR", 3, FuncStrLangDir},
		simple{"STRDT", 2, FuncStrDt},
	); ok {
		return e, true
	}
	if args, ok := p.callArgs("sameTerm", 2); ok {
		return SameTermExpr{args[0], args[1]}, true
	}
	if e, ok := try(
		simple{"isIRI", 1, FuncIsIRI},
		simple{"isURI", 1, FuncIsIRI},
		simple{"isBLANK", 1, FuncIsBlank},
		simple{"isLITERAL", 1, FuncIsLiteral},
		simple{"isNUMERIC", 1, FuncIsNumeric},
		simple{"hasLang", 1, FuncHasLang},
		simple{"hasLangDir", 1, FuncHasLangDir},
		simple{"REGEX", 3, FuncRegex},
		simple{"REGEX", 2, FuncRegex},
	); ok {
		return e, true
	}
	if g, ok := p.keywordGroup("EXISTS"); ok {
		return ExistsExpr{g}, true
	}
	if p.kw("NOT") {
		p.ws()
		if g, ok := p.keywordGroup("EXISTS"); ok {
			return NotExpr{ExistsExpr{g}}, true
		}
		p.pos = start
	}
	if e, ok := p.tripleFunction(); ok {
		return e, true
	}
	if e, ok := try(
		simple{"SUBJECT", 1, FuncSubject},
		simple{"PREDICATE", 1, FuncPredicate},
		simple{"OBJECT", 1, FuncObject},
		simple{"isTriple", 1, FuncIsTriple},
	); ok {
		return e, true
	}
	// ADJUST needs sep-0002, which spargebra is built without: parse it
	// for the side effects, then fail.
	if _, ok := p.callArgs("ADJUST", 2); ok {
		p.reject("The ADJUST function is only available in SPARQL-dev SEP 0002")
		p.pos = start
	}
	return nil, false
}

// tripleFunction is
// `i("TRIPLE") _ "(" _ Expression() _ "," _ Expression() "," _ Expression() ")"`.
func (p *parser) tripleFunction() (Expression, bool) {
	start := p.pos
	if !p.kw("TRIPLE") {
		return nil, false
	}
	p.ws()
	if p.lit("(") {
		p.ws()
		if s, ok := p.expression(); ok {
			p.ws()
			if p.lit(",") {
				p.ws()
				if pr, ok := p.expression(); ok {
					if p.lit(",") {
						p.ws()
						if o, ok := p.expression(); ok {
							if p.lit(")") {
								return FunctionCallExpr{Func: FuncTriple, Args: []Expression{s, pr, o}}, true
							}
						}
					}
				}
			}
		}
	}
	p.pos = start
	return nil, false
}

// newAggregation is ParserState::new_aggregation.
func (p *parser) newAggregation(a AggregateExpression) (rdf.Variable, error) {
	n := len(p.aggregates)
	if n == 0 {
		return rdf.Variable{}, errors.New("Unexpected aggregate")
	}
	for _, g := range p.aggregates[n-1] {
		if reflect.DeepEqual(g.Aggregate, a) {
			return g.Var, nil
		}
	}
	v := newVariable()
	p.aggregates[n-1] = append(p.aggregates[n-1], GroupAggregate{Var: v, Aggregate: a})
	return v, nil
}

func (p *parser) aggregate() (AggregateExpression, bool) {
	start := p.pos
	// open parses `i(name) _ "(" _`.
	open := func(name string) bool {
		p.pos = start
		if !p.kw(name) {
			return false
		}
		p.ws()
		if !p.lit("(") {
			return false
		}
		p.ws()
		return true
	}
	// distinct parses `i("DISTINCT") _`.
	distinct := func() bool {
		if !p.kw("DISTINCT") {
			return false
		}
		p.ws()
		return true
	}
	// exprClose parses `Expression() _ ")"`.
	exprClose := func() (Expression, bool) {
		e, ok := p.expression()
		if !ok {
			return nil, false
		}
		p.ws()
		if !p.lit(")") {
			return nil, false
		}
		return e, true
	}
	star := func() bool {
		if !p.lit("*") {
			return false
		}
		p.ws()
		return p.lit(")")
	}
	if open("COUNT") && distinct() && star() {
		return CountSolutions{Distinct: true}, true
	}
	if open("COUNT") && distinct() {
		if e, ok := exprClose(); ok {
			return AggregateCall{Func: AggregateFunction{Kind: AggCount}, Expr: e, Distinct: true}, true
		}
	}
	if open("COUNT") && star() {
		return CountSolutions{}, true
	}
	if open("COUNT") {
		if e, ok := exprClose(); ok {
			return AggregateCall{Func: AggregateFunction{Kind: AggCount}, Expr: e}, true
		}
	}
	for _, f := range [...]struct {
		name string
		kind AggregateKind
	}{{"SUM", AggSum}, {"MIN", AggMin}, {"MAX", AggMax}, {"AVG", AggAvg}, {"SAMPLE", AggSample}} {
		if open(f.name) && distinct() {
			if e, ok := exprClose(); ok {
				return AggregateCall{Func: AggregateFunction{Kind: f.kind}, Expr: e, Distinct: true}, true
			}
		}
		if open(f.name) {
			if e, ok := exprClose(); ok {
				return AggregateCall{Func: AggregateFunction{Kind: f.kind}, Expr: e}, true
			}
		}
	}
	// separator parses `";" _ i("SEPARATOR") _ "=" _ String() _ ")"` after
	// `Expression() _`.
	separator := func() (string, bool) {
		if !p.lit(";") {
			return "", false
		}
		p.ws()
		if !p.kw("SEPARATOR") {
			return "", false
		}
		p.ws()
		if !p.lit("=") {
			return "", false
		}
		p.ws()
		s, ok := p.string()
		if !ok {
			return "", false
		}
		p.ws()
		if !p.lit(")") {
			return "", false
		}
		return s, true
	}
	for _, d := range [...]bool{true, false} {
		if open("GROUP_CONCAT") && (!d || distinct()) {
			if e, ok := p.expression(); ok {
				p.ws()
				if s, ok := separator(); ok {
					return AggregateCall{Func: AggregateFunction{Kind: AggGroupConcat, Separator: &s}, Expr: e, Distinct: d}, true
				}
			}
		}
		if open("GROUP_CONCAT") && (!d || distinct()) {
			if e, ok := exprClose(); ok {
				return AggregateCall{Func: AggregateFunction{Kind: AggGroupConcat}, Expr: e, Distinct: d}, true
			}
		}
	}
	// Custom aggregate functions: spargebra's parser is used without any
	// registered, so these alternatives parse and then always fail.
	for _, d := range [...]bool{true, false} {
		p.pos = start
		if _, ok := p.iri(); ok {
			p.ws()
			if p.lit("(") {
				p.ws()
				if !d || distinct() {
					if _, ok := exprClose(); ok {
						p.reject("This custom function is a regular function and not an aggregate function")
					}
				}
			}
		}
	}
	p.pos = start
	return nil, false
}

func (p *parser) iriOrFunction() (Expression, bool) {
	i, ok := p.iri()
	if !ok {
		return nil, false
	}
	p.ws()
	if args, ok := p.argList(); ok {
		return FunctionCallExpr{Func: CustomFunction{i}, Args: args}, true
	}
	return NamedNodeExpr{i}, true
}

// Literals.

func (p *parser) rdfLiteral() (rdf.Literal, bool) {
	start := p.pos
	value, ok := p.string()
	if !ok {
		return rdf.Literal{}, false
	}
	afterString := p.pos
	p.ws()
	if p.lit("^^") {
		p.ws()
		if dt, ok := p.iri(); ok {
			return rdf.NewTypedLiteral(value, dt), true
		}
	}
	p.pos = afterString
	p.ws()
	if lang, dir, ok := p.langDir(); ok {
		if dir != rdf.NoDirection {
			return rdf.NewDirectionalLanguageTaggedLiteralUnchecked(value, lang, dir), true
		}
		return rdf.NewLanguageTaggedLiteralUnchecked(value, lang), true
	}
	p.pos = afterString
	_ = start
	return rdf.NewSimpleLiteral(value), true
}

func isASCIILetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// langDir is LANGDIR: the tag, lower-cased and checked, and the direction.
func (p *parser) langDir() (string, rdf.BaseDirection, bool) {
	start := p.pos
	if !p.lit("@") {
		return "", 0, false
	}
	i := p.pos
	for i < len(p.in) && isASCIILetter(p.in[i]) {
		i++
	}
	if i == p.pos {
		p.expect("language tag")
		p.pos = start
		return "", 0, false
	}
	for i < len(p.in) && p.in[i] == '-' {
		j := i + 1
		for j < len(p.in) && (isASCIILetter(p.in[j]) || isDigit(p.in[j])) {
			j++
		}
		if j == i+1 {
			break
		}
		i = j
	}
	tag := p.in[p.pos:i]
	dirStart := i
	if strings.HasPrefix(p.in[i:], "--") {
		j := i + 2
		for j < len(p.in) && isASCIILetter(p.in[j]) {
			j++
		}
		if j > i+2 {
			i = j
		}
	}
	dir := p.in[dirStart:i]
	tag = strings.ToLower(tag)
	if _, err := langtag.Parse(tag); err != nil {
		p.reject("language tag parsing failed")
		p.pos = start
		return "", 0, false
	}
	var d rdf.BaseDirection
	switch dir {
	case "":
	case "--ltr":
		d = rdf.LTR
	case "--rtl":
		d = rdf.RTL
	default:
		p.reject("the only base directions allowed are 'rtl' and 'ltr'")
		p.pos = start
		return "", 0, false
	}
	p.pos = i
	return tag, d, true
}

// scanInteger returns the end of INTEGER at i, or -1.
func scanInteger(s string, i int) int {
	j := i
	for j < len(s) && isDigit(s[j]) {
		j++
	}
	if j == i {
		return -1
	}
	return j
}

// scanDecimal returns the end of DECIMAL at i, or -1.
func scanDecimal(s string, i int) int {
	j := i
	for j < len(s) && isDigit(s[j]) {
		j++
	}
	if j >= len(s) || s[j] != '.' {
		return -1
	}
	return scanInteger(s, j+1)
}

// scanDouble returns the end of DOUBLE at i, or -1.
func scanDouble(s string, i int) int {
	var j int
	if k := scanInteger(s, i); k >= 0 && k < len(s) && s[k] == '.' {
		j = k + 1
		for j < len(s) && isDigit(s[j]) {
			j++
		}
	} else if i < len(s) && s[i] == '.' && scanInteger(s, i+1) >= 0 {
		j = scanInteger(s, i+1)
	} else if k >= 0 {
		j = k
	} else {
		return -1
	}
	// EXPONENT
	if j >= len(s) || s[j] != 'e' && s[j] != 'E' {
		return -1
	}
	j++
	if j < len(s) && (s[j] == '+' || s[j] == '-') {
		j++
	}
	return scanInteger(s, j)
}

func (p *parser) numericLiteral() (rdf.Literal, bool) {
	// NumericLiteralUnsigned
	if l, ok := p.unsignedNumber(p.pos, p.pos); ok {
		return l, true
	}
	// NumericLiteralPositive and NumericLiteralNegative: the sign, then
	// `_`, which the lexical form keeps.
	for _, sign := range [...]byte{'+', '-'} {
		if p.pos < len(p.in) && p.in[p.pos] == sign {
			start := p.pos
			p.pos++
			p.ws()
			at := p.pos
			p.pos = start
			if l, ok := p.unsignedNumber(start, at); ok {
				return l, true
			}
		}
	}
	p.expect("number")
	return rdf.Literal{}, false
}

// unsignedNumber matches DOUBLE / DECIMAL / INTEGER at position at; the
// lexical form starts at start.
func (p *parser) unsignedNumber(start, at int) (rdf.Literal, bool) {
	if j := scanDouble(p.in, at); j >= 0 {
		p.pos = j
		return rdf.NewTypedLiteral(p.in[start:j], rdf.XSDDouble), true
	}
	if j := scanDecimal(p.in, at); j >= 0 {
		p.pos = j
		return rdf.NewTypedLiteral(p.in[start:j], rdf.XSDDecimal), true
	}
	if j := scanInteger(p.in, at); j >= 0 {
		p.pos = j
		return rdf.NewTypedLiteral(p.in[start:j], rdf.XSDInteger), true
	}
	return rdf.Literal{}, false
}

func (p *parser) booleanLiteral() (rdf.Literal, bool) {
	if p.lit("true") {
		return rdf.NewTypedLiteral("true", rdf.XSDBoolean), true
	}
	if p.lit("false") {
		return rdf.NewTypedLiteral("false", rdf.XSDBoolean), true
	}
	return rdf.Literal{}, false
}

// string is the grammar's String().
func (p *parser) string() (string, bool) {
	if s, ok := p.stringLiteralLong('\''); ok {
		return s, true
	}
	if s, ok := p.stringLiteralLong('"'); ok {
		return s, true
	}
	if s, ok := p.stringLiteralShort('\''); ok {
		return s, true
	}
	return p.stringLiteralShort('"')
}

// escapeAt returns the length of ECHAR or UCHAR at i, or 0.
func escapeAt(s string, i int) int {
	if i+1 >= len(s) || s[i] != '\\' {
		return 0
	}
	switch s[i+1] {
	case 't', 'b', 'n', 'r', 'f', '"', '\'', '\\':
		return 2
	case 'u', 'U':
		n := 4
		if s[i+1] == 'U' {
			n = 8
		}
		if i+2+n > len(s) {
			return 0
		}
		for k := i + 2; k < i+2+n; k++ {
			if !isHex(s[k]) {
				return 0
			}
		}
		return 2 + n
	}
	return 0
}

// stringLiteralShort is STRING_LITERAL1 (q = '\”) or STRING_LITERAL2.
func (p *parser) stringLiteralShort(q byte) (string, bool) {
	start := p.pos
	if p.pos >= len(p.in) || p.in[p.pos] != q {
		p.expect("string")
		return "", false
	}
	i := p.pos + 1
	for i < len(p.in) {
		c := p.in[i]
		if c == '\\' {
			n := escapeAt(p.in, i)
			if n == 0 {
				break
			}
			i += n
			continue
		}
		if c == q || c == '\n' || c == '\r' {
			break
		}
		_, n := p.runeAt(i)
		i += n
	}
	if i >= len(p.in) || p.in[i] != q {
		p.pos = i
		p.expect(string(q))
		p.pos = start
		return "", false
	}
	s, err := unescapeString(p.in[start+1 : i])
	if err != nil {
		p.reject(err.Error())
		return "", false
	}
	p.pos = i + 1
	return s, true
}

// stringLiteralLong is STRING_LITERAL_LONG1 (q = '\”) or
// STRING_LITERAL_LONG2.
func (p *parser) stringLiteralLong(q byte) (string, bool) {
	start := p.pos
	qqq := string([]byte{q, q, q})
	if !strings.HasPrefix(p.in[p.pos:], qqq) {
		p.expect("string")
		return "", false
	}
	i := p.pos + 3
	for {
		j := i
		// ("''" / "'")?
		if j+1 < len(p.in) && p.in[j] == q && p.in[j+1] == q {
			j += 2
		} else if j < len(p.in) && p.in[j] == q {
			j++
		}
		if j >= len(p.in) || p.in[j] == q {
			break
		}
		if p.in[j] == '\\' {
			n := escapeAt(p.in, j)
			if n == 0 {
				break
			}
			i = j + n
			continue
		}
		_, n := p.runeAt(j)
		i = j + n
	}
	if !strings.HasPrefix(p.in[i:], qqq) {
		p.pos = i
		p.expect(qqq)
		p.pos = start
		return "", false
	}
	s, err := unescapeString(p.in[start+3 : i])
	if err != nil {
		p.reject(err.Error())
		return "", false
	}
	p.pos = i + 3
	return s, true
}

// IRIs and names.

func (p *parser) parseIRI(s string) (iri.IRI, error) {
	if p.base != nil {
		return p.base.Resolve(s)
	}
	return iri.Parse(s)
}

func (p *parser) iri() (rdf.NamedNode, bool) {
	if i, ok := p.iriRef(); ok {
		return rdf.NewNamedNodeUnchecked(i.String()), true
	}
	if s, ok := p.prefixedName(); ok {
		return rdf.NewNamedNodeUnchecked(s), true
	}
	return rdf.NamedNode{}, false
}

func (p *parser) iriRef() (iri.IRI, bool) {
	start := p.pos
	if !p.lit("<") {
		return iri.IRI{}, false
	}
	end := strings.IndexByte(p.in[p.pos:], '>')
	if end < 0 {
		p.pos = len(p.in)
		p.expect(">")
		p.pos = start
		return iri.IRI{}, false
	}
	raw := p.in[p.pos : p.pos+end]
	s, err := unescapeIRIRef(raw)
	if err != nil {
		p.reject(err.Error())
		p.pos = start
		return iri.IRI{}, false
	}
	i, err := p.parseIRI(s)
	if err != nil {
		p.reject("IRI parsing failed")
		p.pos = start
		return iri.IRI{}, false
	}
	p.pos += end + 1
	return i, true
}

// scanPNPrefix returns the end of PN_PREFIX at i, or i if there is none.
func (p *parser) scanPNPrefix(i int) int {
	c, n := p.runeAt(i)
	if !isPNCharsBase(c) {
		return i
	}
	return p.scanPNCharsTail(i + n)
}

// scanPNCharsTail matches `PN_CHARS()* ("."+ PN_CHARS()+)*` at i.
func (p *parser) scanPNCharsTail(i int) int {
	for {
		c, n := p.runeAt(i)
		if !isPNChars(c) {
			break
		}
		i += n
	}
	for {
		j := i
		for j < len(p.in) && p.in[j] == '.' {
			j++
		}
		if j == i {
			return i
		}
		c, n := p.runeAt(j)
		if !isPNChars(c) {
			return i
		}
		j += n
		for {
			c, n := p.runeAt(j)
			if !isPNChars(c) {
				break
			}
			j += n
		}
		i = j
	}
}

func (p *parser) pnameNS() (string, bool) {
	end := p.scanPNPrefix(p.pos)
	if end >= len(p.in) || p.in[end] != ':' {
		p.expect("prefixed name")
		return "", false
	}
	ns := p.in[p.pos:end]
	p.pos = end + 1
	return ns, true
}

// plxAt returns the length of PLX at i, or 0.
func (p *parser) plxAt(i int) int {
	if i >= len(p.in) {
		return 0
	}
	switch p.in[i] {
	case '%':
		if i+2 < len(p.in) && isHex(p.in[i+1]) && isHex(p.in[i+2]) {
			return 3
		}
	case '\\':
		if i+1 < len(p.in) && isPNLocalEsc(p.in[i+1]) {
			return 2
		}
	}
	return 0
}

// pnLocalCharAt returns the length of `PN_CHARS() / [':'] / PLX()` at i,
// or 0.
func (p *parser) pnLocalCharAt(i int) int {
	c, n := p.runeAt(i)
	if isPNChars(c) || c == ':' {
		return n
	}
	return p.plxAt(i)
}

// scanPNLocal returns the end of PN_LOCAL at i, or i if there is none.
func (p *parser) scanPNLocal(i int) int {
	c, n := p.runeAt(i)
	switch {
	case isPNCharsU(c) || c == ':' || c >= '0' && c <= '9':
	default:
		n = p.plxAt(i)
		if n == 0 {
			return i
		}
	}
	i += n
	for {
		n := p.pnLocalCharAt(i)
		if n == 0 {
			break
		}
		i += n
	}
	// (['.']+ (PN_CHARS() / [':'] / PLX())+)?
	j := i
	for j < len(p.in) && p.in[j] == '.' {
		j++
	}
	if j == i {
		return i
	}
	n = p.pnLocalCharAt(j)
	if n == 0 {
		return i
	}
	j += n
	for {
		n := p.pnLocalCharAt(j)
		if n == 0 {
			break
		}
		j += n
	}
	return j
}

func (p *parser) pnameLN() (string, bool) {
	start := p.pos
	ns, ok := p.pnameNS()
	if !ok {
		return "", false
	}
	end := p.scanPNLocal(p.pos)
	if end == p.pos {
		p.expect("local name")
		p.pos = start
		return "", false
	}
	local := p.in[p.pos:end]
	base, ok := p.prefixes[ns]
	if !ok {
		p.reject("Prefix not found")
		p.pos = start
		return "", false
	}
	s := base + strings.ReplaceAll(local, `\`, "")
	if _, err := iri.Parse(s); err != nil {
		p.reject("IRI parsing failed")
		p.pos = start
		return "", false
	}
	p.pos = end
	return s, true
}

func (p *parser) prefixedName() (string, bool) {
	if s, ok := p.pnameLN(); ok {
		return s, true
	}
	start := p.pos
	ns, ok := p.pnameNS()
	if !ok {
		return "", false
	}
	s, ok := p.prefixes[ns]
	if !ok {
		p.reject("Prefix not found")
		p.pos = start
		return "", false
	}
	if _, err := iri.Parse(s); err != nil {
		p.reject("prefix IRI parsing failed")
		p.pos = start
		return "", false
	}
	return s, true
}

func (p *parser) blankNode() (TermPattern, bool) {
	start := p.pos
	if p.lit("_:") {
		c, n := p.runeAt(p.pos)
		if c >= '0' && c <= '9' || isPNCharsU(c) {
			end := p.scanPNCharsTail(p.pos + n)
			id := p.in[p.pos:end]
			if _, used := p.usedBnodes[id]; used {
				p.reject("Already used blank node id")
				p.pos = start
				return nil, false
			}
			p.currentBnodes[id] = struct{}{}
			p.pos = end
			return rdf.NewBlankNodeUnchecked(id), true
		}
		p.pos = start
	}
	if p.anon() {
		return newBlankNode(), true
	}
	return nil, false
}

// nil is NIL: "(" WS()* ")".
func (p *parser) nil() bool {
	start := p.pos
	if !p.lit("(") {
		return false
	}
	p.wsOnly()
	if !p.lit(")") {
		p.pos = start
		return false
	}
	return true
}

// anon is ANON: "[" WS()* "]".
func (p *parser) anon() bool {
	start := p.pos
	if !p.lit("[") {
		return false
	}
	p.wsOnly()
	if !p.lit("]") {
		p.pos = start
		return false
	}
	return true
}
