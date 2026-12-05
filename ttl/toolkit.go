package ttl

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/stigsb/gordf/rdf"
)

// Port of oxttl's toolkit/lexer.rs and toolkit/parser.rs: a lexer that
// reads a byte buffer chunk by chunk, and a parser that drives a rule
// recognizer (a push-down state machine) with its tokens.
//
// divergence: upstream is generic over the token and rule recognizers.
// gordf has one token recognizer (n3Lexer) and two rule recognizers with
// the same output (rdf.Quad), so the lexer is concrete and the recognizers
// share an interface.

const (
	minBufferSize = 4096
	maxBufferSize = 4096 * 4096
)

// tokenError is a token recognizer error, located by a byte range relative
// to the start of the token. Port of TokenRecognizerError.
type tokenError struct {
	start, end int
	message    string
}

func tokErr(start, end int, message string) *tokenError {
	return &tokenError{start: start, end: end, message: message}
}

type lexPosition struct {
	lineStartBufferOffset int
	bufferOffset          int
	globalOffset          uint64
	globalLine            uint64
}

type lexer struct {
	parser           n3Lexer
	data             []byte
	position         lexPosition
	previousPosition lexPosition // position before the last emitted token
	isEnding         bool
	minBufferSize    int
	maxBufferSize    int
	lineCommentStart []byte
}

func newLexer(parser n3Lexer, data []byte, isEnding bool, lineCommentStart []byte) lexer {
	return lexer{
		parser:           parser,
		data:             data,
		isEnding:         isEnding,
		minBufferSize:    minBufferSize,
		maxBufferSize:    maxBufferSize,
		lineCommentStart: lineCommentStart,
	}
}

func (l *lexer) extendFromSlice(other []byte) {
	l.shrinkData()
	l.data = append(l.data, other...)
}

func (l *lexer) end() { l.isEnding = true }

var errBufferFull = errors.New("buffer full")

// extendFromReader reads once from r into the buffer.
//
// divergence: an io.Reader may return data together with io.EOF, and may
// return (0, nil). Upstream treats a 0-byte read as the end of the input;
// here only io.EOF ends it, and the data read with it is kept.
func (l *lexer) extendFromReader(r io.Reader) error {
	l.shrinkData()
	if len(l.data) >= l.maxBufferSize {
		return fmt.Errorf("Reached the buffer maximal size of %d: %w", l.maxBufferSize, errBufferFull)
	}
	minEnd := min(len(l.data)+l.minBufferSize, l.maxBufferSize)
	newStart := len(l.data)
	if cap(l.data) < minEnd {
		grown := make([]byte, len(l.data), max(minEnd, 2*cap(l.data)))
		copy(grown, l.data)
		l.data = grown
	}
	end := min(cap(l.data), l.maxBufferSize)
	n, err := r.Read(l.data[newStart:end])
	l.data = l.data[:newStart+n]
	if err == io.EOF {
		l.isEnding = true
		return nil
	}
	return err
}

func (l *lexer) shrinkData() {
	if l.position.lineStartBufferOffset > 0 {
		l.shrinkDataBy(l.position.lineStartBufferOffset)
	}
	if l.position.bufferOffset > l.maxBufferSize/2 {
		// We really need to shrink, let's forget about error quality
		l.shrinkDataBy(l.position.bufferOffset)
	}
}

func (l *lexer) shrinkDataBy(shift int) {
	n := copy(l.data, l.data[shift:])
	l.data = l.data[:n]
	l.position.bufferOffset -= shift
	l.position.lineStartBufferOffset = max(l.position.lineStartBufferOffset-shift, 0)
	l.previousPosition = l.position
}

// parseNext returns the next token or line jump. ok is false when more data
// is needed, or at the end.
func (l *lexer) parseNext(options *lexerOptions) (tok token, lineJump bool, err *SyntaxError, ok bool) {
	skipped, enough := l.skipWhitespacesAndComments()
	if !enough {
		return token{}, false, nil, false
	}
	if skipped {
		l.previousPosition = l.position
		return token{}, true, nil, true
	}
	l.previousPosition = l.position
	consumed, tok, terr, recognized := l.parser.recognizeNextToken(l.data[l.position.bufferOffset:], l.isEnding, options)
	if !recognized {
		if !l.isEnding || l.position.bufferOffset == len(l.data) {
			return token{}, false, nil, false
		}
		jumps, lineStart := lineJumpsAndStartOfLastLine(l.data[l.position.bufferOffset:])
		if jumps > 0 {
			l.position.lineStartBufferOffset = l.position.bufferOffset + lineStart
		}
		l.position.globalOffset += uint64(len(l.data) - l.position.bufferOffset)
		l.position.bufferOffset = len(l.data)
		l.position.globalLine += jumps
		start, end := l.lastTokenLocation()
		return token{}, false, newSyntaxError(start, end, "Unexpected end of file"), true
	}
	if consumed <= 0 || l.position.bufferOffset+consumed > len(l.data) {
		panic(fmt.Sprintf("ttl: the lexer consumed %d bytes with %d readable", consumed, len(l.data)-l.position.bufferOffset))
	}
	jumps, lineStart := lineJumpsAndStartOfLastLine(l.data[l.position.bufferOffset : l.position.bufferOffset+consumed])
	if jumps > 0 {
		l.position.lineStartBufferOffset = l.position.bufferOffset + lineStart
	}
	l.position.bufferOffset += consumed
	l.position.globalOffset += uint64(consumed)
	l.position.globalLine += jumps
	if terr != nil {
		start, end := l.locationFromBufferOffsetRange(terr.start, terr.end)
		return token{}, false, newSyntaxError(start, end, terr.message), true
	}
	return tok, false, nil, true
}

func (l *lexer) locationFromBufferOffsetRange(rangeStart, rangeEnd int) (TextPosition, TextPosition) {
	prev := l.previousPosition
	// divergence: upstream would panic on a range past the buffer; no
	// recognizer produces one, but clamp to be safe.
	clamp := func(o int) int { return min(max(o, 0), len(l.data)-prev.bufferOffset) }
	rangeStart, rangeEnd = clamp(rangeStart), clamp(rangeEnd)
	startOffset := prev.bufferOffset + rangeStart
	startJumps, startLineStart := lineJumpsAndStartOfLastLine(l.data[prev.bufferOffset:startOffset])
	if startJumps > 0 {
		startLineStart += prev.bufferOffset
	} else {
		startLineStart = prev.lineStartBufferOffset
	}
	endOffset := prev.bufferOffset + rangeEnd
	endJumps, endLineStart := lineJumpsAndStartOfLastLine(l.data[prev.bufferOffset:endOffset])
	if endJumps > 0 {
		endLineStart += prev.bufferOffset
	} else {
		endLineStart = prev.lineStartBufferOffset
	}
	return TextPosition{
			Line:   prev.globalLine + startJumps,
			Column: columnFromBytes(l.data[min(startLineStart, startOffset):startOffset]),
			Offset: prev.globalOffset + uint64(rangeStart),
		}, TextPosition{
			Line:   prev.globalLine + endJumps,
			Column: columnFromBytes(l.data[min(endLineStart, endOffset):endOffset]),
			Offset: prev.globalOffset + uint64(rangeEnd),
		}
}

func (l *lexer) lastTokenLocation() (TextPosition, TextPosition) {
	return l.textPosition(&l.previousPosition), l.textPosition(&l.position)
}

func (l *lexer) textPosition(p *lexPosition) TextPosition {
	return TextPosition{
		Line:   p.globalLine,
		Column: columnFromBytes(l.data[p.lineStartBufferOffset:p.bufferOffset]),
		Offset: p.globalOffset,
	}
}

func (l *lexer) lastTokenSource() string {
	return lossyString(l.data[l.previousPosition.bufferOffset:l.position.bufferOffset])
}

func (l *lexer) isEnd() bool {
	return l.isEnding && len(l.data) == l.position.bufferOffset
}

// skipWhitespacesAndComments reports whether a line jump was skipped.
// enough is false when more data is needed.
func (l *lexer) skipWhitespacesAndComments() (lineJump, enough bool) {
	lineJump, enough = l.skipWhitespaces()
	if !enough || lineJump {
		return lineJump, enough
	}
	buf := l.data[l.position.bufferOffset:]
	if start := l.lineCommentStart; start != nil {
		if bytes.HasPrefix(buf, start) {
			// Comment
			if end := bytes.IndexAny(buf[len(start):], "\r\n"); end >= 0 {
				endPosition := len(start) + end
				if buf[endPosition] == '\r' {
					// We look for \n for Windows line end style
					if endPosition+1 < len(buf) {
						if buf[endPosition+1] == '\n' {
							endPosition++
						}
					} else if !l.isEnding {
						return false, false // We need to read more
					}
				}
				commentSize := endPosition + 1
				l.position.bufferOffset += commentSize
				l.position.lineStartBufferOffset = l.position.bufferOffset
				l.position.globalOffset += uint64(commentSize)
				l.position.globalLine++
				return true, true
			}
			if l.isEnding {
				l.position.bufferOffset = len(l.data) // EOF
				return false, true
			}
			return false, false // We need more data
		} else if !l.isEnding && len(buf) < len(start) {
			return false, false // We need more data
		}
	}
	return false, true
}

func (l *lexer) skipWhitespaces() (lineJump, enough bool) {
	for i := l.position.bufferOffset; i < len(l.data); i++ {
		switch l.data[i] {
		case ' ', '\t':
			l.position.bufferOffset++
			l.position.globalOffset++
		case '\r':
			// We look for \n for Windows line end style
			increment := 1
			if i+1 < len(l.data) {
				if l.data[i+1] == '\n' {
					increment++
				}
			} else if !l.isEnding {
				return false, false // We need to read more
			}
			l.position.bufferOffset += increment
			l.position.lineStartBufferOffset = l.position.bufferOffset
			l.position.globalOffset += uint64(increment)
			l.position.globalLine++
			return true, true
		case '\n':
			l.position.bufferOffset++
			l.position.lineStartBufferOffset = l.position.bufferOffset
			l.position.globalOffset++
			l.position.globalLine++
			return true, true
		default:
			return false, true
		}
	}
	return false, l.isEnding // Not enough data unless we are at the end
}

func lineJumpsAndStartOfLastLine(b []byte) (uint64, int) {
	var jumps uint64
	lastJumpPos, previousCR := 0, 0
	for pos, c := range b {
		switch c {
		case '\r':
			previousCR = pos
			jumps++
			lastJumpPos = pos + 1
		case '\n':
			// We count \r\n as a single line jump. As upstream (built in
			// release mode, where pos - 1 wraps at 0), previous_cr starts
			// at 0, so a \n at index 1 is not counted.
			if pos == 0 || previousCR < pos-1 {
				jumps++
			}
			lastJumpPos = pos + 1
		}
	}
	return jumps, lastJumpPos
}

func columnFromBytes(b []byte) uint64 {
	validUpTo, _, _ := utf8Error(b)
	return uint64(utf8.RuneCount(b[:validUpTo]))
}

// ruleRecognizer is a push-down recognizer fed with tokens. Port of
// oxttl's RuleRecognizer; the context is part of the recognizer.
type ruleRecognizer interface {
	recognizeNext(tok token, lineJump bool, results *[]rdf.Quad, errors *[]string)
	recognizeEnd(results *[]rdf.Quad, errors *[]string)
	errorRecoveryState()
	lexerOptions() *lexerOptions
}

// parser runs a rule recognizer over a lexer. Results and errors are
// stacks, as upstream: when one token produces several, they come out in
// reverse order.
type parser struct {
	lexer   lexer
	rules   ruleRecognizer
	ended   bool // upstream: state is None
	results []rdf.Quad
	errors  []string
}

func (p *parser) isEnd() bool {
	return p.ended && len(p.results) == 0 && len(p.errors) == 0
}

// parseNext returns the next quad or error. ok is false when more data is
// needed, or at the end.
func (p *parser) parseNext() (q rdf.Quad, err error, ok bool) {
	for {
		if n := len(p.errors); n > 0 {
			msg := p.errors[n-1]
			p.errors = p.errors[:n-1]
			start, end := p.lexer.lastTokenLocation()
			return rdf.Quad{}, newSyntaxError(start, end, strings.ReplaceAll(msg, "TOKEN", p.lexer.lastTokenSource())), true
		}
		if n := len(p.results); n > 0 {
			q := p.results[n-1]
			p.results[n-1] = rdf.Quad{}
			p.results = p.results[:n-1]
			return q, nil, true
		}
		tok, lineJump, serr, got := p.lexer.parseNext(p.rules.lexerOptions())
		if got {
			if serr != nil {
				if !p.ended {
					p.rules.errorRecoveryState()
				}
				return rdf.Quad{}, serr, true
			}
			if !p.ended {
				p.rules.recognizeNext(tok, lineJump, &p.results, &p.errors)
			}
			continue
		}
		if !p.lexer.isEnd() || p.ended {
			return rdf.Quad{}, nil, false
		}
		p.ended = true
		p.rules.recognizeEnd(&p.results, &p.errors)
	}
}

// readerIterator feeds a parser from an io.Reader. Port of ReaderIterator.
type readerIterator struct {
	reader io.Reader
	parser parser
	err    error // sticky I/O error
}

// next returns the next quad, a syntax error, an I/O error, or ok=false at
// the end.
//
// divergence: after an I/O error upstream would read again on the next
// call; here the error ends the input.
func (it *readerIterator) next() (rdf.Quad, error, bool) {
	for it.err == nil && !it.parser.isEnd() {
		if q, err, ok := it.parser.parseNext(); ok {
			return q, err, true
		}
		if err := it.parser.lexer.extendFromReader(it.reader); err != nil {
			it.err = err
			return rdf.Quad{}, err, true
		}
	}
	return rdf.Quad{}, nil, false
}
