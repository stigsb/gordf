package sparql

import (
	"fmt"
	"strconv"

	"github.com/stigsb/gordf/rdf"
)

// Port of spargebra's algebra.rs: the SPARQL algebra and its Display
// output. String on every type here returns exactly the bytes spargebra's
// Display impl writes.
//
// divergence: spargebra's enums are Go interfaces with one struct per
// variant. Variant names get a suffix (Expr, Path) where they would clash.

// PropertyPathExpression is a property path: one of [PathNamedNode],
// [PathReverse], [PathSequence], [PathAlternative], [PathZeroOrMore],
// [PathOneOrMore], [PathZeroOrOne] or [PathNegatedPropertySet].
type PropertyPathExpression interface {
	fmt.Stringer
	appendTo(dst []byte) []byte
	isPath()
}

// PathNamedNode is a path of a single IRI.
type PathNamedNode struct{ IRI rdf.NamedNode }

// PathReverse is ^path.
type PathReverse struct{ Path PropertyPathExpression }

// PathSequence is left / right.
type PathSequence struct{ Left, Right PropertyPathExpression }

// PathAlternative is left | right.
type PathAlternative struct{ Left, Right PropertyPathExpression }

// PathZeroOrMore is path*.
type PathZeroOrMore struct{ Path PropertyPathExpression }

// PathOneOrMore is path+.
type PathOneOrMore struct{ Path PropertyPathExpression }

// PathZeroOrOne is path?.
type PathZeroOrOne struct{ Path PropertyPathExpression }

// PathNegatedPropertySet is !(iri | ...).
type PathNegatedPropertySet struct{ IRIs []rdf.NamedNode }

func (PathNamedNode) isPath()          {}
func (PathReverse) isPath()            {}
func (PathSequence) isPath()           {}
func (PathAlternative) isPath()        {}
func (PathZeroOrMore) isPath()         {}
func (PathOneOrMore) isPath()          {}
func (PathZeroOrOne) isPath()          {}
func (PathNegatedPropertySet) isPath() {}

func (p PathNamedNode) String() string          { return string(p.appendTo(nil)) }
func (p PathReverse) String() string            { return string(p.appendTo(nil)) }
func (p PathSequence) String() string           { return string(p.appendTo(nil)) }
func (p PathAlternative) String() string        { return string(p.appendTo(nil)) }
func (p PathZeroOrMore) String() string         { return string(p.appendTo(nil)) }
func (p PathOneOrMore) String() string          { return string(p.appendTo(nil)) }
func (p PathZeroOrOne) String() string          { return string(p.appendTo(nil)) }
func (p PathNegatedPropertySet) String() string { return string(p.appendTo(nil)) }

func (p PathNamedNode) appendTo(dst []byte) []byte { return p.IRI.AppendTo(dst) }

func (p PathReverse) appendTo(dst []byte) []byte {
	dst = append(dst, "^("...)
	dst = p.Path.appendTo(dst)
	return append(dst, ')')
}

func (p PathSequence) appendTo(dst []byte) []byte {
	dst = append(dst, '(')
	dst = p.Left.appendTo(dst)
	dst = append(dst, " / "...)
	dst = p.Right.appendTo(dst)
	return append(dst, ')')
}

func (p PathAlternative) appendTo(dst []byte) []byte {
	dst = append(dst, '(')
	dst = p.Left.appendTo(dst)
	dst = append(dst, " | "...)
	dst = p.Right.appendTo(dst)
	return append(dst, ')')
}

func (p PathZeroOrMore) appendTo(dst []byte) []byte {
	dst = append(dst, '(')
	dst = p.Path.appendTo(dst)
	return append(dst, ")*"...)
}

func (p PathOneOrMore) appendTo(dst []byte) []byte {
	dst = append(dst, '(')
	dst = p.Path.appendTo(dst)
	return append(dst, ")+"...)
}

func (p PathZeroOrOne) appendTo(dst []byte) []byte {
	dst = append(dst, '(')
	dst = p.Path.appendTo(dst)
	return append(dst, ")?"...)
}

func (p PathNegatedPropertySet) appendTo(dst []byte) []byte {
	dst = append(dst, "!("...)
	for i, c := range p.IRIs {
		if i > 0 {
			dst = append(dst, " | "...)
		}
		dst = c.AppendTo(dst)
	}
	return append(dst, ')')
}

// Expression is a SPARQL expression.
type Expression interface {
	fmt.Stringer
	appendTo(dst []byte) []byte
	isExpression()
}

// NamedNodeExpr is an IRI used as an expression.
type NamedNodeExpr struct{ IRI rdf.NamedNode }

// LiteralExpr is a literal used as an expression.
type LiteralExpr struct{ Literal rdf.Literal }

// VariableExpr is a variable used as an expression.
type VariableExpr struct{ Var rdf.Variable }

// OrExpr is left || right.
type OrExpr struct{ Left, Right Expression }

// AndExpr is left && right.
type AndExpr struct{ Left, Right Expression }

// EqualExpr is left = right.
type EqualExpr struct{ Left, Right Expression }

// SameTermExpr is sameTerm(left, right).
type SameTermExpr struct{ Left, Right Expression }

// GreaterExpr is left > right.
type GreaterExpr struct{ Left, Right Expression }

// GreaterOrEqualExpr is left >= right.
type GreaterOrEqualExpr struct{ Left, Right Expression }

// LessExpr is left < right.
type LessExpr struct{ Left, Right Expression }

// LessOrEqualExpr is left <= right.
type LessOrEqualExpr struct{ Left, Right Expression }

// InExpr is expr IN (list...).
type InExpr struct {
	Expr Expression
	List []Expression
}

// AddExpr is left + right.
type AddExpr struct{ Left, Right Expression }

// SubtractExpr is left - right.
type SubtractExpr struct{ Left, Right Expression }

// MultiplyExpr is left * right.
type MultiplyExpr struct{ Left, Right Expression }

// DivideExpr is left / right.
type DivideExpr struct{ Left, Right Expression }

// UnaryPlusExpr is +expr.
type UnaryPlusExpr struct{ Expr Expression }

// UnaryMinusExpr is -expr.
type UnaryMinusExpr struct{ Expr Expression }

// NotExpr is !expr.
type NotExpr struct{ Expr Expression }

// ExistsExpr is EXISTS { pattern }.
type ExistsExpr struct{ Pattern GraphPattern }

// BoundExpr is BOUND(var).
type BoundExpr struct{ Var rdf.Variable }

// IfExpr is IF(cond, then, else).
type IfExpr struct{ Cond, Then, Else Expression }

// CoalesceExpr is COALESCE(args...).
type CoalesceExpr struct{ Args []Expression }

// FunctionCallExpr is a call of a built-in or custom function.
type FunctionCallExpr struct {
	Func Function
	Args []Expression
}

func (NamedNodeExpr) isExpression()      {}
func (LiteralExpr) isExpression()        {}
func (VariableExpr) isExpression()       {}
func (OrExpr) isExpression()             {}
func (AndExpr) isExpression()            {}
func (EqualExpr) isExpression()          {}
func (SameTermExpr) isExpression()       {}
func (GreaterExpr) isExpression()        {}
func (GreaterOrEqualExpr) isExpression() {}
func (LessExpr) isExpression()           {}
func (LessOrEqualExpr) isExpression()    {}
func (InExpr) isExpression()             {}
func (AddExpr) isExpression()            {}
func (SubtractExpr) isExpression()       {}
func (MultiplyExpr) isExpression()       {}
func (DivideExpr) isExpression()         {}
func (UnaryPlusExpr) isExpression()      {}
func (UnaryMinusExpr) isExpression()     {}
func (NotExpr) isExpression()            {}
func (ExistsExpr) isExpression()         {}
func (BoundExpr) isExpression()          {}
func (IfExpr) isExpression()             {}
func (CoalesceExpr) isExpression()       {}
func (FunctionCallExpr) isExpression()   {}

func (e NamedNodeExpr) String() string      { return string(e.appendTo(nil)) }
func (e LiteralExpr) String() string        { return string(e.appendTo(nil)) }
func (e VariableExpr) String() string       { return string(e.appendTo(nil)) }
func (e OrExpr) String() string             { return string(e.appendTo(nil)) }
func (e AndExpr) String() string            { return string(e.appendTo(nil)) }
func (e EqualExpr) String() string          { return string(e.appendTo(nil)) }
func (e SameTermExpr) String() string       { return string(e.appendTo(nil)) }
func (e GreaterExpr) String() string        { return string(e.appendTo(nil)) }
func (e GreaterOrEqualExpr) String() string { return string(e.appendTo(nil)) }
func (e LessExpr) String() string           { return string(e.appendTo(nil)) }
func (e LessOrEqualExpr) String() string    { return string(e.appendTo(nil)) }
func (e InExpr) String() string             { return string(e.appendTo(nil)) }
func (e AddExpr) String() string            { return string(e.appendTo(nil)) }
func (e SubtractExpr) String() string       { return string(e.appendTo(nil)) }
func (e MultiplyExpr) String() string       { return string(e.appendTo(nil)) }
func (e DivideExpr) String() string         { return string(e.appendTo(nil)) }
func (e UnaryPlusExpr) String() string      { return string(e.appendTo(nil)) }
func (e UnaryMinusExpr) String() string     { return string(e.appendTo(nil)) }
func (e NotExpr) String() string            { return string(e.appendTo(nil)) }
func (e ExistsExpr) String() string         { return string(e.appendTo(nil)) }
func (e BoundExpr) String() string          { return string(e.appendTo(nil)) }
func (e IfExpr) String() string             { return string(e.appendTo(nil)) }
func (e CoalesceExpr) String() string       { return string(e.appendTo(nil)) }
func (e FunctionCallExpr) String() string   { return string(e.appendTo(nil)) }

func (e NamedNodeExpr) appendTo(dst []byte) []byte { return e.IRI.AppendTo(dst) }
func (e LiteralExpr) appendTo(dst []byte) []byte   { return e.Literal.AppendTo(dst) }
func (e VariableExpr) appendTo(dst []byte) []byte  { return appendVariable(dst, e.Var) }

func appendParenBinary(dst []byte, l Expression, op string, r Expression) []byte {
	dst = append(dst, '(')
	dst = l.appendTo(dst)
	dst = append(dst, op...)
	dst = r.appendTo(dst)
	return append(dst, ')')
}

func appendBinary(dst []byte, l Expression, op string, r Expression) []byte {
	dst = l.appendTo(dst)
	dst = append(dst, op...)
	return r.appendTo(dst)
}

func (e OrExpr) appendTo(dst []byte) []byte    { return appendParenBinary(dst, e.Left, " || ", e.Right) }
func (e AndExpr) appendTo(dst []byte) []byte   { return appendParenBinary(dst, e.Left, " && ", e.Right) }
func (e EqualExpr) appendTo(dst []byte) []byte { return appendParenBinary(dst, e.Left, " = ", e.Right) }

func (e SameTermExpr) appendTo(dst []byte) []byte {
	dst = append(dst, "sameTerm("...)
	dst = e.Left.appendTo(dst)
	dst = append(dst, ", "...)
	dst = e.Right.appendTo(dst)
	return append(dst, ')')
}

func (e GreaterExpr) appendTo(dst []byte) []byte {
	return appendParenBinary(dst, e.Left, " > ", e.Right)
}

func (e GreaterOrEqualExpr) appendTo(dst []byte) []byte {
	return appendParenBinary(dst, e.Left, " >= ", e.Right)
}

func (e LessExpr) appendTo(dst []byte) []byte { return appendParenBinary(dst, e.Left, " < ", e.Right) }

func (e LessOrEqualExpr) appendTo(dst []byte) []byte {
	return appendParenBinary(dst, e.Left, " <= ", e.Right)
}

func (e InExpr) appendTo(dst []byte) []byte {
	dst = append(dst, '(')
	dst = e.Expr.appendTo(dst)
	dst = append(dst, " IN "...)
	dst = appendArgList(dst, e.List)
	return append(dst, ')')
}

func (e AddExpr) appendTo(dst []byte) []byte      { return appendBinary(dst, e.Left, " + ", e.Right) }
func (e SubtractExpr) appendTo(dst []byte) []byte { return appendBinary(dst, e.Left, " - ", e.Right) }
func (e MultiplyExpr) appendTo(dst []byte) []byte { return appendBinary(dst, e.Left, " * ", e.Right) }
func (e DivideExpr) appendTo(dst []byte) []byte   { return appendBinary(dst, e.Left, " / ", e.Right) }

func (e UnaryPlusExpr) appendTo(dst []byte) []byte {
	return e.Expr.appendTo(append(dst, '+'))
}

func (e UnaryMinusExpr) appendTo(dst []byte) []byte {
	return e.Expr.appendTo(append(dst, '-'))
}

func (e NotExpr) appendTo(dst []byte) []byte {
	if ex, ok := e.Expr.(ExistsExpr); ok {
		dst = append(dst, "NOT EXISTS { "...)
		dst = appendGraphPattern(dst, ex.Pattern)
		return append(dst, " }"...)
	}
	return e.Expr.appendTo(append(dst, '!'))
}

func (e ExistsExpr) appendTo(dst []byte) []byte {
	dst = append(dst, "EXISTS { "...)
	dst = appendGraphPattern(dst, e.Pattern)
	return append(dst, " }"...)
}

func (e BoundExpr) appendTo(dst []byte) []byte {
	dst = append(dst, "BOUND("...)
	dst = appendVariable(dst, e.Var)
	return append(dst, ')')
}

func (e IfExpr) appendTo(dst []byte) []byte {
	dst = append(dst, "IF("...)
	dst = e.Cond.appendTo(dst)
	dst = append(dst, ", "...)
	dst = e.Then.appendTo(dst)
	dst = append(dst, ", "...)
	dst = e.Else.appendTo(dst)
	return append(dst, ')')
}

func (e CoalesceExpr) appendTo(dst []byte) []byte {
	dst = append(dst, "COALESCE"...)
	return appendArgList(dst, e.Args)
}

func (e FunctionCallExpr) appendTo(dst []byte) []byte {
	dst = e.Func.appendTo(dst)
	return appendArgList(dst, e.Args)
}

func appendArgList(dst []byte, args []Expression) []byte {
	dst = append(dst, '(')
	for i, a := range args {
		if i > 0 {
			dst = append(dst, ", "...)
		}
		dst = a.appendTo(dst)
	}
	return append(dst, ')')
}

// Function is a function called in a [FunctionCallExpr]: a
// [BuiltinFunction] or a [CustomFunction].
type Function interface {
	fmt.Stringer
	appendTo(dst []byte) []byte
	isFunction()
}

// BuiltinFunction is one of SPARQL's built-in functions.
type BuiltinFunction uint8

// The built-in functions.
const (
	FuncStr BuiltinFunction = iota
	FuncLang
	FuncLangMatches
	FuncDatatype
	FuncIRI
	FuncBNode
	FuncRand
	FuncAbs
	FuncCeil
	FuncFloor
	FuncRound
	FuncConcat
	FuncSubStr
	FuncStrLen
	FuncReplace
	FuncUCase
	FuncLCase
	FuncEncodeForURI
	FuncContains
	FuncStrStarts
	FuncStrEnds
	FuncStrBefore
	FuncStrAfter
	FuncYear
	FuncMonth
	FuncDay
	FuncHours
	FuncMinutes
	FuncSeconds
	FuncTimezone
	FuncTz
	FuncNow
	FuncUUID
	FuncStrUUID
	FuncMD5
	FuncSHA1
	FuncSHA256
	FuncSHA384
	FuncSHA512
	FuncStrLang
	FuncStrDt
	FuncIsIRI
	FuncIsBlank
	FuncIsLiteral
	FuncIsNumeric
	FuncRegex
	FuncTriple
	FuncSubject
	FuncPredicate
	FuncObject
	FuncIsTriple
	FuncLangDir
	FuncHasLang
	FuncHasLangDir
	FuncStrLangDir
)

var builtinNames = [...]string{
	FuncStr:          "STR",
	FuncLang:         "LANG",
	FuncLangMatches:  "LANGMATCHES",
	FuncDatatype:     "DATATYPE",
	FuncIRI:          "IRI",
	FuncBNode:        "BNODE",
	FuncRand:         "RAND",
	FuncAbs:          "ABS",
	FuncCeil:         "CEIL",
	FuncFloor:        "FLOOR",
	FuncRound:        "ROUND",
	FuncConcat:       "CONCAT",
	FuncSubStr:       "SUBSTR",
	FuncStrLen:       "STRLEN",
	FuncReplace:      "REPLACE",
	FuncUCase:        "UCASE",
	FuncLCase:        "LCASE",
	FuncEncodeForURI: "ENCODE_FOR_URI",
	FuncContains:     "CONTAINS",
	FuncStrStarts:    "STRSTARTS",
	FuncStrEnds:      "STRENDS",
	FuncStrBefore:    "STRBEFORE",
	FuncStrAfter:     "STRAFTER",
	FuncYear:         "YEAR",
	FuncMonth:        "MONTH",
	FuncDay:          "DAY",
	FuncHours:        "HOURS",
	FuncMinutes:      "MINUTES",
	FuncSeconds:      "SECONDS",
	FuncTimezone:     "TIMEZONE",
	FuncTz:           "TZ",
	FuncNow:          "NOW",
	FuncUUID:         "UUID",
	FuncStrUUID:      "STRUUID",
	FuncMD5:          "MD5",
	FuncSHA1:         "SHA1",
	FuncSHA256:       "SHA256",
	FuncSHA384:       "SHA384",
	FuncSHA512:       "SHA512",
	FuncStrLang:      "STRLANG",
	FuncStrDt:        "STRDT",
	FuncIsIRI:        "isIRI",
	FuncIsBlank:      "isBLANK",
	FuncIsLiteral:    "isLITERAL",
	FuncIsNumeric:    "isNUMERIC",
	FuncRegex:        "REGEX",
	FuncTriple:       "TRIPLE",
	FuncSubject:      "SUBJECT",
	FuncPredicate:    "PREDICATE",
	FuncObject:       "OBJECT",
	FuncIsTriple:     "isTRIPLE",
	FuncLangDir:      "LANGDIR",
	FuncHasLang:      "hasLANG",
	FuncHasLangDir:   "hasLANGDIR",
	FuncStrLangDir:   "STRLANGDIR",
}

// String returns the name spargebra prints, such as "STR" or "isIRI".
func (f BuiltinFunction) String() string {
	if int(f) < len(builtinNames) {
		return builtinNames[f]
	}
	return "BuiltinFunction(" + strconv.Itoa(int(f)) + ")"
}

func (f BuiltinFunction) appendTo(dst []byte) []byte { return append(dst, f.String()...) }
func (BuiltinFunction) isFunction()                  {}

// CustomFunction is a function named by an IRI.
type CustomFunction struct{ IRI rdf.NamedNode }

// String returns the IRI in angle brackets.
func (f CustomFunction) String() string             { return f.IRI.String() }
func (f CustomFunction) appendTo(dst []byte) []byte { return f.IRI.AppendTo(dst) }
func (CustomFunction) isFunction()                  {}

// GraphPattern is a SPARQL algebra graph pattern: one of [BGP],
// [PathPattern], [Join], [LeftJoin], [Filter], [Union], [Graph], [Extend],
// [Minus], [Values], [OrderBy], [Project], [Distinct], [Reduced], [Slice],
// [Group] or [Service].
type GraphPattern interface {
	fmt.Stringer
	isGraphPattern()
}

// BGP is a basic graph pattern.
type BGP struct{ Patterns []TriplePattern }

// PathPattern is a property path pattern.
type PathPattern struct {
	Subject TermPattern
	Path    PropertyPathExpression
	Object  TermPattern
}

// Join is the join of two patterns.
type Join struct{ Left, Right GraphPattern }

// LeftJoin is OPTIONAL. Expr is nil when there is no filter.
type LeftJoin struct {
	Left, Right GraphPattern
	Expr        Expression
}

// Filter is FILTER.
type Filter struct {
	Expr  Expression
	Inner GraphPattern
}

// Union is UNION.
type Union struct{ Left, Right GraphPattern }

// Graph is GRAPH name { inner }.
type Graph struct {
	Name  NamedNodePattern
	Inner GraphPattern
}

// Extend is BIND(expr AS var).
type Extend struct {
	Inner GraphPattern
	Var   rdf.Variable
	Expr  Expression
}

// Minus is MINUS.
type Minus struct{ Left, Right GraphPattern }

// Values is VALUES. A nil entry in a binding row is UNDEF.
type Values struct {
	Vars     []rdf.Variable
	Bindings [][]GroundTerm
}

// OrderBy is ORDER BY.
type OrderBy struct {
	Inner GraphPattern
	Exprs []OrderExpression
}

// Project is a projection to Vars.
type Project struct {
	Inner GraphPattern
	Vars  []rdf.Variable
}

// Distinct is SELECT DISTINCT.
type Distinct struct{ Inner GraphPattern }

// Reduced is SELECT REDUCED.
type Reduced struct{ Inner GraphPattern }

// Slice is OFFSET and LIMIT. Length is only meaningful when HasLength is
// set.
type Slice struct {
	Inner     GraphPattern
	Start     uint64
	Length    uint64
	HasLength bool
}

// Group is GROUP BY with its aggregates.
type Group struct {
	Inner      GraphPattern
	Vars       []rdf.Variable
	Aggregates []GroupAggregate
}

// GroupAggregate binds the result of an aggregate to a variable.
type GroupAggregate struct {
	Var       rdf.Variable
	Aggregate AggregateExpression
}

// Service is SERVICE.
type Service struct {
	Name   NamedNodePattern
	Inner  GraphPattern
	Silent bool
}

func (BGP) isGraphPattern()         {}
func (PathPattern) isGraphPattern() {}
func (Join) isGraphPattern()        {}
func (LeftJoin) isGraphPattern()    {}
func (Filter) isGraphPattern()      {}
func (Union) isGraphPattern()       {}
func (Graph) isGraphPattern()       {}
func (Extend) isGraphPattern()      {}
func (Minus) isGraphPattern()       {}
func (Values) isGraphPattern()      {}
func (OrderBy) isGraphPattern()     {}
func (Project) isGraphPattern()     {}
func (Distinct) isGraphPattern()    {}
func (Reduced) isGraphPattern()     {}
func (Slice) isGraphPattern()       {}
func (Group) isGraphPattern()       {}
func (Service) isGraphPattern()     {}

func (p BGP) String() string         { return string(appendGraphPattern(nil, p)) }
func (p PathPattern) String() string { return string(appendGraphPattern(nil, p)) }
func (p Join) String() string        { return string(appendGraphPattern(nil, p)) }
func (p LeftJoin) String() string    { return string(appendGraphPattern(nil, p)) }
func (p Filter) String() string      { return string(appendGraphPattern(nil, p)) }
func (p Union) String() string       { return string(appendGraphPattern(nil, p)) }
func (p Graph) String() string       { return string(appendGraphPattern(nil, p)) }
func (p Extend) String() string      { return string(appendGraphPattern(nil, p)) }
func (p Minus) String() string       { return string(appendGraphPattern(nil, p)) }
func (p Values) String() string      { return string(appendGraphPattern(nil, p)) }
func (p OrderBy) String() string     { return string(appendGraphPattern(nil, p)) }
func (p Project) String() string     { return string(appendGraphPattern(nil, p)) }
func (p Distinct) String() string    { return string(appendGraphPattern(nil, p)) }
func (p Reduced) String() string     { return string(appendGraphPattern(nil, p)) }
func (p Slice) String() string       { return string(appendGraphPattern(nil, p)) }
func (p Group) String() string       { return string(appendGraphPattern(nil, p)) }
func (p Service) String() string     { return string(appendGraphPattern(nil, p)) }

// appendGraphPattern is spargebra's `impl Display for GraphPattern`.
func appendGraphPattern(dst []byte, gp GraphPattern) []byte {
	switch p := gp.(type) {
	case BGP:
		for _, t := range p.Patterns {
			dst = t.appendTo(dst)
			dst = append(dst, " ."...)
		}
		return dst
	case PathPattern:
		dst = appendTermPattern(dst, p.Subject)
		dst = append(dst, ' ')
		dst = p.Path.appendTo(dst)
		dst = append(dst, ' ')
		dst = appendTermPattern(dst, p.Object)
		return append(dst, " ."...)
	case Join:
		switch p.Right.(type) {
		case LeftJoin, Minus, Extend, Filter:
			// The second block might be considered as a modification of
			// the first one.
			dst = appendGraphPattern(dst, p.Left)
			dst = append(dst, " { "...)
			dst = appendGraphPattern(dst, p.Right)
			return append(dst, " }"...)
		}
		dst = appendGraphPattern(dst, p.Left)
		dst = append(dst, ' ')
		return appendGraphPattern(dst, p.Right)
	case LeftJoin:
		dst = appendGraphPattern(dst, p.Left)
		dst = append(dst, " OPTIONAL { "...)
		dst = appendGraphPattern(dst, p.Right)
		if p.Expr != nil {
			dst = append(dst, " FILTER("...)
			dst = p.Expr.appendTo(dst)
			dst = append(dst, ')')
		}
		return append(dst, " }"...)
	case Filter:
		dst = appendGraphPattern(dst, p.Inner)
		dst = append(dst, " FILTER("...)
		dst = p.Expr.appendTo(dst)
		return append(dst, ')')
	case Union:
		dst = append(dst, "{ "...)
		dst = appendGraphPattern(dst, p.Left)
		dst = append(dst, " } UNION { "...)
		dst = appendGraphPattern(dst, p.Right)
		return append(dst, " }"...)
	case Graph:
		dst = append(dst, "GRAPH "...)
		dst = appendTermPattern(dst, p.Name)
		dst = append(dst, " { "...)
		dst = appendGraphPattern(dst, p.Inner)
		return append(dst, " }"...)
	case Extend:
		dst = appendGraphPattern(dst, p.Inner)
		dst = append(dst, " BIND("...)
		dst = p.Expr.appendTo(dst)
		dst = append(dst, " AS "...)
		dst = appendVariable(dst, p.Var)
		return append(dst, ')')
	case Minus:
		dst = appendGraphPattern(dst, p.Left)
		dst = append(dst, " MINUS { "...)
		dst = appendGraphPattern(dst, p.Right)
		return append(dst, " }"...)
	case Service:
		if p.Silent {
			dst = append(dst, "SERVICE SILENT "...)
		} else {
			dst = append(dst, "SERVICE "...)
		}
		dst = appendTermPattern(dst, p.Name)
		dst = append(dst, " { "...)
		dst = appendGraphPattern(dst, p.Inner)
		return append(dst, " }"...)
	case Values:
		dst = append(dst, "VALUES ( "...)
		for _, v := range p.Vars {
			dst = appendVariable(dst, v)
			dst = append(dst, ' ')
		}
		dst = append(dst, ") { "...)
		for _, row := range p.Bindings {
			dst = append(dst, "( "...)
			for _, val := range row {
				if val == nil {
					dst = append(dst, "UNDEF "...)
				} else {
					dst = val.AppendTo(dst)
					dst = append(dst, ' ')
				}
			}
			dst = append(dst, ") "...)
		}
		return append(dst, " }"...)
	case Group:
		dst = append(dst, "{SELECT"...)
		for _, a := range p.Aggregates {
			dst = append(dst, " ("...)
			dst = a.Aggregate.appendTo(dst)
			dst = append(dst, " AS "...)
			dst = appendVariable(dst, a.Var)
			dst = append(dst, ')')
		}
		for _, v := range p.Vars {
			dst = append(dst, ' ')
			dst = appendVariable(dst, v)
		}
		dst = append(dst, " WHERE { "...)
		dst = appendGraphPattern(dst, p.Inner)
		dst = append(dst, " }"...)
		if len(p.Vars) > 0 {
			dst = append(dst, " GROUP BY"...)
			for _, v := range p.Vars {
				dst = append(dst, ' ')
				dst = appendVariable(dst, v)
			}
		}
		return append(dst, '}')
	case nil:
		return dst
	}
	dst = append(dst, "{ "...)
	dst = appendRootPattern(dst, gp, nil)
	return append(dst, " }"...)
}

type projected struct {
	v    rdf.Variable
	expr Expression // nil for a plain variable
}

// appendRootPattern is spargebra's `impl Display for
// SparqlGraphRootPattern`: it folds the solution modifiers around pattern
// back into a SELECT.
func appendRootPattern(dst []byte, pattern GraphPattern, dataset *QueryDataset) []byte {
	distinct := false
	reduced := false
	var order []OrderExpression
	hasOrder := false
	var start uint64
	var length uint64
	hasLength := false
	var project []projected
	child := pattern
	for {
		switch p := child.(type) {
		case OrderBy:
			order = p.Exprs
			hasOrder = true
			child = p.Inner
			continue
		case Project:
			if len(project) == 0 {
				for _, v := range p.Vars {
					project = append(project, projected{v: v})
				}
				child = p.Inner
				continue
			}
		case Distinct:
			distinct = true
			child = p.Inner
			continue
		case Reduced:
			reduced = true
			child = p.Inner
			continue
		case Slice:
			start = p.Start
			length = p.Length
			hasLength = p.HasLength
			child = p.Inner
			continue
		case Extend:
			idx := -1
			for i, pr := range project {
				if pr.v == p.Var {
					idx = i
					break
				}
			}
			used := false
			for _, pr := range project {
				if pr.expr != nil {
					lookupExprUsedVariables(pr.expr, func(v rdf.Variable) {
						if v == p.Var {
							used = true
						}
					})
				}
			}
			if idx >= 0 && !used {
				// This simplification only works if the extended variable
				// is in the projection and not used in another expression
				// of the projection.
				project[idx].expr = p.Expr
				child = p.Inner
				continue
			}
		}
		dst = append(dst, "SELECT"...)
		if distinct {
			dst = append(dst, " DISTINCT"...)
		}
		if reduced {
			dst = append(dst, " REDUCED"...)
		}
		if len(project) == 0 {
			dst = append(dst, " *"...)
		} else {
			for _, pr := range project {
				if pr.expr != nil {
					dst = append(dst, " ("...)
					dst = pr.expr.appendTo(dst)
					dst = append(dst, " AS "...)
					dst = appendVariable(dst, pr.v)
					dst = append(dst, ')')
				} else {
					dst = append(dst, ' ')
					dst = appendVariable(dst, pr.v)
				}
			}
		}
		if dataset != nil {
			dst = append(dst, ' ')
			dst = dataset.appendTo(dst)
		}
		dst = append(dst, " WHERE { "...)
		dst = appendGraphPattern(dst, child)
		dst = append(dst, " }"...)
		if hasOrder {
			dst = append(dst, " ORDER BY"...)
			for _, c := range order {
				dst = append(dst, ' ')
				dst = c.appendTo(dst)
			}
		}
		if start > 0 {
			dst = append(dst, " OFFSET "...)
			dst = strconv.AppendUint(dst, start, 10)
		}
		if hasLength {
			dst = append(dst, " LIMIT "...)
			dst = strconv.AppendUint(dst, length, 10)
		}
		return dst
	}
}

// AggregateExpression is an aggregate: a [CountSolutions] or an
// [AggregateCall].
type AggregateExpression interface {
	fmt.Stringer
	appendTo(dst []byte) []byte
	isAggregate()
}

// CountSolutions is COUNT(*) or COUNT(DISTINCT *).
type CountSolutions struct{ Distinct bool }

// AggregateCall is an aggregate function applied to an expression.
type AggregateCall struct {
	Func     AggregateFunction
	Expr     Expression
	Distinct bool
}

func (CountSolutions) isAggregate() {}
func (AggregateCall) isAggregate()  {}

func (a CountSolutions) String() string { return string(a.appendTo(nil)) }
func (a AggregateCall) String() string  { return string(a.appendTo(nil)) }

func (a CountSolutions) appendTo(dst []byte) []byte {
	if a.Distinct {
		return append(dst, "COUNT(DISTINCT *)"...)
	}
	return append(dst, "COUNT(*)"...)
}

func (a AggregateCall) appendTo(dst []byte) []byte {
	if a.Func.Kind == AggGroupConcat && a.Func.Separator != nil {
		if a.Distinct {
			dst = append(dst, "GROUP_CONCAT(DISTINCT "...)
		} else {
			dst = append(dst, "GROUP_CONCAT("...)
		}
		dst = a.Expr.appendTo(dst)
		dst = append(dst, "; SEPARATOR = "...)
		dst = rdf.AppendQuoted(dst, *a.Func.Separator)
		return append(dst, ')')
	}
	dst = a.Func.appendTo(dst)
	if a.Distinct {
		dst = append(dst, "(DISTINCT "...)
	} else {
		dst = append(dst, '(')
	}
	dst = a.Expr.appendTo(dst)
	return append(dst, ')')
}

// AggregateKind says which aggregate function an [AggregateFunction] is.
type AggregateKind uint8

// The aggregate functions.
const (
	AggCount AggregateKind = iota
	AggSum
	AggAvg
	AggMin
	AggMax
	AggGroupConcat
	AggSample
	AggCustom
)

// AggregateFunction is an aggregate function. Separator is set only for
// GROUP_CONCAT with a SEPARATOR, IRI only for AggCustom.
type AggregateFunction struct {
	Kind      AggregateKind
	Separator *string
	IRI       rdf.NamedNode
}

// String returns the name spargebra prints, such as "COUNT".
func (f AggregateFunction) String() string { return string(f.appendTo(nil)) }

func (f AggregateFunction) appendTo(dst []byte) []byte {
	switch f.Kind {
	case AggCount:
		return append(dst, "COUNT"...)
	case AggSum:
		return append(dst, "SUM"...)
	case AggAvg:
		return append(dst, "AVG"...)
	case AggMin:
		return append(dst, "MIN"...)
	case AggMax:
		return append(dst, "MAX"...)
	case AggGroupConcat:
		return append(dst, "GROUP_CONCAT"...)
	case AggSample:
		return append(dst, "SAMPLE"...)
	}
	return f.IRI.AppendTo(dst)
}

// OrderExpression is one ORDER BY condition.
type OrderExpression struct {
	Expr Expression
	Desc bool
}

// String returns "ASC(expr)" or "DESC(expr)".
func (o OrderExpression) String() string { return string(o.appendTo(nil)) }

func (o OrderExpression) appendTo(dst []byte) []byte {
	if o.Desc {
		dst = append(dst, "DESC("...)
	} else {
		dst = append(dst, "ASC("...)
	}
	dst = o.Expr.appendTo(dst)
	return append(dst, ')')
}

// QueryDataset is the dataset given by FROM and FROM NAMED.
type QueryDataset struct {
	Default []rdf.NamedNode
	Named   []rdf.NamedNode
}

// String returns " FROM <g>... FROM NAMED <g>...", with a leading space.
func (d QueryDataset) String() string { return string(d.appendTo(nil)) }

func (d QueryDataset) appendTo(dst []byte) []byte {
	for _, g := range d.Default {
		dst = append(dst, " FROM "...)
		dst = g.AppendTo(dst)
	}
	for _, g := range d.Named {
		dst = append(dst, " FROM NAMED "...)
		dst = g.AppendTo(dst)
	}
	return dst
}

// InScopeVariables calls f for each variable in scope of p, in
// spargebra's order. A variable may be reported more than once.
func InScopeVariables(p GraphPattern, f func(rdf.Variable)) { lookupInScopeVariables(p, f) }

func lookupInScopeVariables(gp GraphPattern, f func(rdf.Variable)) {
	switch p := gp.(type) {
	case BGP:
		for _, t := range p.Patterns {
			lookupTriplePatternVariables(t, f)
		}
	case PathPattern:
		lookupTermVariables(p.Subject, f)
		lookupTermVariables(p.Object, f)
	case Join:
		lookupInScopeVariables(p.Left, f)
		lookupInScopeVariables(p.Right, f)
	case LeftJoin:
		lookupInScopeVariables(p.Left, f)
		lookupInScopeVariables(p.Right, f)
	case Union:
		lookupInScopeVariables(p.Left, f)
		lookupInScopeVariables(p.Right, f)
	case Graph:
		if v, ok := p.Name.(rdf.Variable); ok {
			f(v)
		}
		lookupInScopeVariables(p.Inner, f)
	case Extend:
		f(p.Var)
		lookupInScopeVariables(p.Inner, f)
	case Minus:
		lookupInScopeVariables(p.Left, f)
	case Group:
		for _, v := range p.Vars {
			f(v)
		}
		for _, a := range p.Aggregates {
			f(a.Var)
		}
	case Values:
		for _, v := range p.Vars {
			f(v)
		}
	case Project:
		for _, v := range p.Vars {
			f(v)
		}
	case Service:
		lookupInScopeVariables(p.Inner, f)
	case Filter:
		lookupInScopeVariables(p.Inner, f)
	case OrderBy:
		lookupInScopeVariables(p.Inner, f)
	case Distinct:
		lookupInScopeVariables(p.Inner, f)
	case Reduced:
		lookupInScopeVariables(p.Inner, f)
	case Slice:
		lookupInScopeVariables(p.Inner, f)
	}
}

func lookupUsedVariables(gp GraphPattern, f func(rdf.Variable)) {
	switch p := gp.(type) {
	case BGP:
		for _, t := range p.Patterns {
			lookupTriplePatternVariables(t, f)
		}
	case PathPattern:
		lookupTermVariables(p.Subject, f)
		lookupTermVariables(p.Object, f)
	case Join:
		lookupUsedVariables(p.Left, f)
		lookupUsedVariables(p.Right, f)
	case Minus:
		lookupUsedVariables(p.Left, f)
		lookupUsedVariables(p.Right, f)
	case Union:
		lookupUsedVariables(p.Left, f)
		lookupUsedVariables(p.Right, f)
	case LeftJoin:
		lookupUsedVariables(p.Left, f)
		lookupUsedVariables(p.Right, f)
		if p.Expr != nil {
			lookupExprUsedVariables(p.Expr, f)
		}
	case Graph:
		if v, ok := p.Name.(rdf.Variable); ok {
			f(v)
		}
		lookupUsedVariables(p.Inner, f)
	case Extend:
		f(p.Var)
		lookupExprUsedVariables(p.Expr, f)
		lookupUsedVariables(p.Inner, f)
	case Group:
		lookupUsedVariables(p.Inner, f)
		for _, v := range p.Vars {
			f(v)
		}
		for _, a := range p.Aggregates {
			f(a.Var)
			if c, ok := a.Aggregate.(AggregateCall); ok {
				lookupExprUsedVariables(c.Expr, f)
			}
		}
	case Values:
		for _, v := range p.Vars {
			f(v)
		}
	case Project:
		for _, v := range p.Vars {
			f(v)
		}
	case Filter:
		lookupExprUsedVariables(p.Expr, f)
		lookupUsedVariables(p.Inner, f)
	case Service:
		if v, ok := p.Name.(rdf.Variable); ok {
			f(v)
		}
		lookupUsedVariables(p.Inner, f)
	case OrderBy:
		for _, e := range p.Exprs {
			lookupExprUsedVariables(e.Expr, f)
		}
		lookupUsedVariables(p.Inner, f)
	case Distinct:
		lookupUsedVariables(p.Inner, f)
	case Reduced:
		lookupUsedVariables(p.Inner, f)
	case Slice:
		lookupUsedVariables(p.Inner, f)
	}
}

func lookupTermVariables(t TermPattern, f func(rdf.Variable)) {
	switch t := t.(type) {
	case rdf.Variable:
		f(t)
	case TripleTermPattern:
		lookupTriplePatternVariables(t.Triple, f)
	}
}

func lookupTriplePatternVariables(t TriplePattern, f func(rdf.Variable)) {
	lookupTermVariables(t.Subject, f)
	if v, ok := t.Predicate.(rdf.Variable); ok {
		f(v)
	}
	lookupTermVariables(t.Object, f)
}

// walkExpression is spargebra's Expression::walk: it calls f on e and on
// its sub-expressions, but not inside EXISTS.
func walkExpression(e Expression, f func(Expression)) {
	f(e)
	switch e := e.(type) {
	case UnaryPlusExpr:
		walkExpression(e.Expr, f)
	case UnaryMinusExpr:
		walkExpression(e.Expr, f)
	case NotExpr:
		walkExpression(e.Expr, f)
	case OrExpr:
		walkExpression(e.Left, f)
		walkExpression(e.Right, f)
	case AndExpr:
		walkExpression(e.Left, f)
		walkExpression(e.Right, f)
	case EqualExpr:
		walkExpression(e.Left, f)
		walkExpression(e.Right, f)
	case SameTermExpr:
		walkExpression(e.Left, f)
		walkExpression(e.Right, f)
	case GreaterExpr:
		walkExpression(e.Left, f)
		walkExpression(e.Right, f)
	case GreaterOrEqualExpr:
		walkExpression(e.Left, f)
		walkExpression(e.Right, f)
	case LessExpr:
		walkExpression(e.Left, f)
		walkExpression(e.Right, f)
	case LessOrEqualExpr:
		walkExpression(e.Left, f)
		walkExpression(e.Right, f)
	case AddExpr:
		walkExpression(e.Left, f)
		walkExpression(e.Right, f)
	case SubtractExpr:
		walkExpression(e.Left, f)
		walkExpression(e.Right, f)
	case MultiplyExpr:
		walkExpression(e.Left, f)
		walkExpression(e.Right, f)
	case DivideExpr:
		walkExpression(e.Left, f)
		walkExpression(e.Right, f)
	case IfExpr:
		walkExpression(e.Cond, f)
		walkExpression(e.Then, f)
		walkExpression(e.Else, f)
	case CoalesceExpr:
		for _, a := range e.Args {
			walkExpression(a, f)
		}
	case FunctionCallExpr:
		for _, a := range e.Args {
			walkExpression(a, f)
		}
	case InExpr:
		walkExpression(e.Expr, f)
		for _, a := range e.List {
			walkExpression(a, f)
		}
	}
}

func lookupExprUsedVariables(e Expression, f func(rdf.Variable)) {
	walkExpression(e, func(e Expression) {
		switch e := e.(type) {
		case VariableExpr:
			f(e.Var)
		case BoundExpr:
			f(e.Var)
		case ExistsExpr:
			lookupUsedVariables(e.Pattern, f)
		}
	})
}
