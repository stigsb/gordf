package rdfxml

// A small XML tokenizer: a port of the parts of quick-xml 0.37 that
// oxrdfxml 0.2.3 uses (NsReader with expand_empty_elements, the attribute
// iterator, escape and unescape).
//
// divergence: upstream uses quick-xml; this package does not use
// encoding/xml either. encoding/xml normalizes line endings, hides the raw
// attribute bytes that XML literals copy, checks well-formedness rules
// quick-xml does not (and the reverse), and would make accepted inputs and
// literal values differ from oxrdfxml's. The tokenizer below reproduces
// quick-xml's event boundaries, its errors, and its leniency.

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

type eventKind uint8

const (
	evStart eventKind = iota
	evEnd
	evText
	evCData
	evComment
	evPI
	evDecl
	evDocType
	evEOF
)

// xmlEvent is one quick-xml event. Its data is only valid until the next
// call to readEvent.
type xmlEvent struct {
	kind eventKind
	// evStart: the bytes between "<" and ">" without a trailing "/";
	// evEnd: the name; others: the content.
	data    []byte
	nameLen int // evStart and evDecl: length of the name in data
}

// name returns the qualified name of a start event.
func (e *xmlEvent) name() []byte { return e.data[:e.nameLen] }

type parseState uint8

const (
	stateInit parseState = iota
	stateInsideText
	stateInsideMarkup
	stateInsideEmpty
	stateDone
)

// xmlErrorKind mirrors the variants of quick_xml::Error that can happen
// here.
type xmlErrorKind uint8

const (
	xmlErrIO xmlErrorKind = iota
	xmlErrSyntax
	xmlErrIllFormed
	xmlErrAttr
	xmlErrEncoding
	xmlErrEscape
	xmlErrNamespace
)

// xmlError is a quick_xml::Error. Its message is quick-xml's Display.
type xmlError struct {
	kind xmlErrorKind
	msg  string
	err  error
}

func (e *xmlError) Error() string {
	switch e.kind {
	case xmlErrIO:
		return "I/O error: " + e.err.Error()
	case xmlErrSyntax:
		return "syntax error: " + e.msg
	case xmlErrIllFormed:
		return "ill-formed document: " + e.msg
	case xmlErrAttr:
		return "error while parsing attribute: " + e.msg
	}
	return e.msg
}

func (e *xmlError) Unwrap() error { return e.err }

func syntaxErr(msg string) *xmlError    { return &xmlError{kind: xmlErrSyntax, msg: msg} }
func illFormedErr(msg string) *xmlError { return &xmlError{kind: xmlErrIllFormed, msg: msg} }

const (
	msgInvalidBangMarkup   = "unknown or missed symbol in markup"
	msgUnclosedPIOrXMLDecl = "processing instruction or xml declaration not closed: `?>` not found before end of input"
	msgUnclosedComment     = "comment not closed: `-->` not found before end of input"
	msgUnclosedDoctype     = "DOCTYPE not closed: `>` not found before end of input"
	msgUnclosedCData       = "CDATA not closed: `]]>` not found before end of input"
	msgUnclosedTag         = "tag not closed: `>` not found before end of input"
	msgMissingDoctypeName  = "`<!DOCTYPE>` declaration does not contain a name of a document type"
)

// decodeUTF8 is quick-xml's Decoder::decode without the encoding feature:
// the bytes must be valid UTF-8.
func decodeUTF8(b []byte) (string, error) {
	if !utf8.Valid(b) {
		return "", &xmlError{kind: xmlErrEncoding, msg: "cannot decode input using UTF-8: " + utf8ErrorMessage(b)}
	}
	return string(b), nil
}

// utf8ErrorMessage is the Display of Rust's Utf8Error for b, which must not
// be valid UTF-8.
func utf8ErrorMessage(b []byte) string {
	i := 0
	for i < len(b) {
		r, n := utf8.DecodeRune(b[i:])
		if r != utf8.RuneError || n != 1 {
			i += n
			continue
		}
		// Rust's maximal-subpart error length (core::str::validations).
		cont := func(j int, lo, hi byte) (bad, missing bool) {
			if i+j >= len(b) {
				return false, true
			}
			return b[i+j] < lo || b[i+j] > hi, false
		}
		var lo1, hi1 byte = 0x80, 0xBF
		width := 0
		switch c := b[i]; {
		case c >= 0xC2 && c <= 0xDF:
			width = 2
		case c == 0xE0:
			width, lo1 = 3, 0xA0
		case c == 0xED:
			width, hi1 = 3, 0x9F
		case c >= 0xE1 && c <= 0xEF:
			width = 3
		case c == 0xF0:
			width, lo1 = 4, 0x90
		case c == 0xF4:
			width, hi1 = 4, 0x8F
		case c >= 0xF1 && c <= 0xF3:
			width = 4
		}
		errLen := 1
		for j := 1; j < width; j++ {
			lo, hi := byte(0x80), byte(0xBF)
			if j == 1 {
				lo, hi = lo1, hi1
			}
			bad, missing := cont(j, lo, hi)
			if missing {
				return fmt.Sprintf("incomplete utf-8 byte sequence from index %d", i)
			}
			if bad {
				break
			}
			errLen++
		}
		return fmt.Sprintf("invalid utf-8 sequence of %d bytes from index %d", errLen, i)
	}
	return "invalid utf-8"
}

// isXMLWhitespace is quick-xml's is_whitespace.
func isXMLWhitespace(b byte) bool { return b == ' ' || b == '\r' || b == '\n' || b == '\t' }

// nameLen is quick-xml's name_len: the length of the first word.
func nameLen(b []byte) int {
	for i, c := range b {
		if isXMLWhitespace(c) {
			return i
		}
	}
	return len(b)
}

// xmlReader is quick-xml's NsReader over a buffered reader, configured as
// oxrdfxml configures it (expand_empty_elements, defaults otherwise).
type xmlReader struct {
	r      *bufio.Reader
	offset uint64
	state  parseState
	// names of open elements, for check_end_names
	opened [][]byte
	buf    []byte

	ns         nsResolver
	pendingPop bool
}

func newXMLReader(r io.Reader) *xmlReader {
	br, ok := r.(*bufio.Reader)
	if !ok {
		br = bufio.NewReader(r)
	}
	return &xmlReader{r: br, ns: newNSResolver()}
}

// readEvent is NsReader::read_event_into.
func (x *xmlReader) readEvent() (xmlEvent, error) {
	if x.pendingPop {
		x.ns.pop()
		x.pendingPop = false
	}
	ev, err := x.readRawEvent()
	if err != nil {
		return ev, err
	}
	switch ev.kind {
	case evStart:
		if err := x.ns.push(&ev); err != nil {
			return xmlEvent{}, err
		}
	case evEnd:
		x.pendingPop = true
	}
	return ev, nil
}

// readRawEvent is Reader::read_event_impl.
func (x *xmlReader) readRawEvent() (ev xmlEvent, err error) {
	x.buf = x.buf[:0]
	ev, err = x.readRawEventInner()
	if err != nil {
		var xe *xmlError
		if !errors.As(err, &xe) || xe.kind != xmlErrIllFormed {
			x.state = stateDone
		}
	} else if ev.kind == evEOF {
		x.state = stateDone
	}
	return ev, err
}

func (x *xmlReader) readRawEventInner() (xmlEvent, error) {
	for {
		switch x.state {
		case stateInit:
			if b, err := x.r.Peek(3); err == nil && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
				x.discard(3)
			} else if err != nil && err != io.EOF && err != bufio.ErrBufferFull {
				return xmlEvent{}, &xmlError{kind: xmlErrIO, err: err}
			}
			x.state = stateInsideText
		case stateInsideText:
			text, markup, err := x.readText()
			if err != nil {
				return xmlEvent{}, &xmlError{kind: xmlErrIO, err: err}
			}
			if markup {
				x.state = stateInsideMarkup
				if len(text) == 0 {
					continue
				}
				return xmlEvent{kind: evText, data: text}, nil
			}
			x.state = stateDone
			if len(text) == 0 {
				return xmlEvent{kind: evEOF}, nil
			}
			return xmlEvent{kind: evText, data: text}, nil
		case stateInsideMarkup:
			return x.readUntilClose()
		case stateInsideEmpty:
			x.state = stateInsideText
			name := x.opened[len(x.opened)-1]
			x.opened = x.opened[:len(x.opened)-1]
			return xmlEvent{kind: evEnd, data: name}, nil
		default:
			return xmlEvent{kind: evEOF}, nil
		}
	}
}

func (x *xmlReader) discard(n int) {
	d, _ := x.r.Discard(n)
	x.offset += uint64(d)
}

func (x *xmlReader) readByte() (byte, error) {
	b, err := x.r.ReadByte()
	if err == nil {
		x.offset++
	}
	return b, err
}

// readText reads up to the next "<", which it consumes. markup reports
// whether a "<" was found before the end of the input.
func (x *xmlReader) readText() (text []byte, markup bool, err error) {
	for {
		chunk, err := x.r.ReadSlice('<')
		x.offset += uint64(len(chunk))
		switch err {
		case nil:
			x.buf = append(x.buf, chunk[:len(chunk)-1]...)
			return x.buf, true, nil
		case bufio.ErrBufferFull:
			x.buf = append(x.buf, chunk...)
		case io.EOF:
			x.buf = append(x.buf, chunk...)
			return x.buf, false, nil
		default:
			return nil, false, err
		}
	}
}

// readUntilClose is quick-xml's read_until_close: the "<" is consumed.
func (x *xmlReader) readUntilClose() (xmlEvent, error) {
	x.state = stateInsideText
	b, err := x.r.Peek(1)
	if err != nil {
		if err == io.EOF {
			return xmlEvent{}, syntaxErr(msgUnclosedTag)
		}
		return xmlEvent{}, &xmlError{kind: xmlErrIO, err: err}
	}
	switch b[0] {
	case '!':
		return x.readBang()
	case '/':
		if err := x.readElement(); err != nil {
			return xmlEvent{}, err
		}
		return x.emitEnd(x.buf)
	case '?':
		if err := x.readPI(); err != nil {
			return xmlEvent{}, err
		}
		return x.emitQuestionMark(x.buf)
	default:
		if err := x.readElement(); err != nil {
			return xmlEvent{}, err
		}
		return x.emitStart(x.buf), nil
	}
}

func ioOrEOF(err error, eof string) error {
	if err == io.EOF {
		return syntaxErr(eof)
	}
	return &xmlError{kind: xmlErrIO, err: err}
}

// readElement reads up to the ">" that is not inside quotes, which it
// consumes but leaves out of x.buf (quick-xml's ElementParser).
func (x *xmlReader) readElement() error {
	var quote byte
	for {
		c, err := x.readByte()
		if err != nil {
			return ioOrEOF(err, msgUnclosedTag)
		}
		switch {
		case quote == 0 && c == '>':
			return nil
		case quote == 0 && (c == '\'' || c == '"'):
			quote = c
		case quote != 0 && c == quote:
			quote = 0
		}
		x.buf = append(x.buf, c)
	}
}

// readPI reads up to "?>" (quick-xml's PiParser): x.buf gets everything
// from the "?" after "<" to the "?" before ">".
func (x *xmlReader) readPI() error {
	for {
		c, err := x.readByte()
		if err != nil {
			return ioOrEOF(err, msgUnclosedPIOrXMLDecl)
		}
		if c == '>' && len(x.buf) > 0 && x.buf[len(x.buf)-1] == '?' {
			return nil
		}
		x.buf = append(x.buf, c)
	}
}

// readBang is read_bang_element followed by emit_bang.
func (x *xmlReader) readBang() (xmlEvent, error) {
	c, _ := x.readByte() // the '!'
	x.buf = append(x.buf, c)
	next, err := x.r.Peek(1)
	if err != nil && err != io.EOF {
		return xmlEvent{}, &xmlError{kind: xmlErrIO, err: err}
	}
	var kind byte
	if len(next) == 1 {
		switch next[0] {
		case '[':
			kind = '['
		case '-':
			kind = '-'
		case 'D', 'd':
			kind = 'D'
		}
	}
	var unclosed string
	switch kind {
	case '[':
		unclosed = msgUnclosedCData
	case '-':
		unclosed = msgUnclosedComment
	case 'D':
		unclosed = msgUnclosedDoctype
	default:
		return xmlEvent{}, syntaxErr(msgInvalidBangMarkup)
	}
	balance := 0
	for {
		c, err := x.readByte()
		if err != nil {
			return xmlEvent{}, ioOrEOF(err, unclosed)
		}
		done := false
		switch kind {
		case '-':
			// '>' at index > 4 of "!...", after "--"
			done = c == '>' && len(x.buf) > 4 && bytes.HasSuffix(x.buf, []byte("--"))
		case '[':
			done = c == '>' && bytes.HasSuffix(x.buf, []byte("]]"))
		case 'D':
			if c == '<' {
				balance++
			} else if c == '>' {
				if balance == 0 {
					done = true
				} else {
					balance--
				}
			}
		}
		if done {
			break
		}
		x.buf = append(x.buf, c)
	}
	buf := x.buf
	switch {
	case kind == '-' && bytes.HasPrefix(buf, []byte("!--")):
		return xmlEvent{kind: evComment, data: buf[3 : len(buf)-2]}, nil
	case kind == '[' && bytes.HasPrefix(buf, []byte("![CDATA[")):
		return xmlEvent{kind: evCData, data: buf[8 : len(buf)-2]}, nil
	case kind == 'D' && len(buf) >= 8 && strings.EqualFold(string(buf[:8]), "!DOCTYPE"):
		for i := 8; i < len(buf); i++ {
			if !isXMLWhitespace(buf[i]) {
				return xmlEvent{kind: evDocType, data: buf[i:]}, nil
			}
		}
		return xmlEvent{}, illFormedErr(msgMissingDoctypeName)
	}
	return xmlEvent{}, syntaxErr(unclosed)
}

func (x *xmlReader) emitEnd(buf []byte) (xmlEvent, error) {
	name := buf[1:]
	// trim_markup_names_in_closing_tags
	end := len(name)
	for end > 0 && isXMLWhitespace(name[end-1]) {
		end--
	}
	if end > 0 {
		name = name[:end]
	}
	if len(x.opened) == 0 {
		return xmlEvent{}, illFormedErr(fmt.Sprintf("close tag `</%s>` does not match any open tag", lossy(name)))
	}
	expected := x.opened[len(x.opened)-1]
	x.opened = x.opened[:len(x.opened)-1]
	if !bytes.Equal(name, expected) {
		return xmlEvent{}, illFormedErr(fmt.Sprintf("expected `</%s>`, but `</%s>` was found", lossy(expected), lossy(name)))
	}
	return xmlEvent{kind: evEnd, data: name}, nil
}

// lossy is quick-xml's `decode(...).unwrap_or_default()` for messages.
func lossy(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	return ""
}

func (x *xmlReader) emitQuestionMark(buf []byte) (xmlEvent, error) {
	if len(buf) > 1 && buf[len(buf)-1] == '?' {
		content := buf[1 : len(buf)-1]
		if bytes.HasPrefix(content, []byte("xml")) && (len(content) == 3 || isXMLWhitespace(content[3])) {
			return xmlEvent{kind: evDecl, data: content, nameLen: 3}, nil
		}
		return xmlEvent{kind: evPI, data: content, nameLen: nameLen(content)}, nil
	}
	return xmlEvent{}, syntaxErr(msgUnclosedPIOrXMLDecl)
}

func (x *xmlReader) emitStart(content []byte) xmlEvent {
	if c, ok := bytes.CutSuffix(content, []byte("/")); ok {
		ev := xmlEvent{kind: evStart, data: c, nameLen: nameLen(c)}
		x.state = stateInsideEmpty
		x.opened = append(x.opened, bytes.Clone(ev.name()))
		return ev
	}
	ev := xmlEvent{kind: evStart, data: content, nameLen: nameLen(content)}
	x.opened = append(x.opened, bytes.Clone(ev.name()))
	return ev
}

// attr is one attribute: its qualified name and its raw (escaped) value.
type attr struct {
	key, value []byte
}

// attrIter is quick-xml's Attributes iterator in XML (not HTML) mode.
type attrIter struct {
	b      []byte
	state  int // attrNext, attrDone, attrSkipValue or attrSkipEqValue
	skip   int // the offset that goes with state
	checks bool
	keys   [][]byte
}

const (
	attrNext = iota
	attrDone
	attrSkipValue
	attrSkipEqValue
)

func newAttrIter(ev *xmlEvent, checks bool) *attrIter {
	return &attrIter{b: ev.data, state: attrNext, skip: ev.nameLen, checks: checks}
}

func (it *attrIter) attrErr(format string, args ...any) error {
	return &xmlError{kind: xmlErrAttr, msg: fmt.Sprintf(format, args...)}
}

func (it *attrIter) skipValue(offset int) (int, bool) {
	for i := offset; i < len(it.b); i++ {
		if isXMLWhitespace(it.b[i]) {
			return i, true
		}
	}
	return 0, false
}

func (it *attrIter) skipEqValue(offset int) (int, bool) {
	i := offset
	for i < len(it.b) && isXMLWhitespace(it.b[i]) {
		i++
	}
	if i == len(it.b) {
		return 0, false
	}
	q := it.b[i]
	if q != '"' && q != '\'' {
		return it.skipValue(i)
	}
	for j := i + 1; j < len(it.b); j++ {
		if it.b[j] == q {
			return j, true
		}
	}
	return 0, false
}

// next returns the next attribute; ok is false at the end.
func (it *attrIter) next() (a attr, ok bool, err error) {
	var pos int
	switch it.state {
	case attrDone:
		return attr{}, false, nil
	case attrNext:
		pos = it.skip
	case attrSkipValue:
		p, ok := it.skipValue(it.skip)
		if !ok {
			return attr{}, false, nil
		}
		pos = p
	case attrSkipEqValue:
		p, ok := it.skipEqValue(it.skip)
		if !ok {
			return attr{}, false, nil
		}
		pos = p
	}
	b := it.b
	for pos < len(b) && isXMLWhitespace(b[pos]) {
		pos++
	}
	if pos >= len(b) {
		it.state = attrDone
		return attr{}, false, nil
	}
	startKey := pos
	// The search for the end of the key starts after its first byte, so a
	// key may start with '='.
	pos++
	for pos < len(b) && b[pos] != '=' && !isXMLWhitespace(b[pos]) {
		pos++
	}
	if pos >= len(b) {
		it.state = attrDone
		return attr{}, true, it.attrErr("position %d: attribute key must be directly followed by `=` or space", len(b))
	}
	keyEnd := pos
	if b[pos] != '=' {
		for pos < len(b) && isXMLWhitespace(b[pos]) {
			pos++
		}
		if pos >= len(b) {
			it.state = attrDone
			return attr{}, true, it.attrErr("position %d: attribute key must be directly followed by `=` or space", len(b))
		}
		if b[pos] != '=' {
			it.state, it.skip = attrNext, pos
			return attr{}, true, it.attrErr("position %d: attribute key must be directly followed by `=` or space", pos)
		}
	}
	eq := pos
	key := b[startKey:keyEnd]
	if it.checks {
		for _, k := range it.keys {
			if bytes.Equal(k, key) {
				it.state, it.skip = attrSkipEqValue, eq
				prev := cap(b) - cap(k) // offset of k in b
				return attr{}, true, it.attrErr("position %d: duplicated attribute, previous declaration at position %d", startKey, prev)
			}
		}
		it.keys = append(it.keys, key)
	}
	pos = eq + 1
	for pos < len(b) && isXMLWhitespace(b[pos]) {
		pos++
	}
	if pos >= len(b) {
		it.state = attrDone
		return attr{}, true, it.attrErr("position %d: `=` must be followed by an attribute value", len(b))
	}
	q := b[pos]
	if q != '"' && q != '\'' {
		it.state, it.skip = attrSkipValue, pos
		return attr{}, true, it.attrErr("position %d: attribute value must be enclosed in `\"` or `'`", pos)
	}
	startValue := pos + 1
	end := bytes.IndexByte(b[startValue:], q)
	if end < 0 {
		it.state = attrDone
		return attr{}, true, it.attrErr("position %d: missing closing quote `%c` in attribute value", len(b), q)
	}
	end += startValue
	it.state, it.skip = attrNext, end+1
	return attr{key: key, value: b[startValue:end]}, true, nil
}

// splitQName splits a qualified name at its first ':'.
func splitQName(name []byte) (prefix []byte, hasPrefix bool, local []byte) {
	if i := bytes.IndexByte(name, ':'); i >= 0 {
		return name[:i], true, name[i+1:]
	}
	return nil, false, name
}

// Namespace resolution: quick-xml's NamespaceResolver.

const (
	xmlNamespace   = "http://www.w3.org/XML/1998/namespace"
	xmlnsNamespace = "http://www.w3.org/2000/xmlns/"
)

type nsBinding struct {
	prefix string // "" for the default namespace
	value  string // "" means unbound
	level  int
}

type nsResolver struct {
	bindings []nsBinding
	level    int
}

func newNSResolver() nsResolver {
	return nsResolver{bindings: []nsBinding{
		{prefix: "xml", value: xmlNamespace},
		{prefix: "xmlns", value: xmlnsNamespace},
	}}
}

// resolveKind is quick-xml's ResolveResult.
type resolveKind uint8

const (
	resolveUnbound resolveKind = iota
	resolveBound
	resolveUnknown
)

type resolved struct {
	kind resolveKind
	ns   string // namespace (Bound) or prefix (Unknown)
}

func (r *nsResolver) push(ev *xmlEvent) error {
	r.level++
	it := newAttrIter(ev, false)
	for {
		a, ok, err := it.next()
		if !ok || err != nil {
			break
		}
		k := a.key
		if !bytes.HasPrefix(k, []byte("xmlns")) {
			continue
		}
		var prefix string
		switch {
		case len(k) == 5:
		case k[5] == ':':
			prefix = string(k[6:])
		default:
			continue
		}
		v := string(a.value)
		if len(k) > 5 {
			switch {
			case prefix == "xml":
				if v != xmlNamespace {
					return &xmlError{kind: xmlErrNamespace, msg: "the namespace prefix 'xml' cannot be bound to '" + v + "'"}
				}
				continue
			case prefix == "xmlns":
				return &xmlError{kind: xmlErrNamespace, msg: "the namespace prefix 'xmlns' cannot be bound to '" + v + "'"}
			case v == xmlNamespace:
				return &xmlError{kind: xmlErrNamespace, msg: "the namespace prefix '" + prefix + "' cannot be bound to '" + xmlNamespace + "'"}
			case v == xmlnsNamespace:
				return &xmlError{kind: xmlErrNamespace, msg: "the namespace prefix '" + prefix + "' cannot be bound to '" + xmlnsNamespace + "'"}
			}
		}
		r.bindings = append(r.bindings, nsBinding{prefix: prefix, value: v, level: r.level})
	}
	return nil
}

func (r *nsResolver) pop() {
	r.level--
	for i := len(r.bindings) - 1; i >= 0; i-- {
		if r.bindings[i].level <= r.level {
			r.bindings = r.bindings[:i+1]
			return
		}
	}
	r.bindings = r.bindings[:0]
}

// resolve splits name and resolves its prefix. useDefault is true for
// element names and false for attribute names.
func (r *nsResolver) resolve(name []byte, useDefault bool) (resolved, []byte) {
	prefix, hasPrefix, local := splitQName(name)
	for i := len(r.bindings) - 1; i >= 0; i-- {
		n := &r.bindings[i]
		switch {
		case n.prefix == "" && !hasPrefix:
			if useDefault && n.value != "" {
				return resolved{kind: resolveBound, ns: n.value}, local
			}
			return resolved{kind: resolveUnbound}, local
		case n.prefix == "" || !hasPrefix || n.prefix != string(prefix):
			continue
		case n.value == "":
			return resolved{kind: resolveUnknown, ns: string(prefix)}, local
		default:
			return resolved{kind: resolveBound, ns: n.value}, local
		}
	}
	if hasPrefix {
		return resolved{kind: resolveUnknown, ns: string(prefix)}, local
	}
	return resolved{kind: resolveUnbound}, local
}

// prefixes is quick-xml's PrefixIter: the bound prefixes in scope, each
// once, in the order of their latest declaration. The prefix is "" for the
// default namespace.
func (r *nsResolver) prefixes(yield func(prefix, ns string) bool) {
outer:
	for i := 2; i < len(r.bindings); i++ {
		n := r.bindings[i]
		for _, later := range r.bindings[i+1:] {
			if later.prefix == n.prefix {
				continue outer
			}
		}
		if n.value == "" {
			continue
		}
		if !yield(n.prefix, n.value) {
			return
		}
	}
}

// escape is quick-xml's escape: it replaces < > & ' and ".
func appendEscaped(dst []byte, s string) []byte {
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '<':
			dst = append(dst, "&lt;"...)
		case '>':
			dst = append(dst, "&gt;"...)
		case '&':
			dst = append(dst, "&amp;"...)
		case '\'':
			dst = append(dst, "&apos;"...)
		case '"':
			dst = append(dst, "&quot;"...)
		default:
			dst = append(dst, c)
		}
	}
	return dst
}

// resolvePredefinedEntity is quick-xml's resolve_xml_entity.
func resolvePredefinedEntity(name string) (string, bool) {
	switch name {
	case "lt":
		return "<", true
	case "gt":
		return ">", true
	case "amp":
		return "&", true
	case "apos":
		return "'", true
	case "quot":
		return "\"", true
	}
	return "", false
}

func escapeErr(msg string) error { return &xmlError{kind: xmlErrEscape, msg: msg} }

// unescapeWith is quick-xml's unescape_with. Entities are not resolved
// recursively.
func unescapeWith(raw string, resolve func(string) (string, bool)) (string, error) {
	amp := strings.IndexByte(raw, '&')
	if amp < 0 {
		return raw, nil
	}
	var out strings.Builder
	out.Grow(len(raw))
	last := 0
	i := amp
	for {
		// i is at a '&'; the next '&' or ';' must be a ';'
		j := strings.IndexAny(raw[i+1:], "&;")
		if j < 0 || raw[i+1+j] != ';' {
			return "", escapeErr(fmt.Sprintf("Error while escaping character at range %d..%d: Cannot find ';' after '&'", i, len(raw)))
		}
		end := i + 1 + j
		out.WriteString(raw[last:i])
		pat := raw[i+1 : end]
		if num, ok := strings.CutPrefix(pat, "#"); ok {
			r, err := parseCharRef(num)
			if err != nil {
				return "", escapeErr("invalid character reference: " + err.Error())
			}
			out.WriteRune(r)
		} else if v, ok := resolve(pat); ok {
			out.WriteString(v)
		} else {
			return "", escapeErr(fmt.Sprintf("at %d..%d: unrecognized entity `%s`", i+1, end, pat))
		}
		last = end + 1
		next := strings.IndexByte(raw[last:], '&')
		if next < 0 {
			break
		}
		i = last + next
	}
	out.WriteString(raw[last:])
	return out.String(), nil
}

// parseCharRef is quick-xml's parse_number, with Rust's
// u32::from_str_radix and its error messages.
func parseCharRef(num string) (rune, error) {
	base := uint64(10)
	if h, ok := strings.CutPrefix(num, "x"); ok {
		num, base = h, 16
	}
	if num != "" && (num[0] == '+' || num[0] == '-') {
		return 0, errors.New("unexpected number sign")
	}
	if num == "" {
		return 0, errors.New("cannot parse integer from empty string")
	}
	var code uint64
	for i := 0; i < len(num); i++ {
		c := num[i]
		var d uint64
		switch {
		case c >= '0' && c <= '9':
			d = uint64(c - '0')
		case c >= 'a' && c <= 'z':
			d = uint64(c-'a') + 10
		case c >= 'A' && c <= 'Z':
			d = uint64(c-'A') + 10
		default:
			d = 99
		}
		if d >= base {
			return 0, errors.New("invalid digit found in string")
		}
		code = code*base + d
		if code > 0xFFFFFFFF {
			return 0, errors.New("number too large to fit in target type")
		}
	}
	if code == 0 {
		return 0, errors.New("0x0 character is not permitted in XML")
	}
	if code > utf8.MaxRune || code >= 0xD800 && code <= 0xDFFF {
		return 0, fmt.Errorf("`%d` is not a valid codepoint", code)
	}
	return rune(code), nil
}
