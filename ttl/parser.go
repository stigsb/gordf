package ttl

import (
	"errors"
	"fmt"
	"io"
	"iter"
	"maps"
	"slices"

	iri "github.com/stigsb/goiri"
	"github.com/stigsb/gordf/rdf"
)

// Option configures a parser or a serializer. Not every option applies to
// every format: a constructor given an option it does not support returns
// an error.
type Option func(*config) error

type config struct {
	lenient     bool
	base        *iri.IRI
	prefixes    map[string]iri.IRI
	setLenient  bool
	setBase     bool
	setPrefixes bool
}

// Lenient makes a parser skip some validations: IRIs are not checked
// (relative ones are resolved without checks), language tags are not
// checked, strings may hold line jumps, any character may be escaped in a
// local name, and \u escapes may encode UTF-16 surrogate pairs.
// Port of upstream's lenient().
func Lenient() Option {
	return func(c *config) error {
		c.lenient = true
		c.setLenient = true
		return nil
	}
}

// WithBaseIRI sets the base IRI: for parsers, the IRI relative IRIs are
// resolved against until the document sets another one; for serializers,
// the base written in the prelude and used to make IRIs relative. It must
// be an absolute IRI.
func WithBaseIRI(base string) Option {
	return func(c *config) error {
		b, err := iri.Parse(base)
		if err != nil {
			return err
		}
		c.base = &b
		c.setBase = true
		return nil
	}
}

// WithPrefix declares a prefix: for parsers, as if the document started
// with it; for serializers, to abbreviate IRIs. The IRI must be absolute.
func WithPrefix(name, prefixIRI string) Option {
	return func(c *config) error {
		p, err := iri.Parse(prefixIRI)
		if err != nil {
			return err
		}
		if c.prefixes == nil {
			c.prefixes = map[string]iri.IRI{}
		}
		c.prefixes[name] = p
		c.setPrefixes = true
		return nil
	}
}

// ErrUnsupportedOption is returned by a constructor given an option that
// does not apply to its format.
var ErrUnsupportedOption = errors.New("ttl: option not supported for this format")

func newConfig(format string, opts []Option, lenient, base, prefixes bool) (config, error) {
	var c config
	for _, o := range opts {
		if err := o(&c); err != nil {
			return config{}, err
		}
	}
	if c.setLenient && !lenient || c.setBase && !base || c.setPrefixes && !prefixes {
		return config{}, fmt.Errorf("%w: %s", ErrUnsupportedOption, format)
	}
	return c, nil
}

// quadSource is upstream's ReaderIterator or SliceIterator.
type quadSource struct {
	it readerIterator // reader is nil when parsing a byte slice
}

func (s *quadSource) next() (rdf.Quad, error, bool) {
	if s.it.reader == nil {
		return s.it.parser.parseNext()
	}
	return s.it.next()
}

func readerSource(p parser, r io.Reader) quadSource {
	return quadSource{it: readerIterator{reader: r, parser: p}}
}

func (s *quadSource) prefixes() iter.Seq2[string, string] {
	return func(yield func(string, string) bool) {
		r, ok := s.it.parser.rules.(*trigRecognizer)
		if !ok {
			return
		}
		for _, name := range slices.Sorted(maps.Keys(r.prefixes)) {
			if !yield(name, r.prefixes[name].String()) {
				return
			}
		}
	}
}

func (s *quadSource) baseIRI() (string, bool) {
	o := s.it.parser.rules.lexerOptions()
	if !o.hasBaseIRI {
		return "", false
	}
	return o.baseIRI.String(), true
}

// TripleReader reads the triples of an N-Triples or Turtle document.
//
// Errors do not end the input: after a *SyntaxError the parser recovers
// (as upstream, typically at the next statement) and goes on. An error
// from the underlying io.Reader ends it.
type TripleReader struct{ src quadSource }

// Next returns the next triple, or an error. It returns io.EOF at the end
// of the input.
func (r *TripleReader) Next() (rdf.Triple, error) {
	q, err, ok := r.src.next()
	if !ok {
		return rdf.Triple{}, io.EOF
	}
	if err != nil {
		return rdf.Triple{}, err
	}
	return q.Triple(), nil
}

// All returns an iterator over the remaining triples and errors.
func (r *TripleReader) All() iter.Seq2[rdf.Triple, error] {
	return func(yield func(rdf.Triple, error) bool) {
		for {
			t, err := r.Next()
			if err == io.EOF || !yield(t, err) {
				return
			}
		}
	}
}

// Prefixes returns the prefixes declared so far (and given as options),
// sorted by name. It is empty for N-Triples.
//
// divergence: upstream iterates in hash map order.
func (r *TripleReader) Prefixes() iter.Seq2[string, string] { return r.src.prefixes() }

// BaseIRI returns the base IRI in effect: the last one the document set,
// or the one given as an option. It is never set for N-Triples.
func (r *TripleReader) BaseIRI() (string, bool) { return r.src.baseIRI() }

// QuadReader reads the quads of an N-Quads or TriG document. Errors behave
// as for [TripleReader].
type QuadReader struct{ src quadSource }

// Next returns the next quad, or an error. It returns io.EOF at the end of
// the input. Quads in the default graph have Graph rdf.DefaultGraph{}.
func (r *QuadReader) Next() (rdf.Quad, error) {
	q, err, ok := r.src.next()
	if !ok {
		return rdf.Quad{}, io.EOF
	}
	return q, err
}

// All returns an iterator over the remaining quads and errors.
func (r *QuadReader) All() iter.Seq2[rdf.Quad, error] {
	return func(yield func(rdf.Quad, error) bool) {
		for {
			q, err := r.Next()
			if err == io.EOF || !yield(q, err) {
				return
			}
		}
	}
}

// Prefixes returns the prefixes declared so far (and given as options),
// sorted by name. It is empty for N-Quads.
//
// divergence: upstream iterates in hash map order.
func (r *QuadReader) Prefixes() iter.Seq2[string, string] { return r.src.prefixes() }

// BaseIRI returns the base IRI in effect. It is never set for N-Quads.
func (r *QuadReader) BaseIRI() (string, bool) { return r.src.baseIRI() }

// NTriplesParser parses N-Triples. Port of oxttl's NTriplesParser.
type NTriplesParser struct{ lenient bool }

// NewNTriplesParser returns an N-Triples parser. It accepts the [Lenient]
// option.
func NewNTriplesParser(opts ...Option) (*NTriplesParser, error) {
	c, err := newConfig("N-Triples parser", opts, true, false, false)
	if err != nil {
		return nil, err
	}
	return &NTriplesParser{lenient: c.lenient}, nil
}

// Parse reads N-Triples from r.
func (p *NTriplesParser) Parse(r io.Reader) *TripleReader {
	return &TripleReader{readerSource(newNQuadsParser(nil, false, false, p.lenient), r)}
}

// ParseBytes parses the N-Triples document b. b must not change while it
// is parsed.
func (p *NTriplesParser) ParseBytes(b []byte) *TripleReader {
	return &TripleReader{quadSource{readerIterator{parser: newNQuadsParser(b, true, false, p.lenient)}}}
}

// ParseString parses the N-Triples document s.
func (p *NTriplesParser) ParseString(s string) *TripleReader { return p.ParseBytes([]byte(s)) }

// NQuadsParser parses N-Quads. Port of oxttl's NQuadsParser.
type NQuadsParser struct{ lenient bool }

// NewNQuadsParser returns an N-Quads parser. It accepts the [Lenient]
// option.
func NewNQuadsParser(opts ...Option) (*NQuadsParser, error) {
	c, err := newConfig("N-Quads parser", opts, true, false, false)
	if err != nil {
		return nil, err
	}
	return &NQuadsParser{lenient: c.lenient}, nil
}

// Parse reads N-Quads from r.
func (p *NQuadsParser) Parse(r io.Reader) *QuadReader {
	return &QuadReader{readerSource(newNQuadsParser(nil, false, true, p.lenient), r)}
}

// ParseBytes parses the N-Quads document b. b must not change while it is
// parsed.
func (p *NQuadsParser) ParseBytes(b []byte) *QuadReader {
	return &QuadReader{quadSource{readerIterator{parser: newNQuadsParser(b, true, true, p.lenient)}}}
}

// ParseString parses the N-Quads document s.
func (p *NQuadsParser) ParseString(s string) *QuadReader { return p.ParseBytes([]byte(s)) }

// TurtleParser parses Turtle 1.2. Port of oxttl's TurtleParser.
type TurtleParser struct{ c config }

// NewTurtleParser returns a Turtle parser. It accepts the [Lenient],
// [WithBaseIRI] and [WithPrefix] options.
func NewTurtleParser(opts ...Option) (*TurtleParser, error) {
	c, err := newConfig("Turtle parser", opts, true, true, true)
	if err != nil {
		return nil, err
	}
	return &TurtleParser{c: c}, nil
}

// Parse reads Turtle from r.
func (p *TurtleParser) Parse(r io.Reader) *TripleReader {
	return &TripleReader{readerSource(newTriGParser(nil, false, false, p.c.lenient, p.c.base, p.c.prefixes), r)}
}

// ParseBytes parses the Turtle document b. b must not change while it is
// parsed.
func (p *TurtleParser) ParseBytes(b []byte) *TripleReader {
	return &TripleReader{quadSource{readerIterator{parser: newTriGParser(b, true, false, p.c.lenient, p.c.base, p.c.prefixes)}}}
}

// ParseString parses the Turtle document s.
func (p *TurtleParser) ParseString(s string) *TripleReader { return p.ParseBytes([]byte(s)) }

// TriGParser parses TriG 1.2. Port of oxttl's TriGParser.
type TriGParser struct{ c config }

// NewTriGParser returns a TriG parser. It accepts the [Lenient],
// [WithBaseIRI] and [WithPrefix] options.
func NewTriGParser(opts ...Option) (*TriGParser, error) {
	c, err := newConfig("TriG parser", opts, true, true, true)
	if err != nil {
		return nil, err
	}
	return &TriGParser{c: c}, nil
}

// Parse reads TriG from r.
func (p *TriGParser) Parse(r io.Reader) *QuadReader {
	return &QuadReader{readerSource(newTriGParser(nil, false, true, p.c.lenient, p.c.base, p.c.prefixes), r)}
}

// ParseBytes parses the TriG document b. b must not change while it is
// parsed.
func (p *TriGParser) ParseBytes(b []byte) *QuadReader {
	return &QuadReader{quadSource{readerIterator{parser: newTriGParser(b, true, true, p.c.lenient, p.c.base, p.c.prefixes)}}}
}

// ParseString parses the TriG document s.
func (p *TriGParser) ParseString(s string) *QuadReader { return p.ParseBytes([]byte(s)) }
