package sparql

// Port of spargebra's query.rs.

// QueryForm says which kind of query a [Query] is.
type QueryForm uint8

// The query forms.
const (
	SelectForm QueryForm = iota
	ConstructForm
	DescribeForm
	AskForm
)

// Query is a parsed SPARQL query.
//
// divergence: spargebra's Query is an enum with one variant per form; here
// it is one struct and Form says which fields apply. Template is only used
// by CONSTRUCT.
type Query struct {
	Form     QueryForm
	Template []TriplePattern // CONSTRUCT only
	Dataset  *QueryDataset   // nil without FROM clauses
	Pattern  GraphPattern
	// BaseIRI is the base IRI the query was parsed with, or "" for none.
	BaseIRI string
}

// String returns spargebra's normalized form of the query, the same bytes
// as its Display output.
func (q *Query) String() string { return string(q.AppendTo(nil)) }

// AppendTo appends the normalized form of the query to dst.
func (q *Query) AppendTo(dst []byte) []byte {
	if q.BaseIRI != "" {
		dst = append(dst, "BASE <"...)
		dst = append(dst, q.BaseIRI...)
		dst = append(dst, ">\n"...)
	}
	switch q.Form {
	case SelectForm:
		return appendRootPattern(dst, q.Pattern, q.Dataset)
	case ConstructForm:
		dst = append(dst, "CONSTRUCT { "...)
		for _, t := range q.Template {
			dst = t.appendTo(dst)
			dst = append(dst, " . "...)
		}
		dst = append(dst, '}')
	case DescribeForm:
		dst = append(dst, "DESCRIBE *"...)
	case AskForm:
		dst = append(dst, "ASK"...)
	}
	if q.Dataset != nil {
		dst = q.Dataset.appendTo(dst)
	}
	dst = append(dst, " WHERE { "...)
	dst = appendRootPattern(dst, q.Pattern, nil)
	return append(dst, " }"...)
}
