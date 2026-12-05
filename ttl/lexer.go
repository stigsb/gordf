package ttl

import (
	"bytes"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	iri "github.com/stigsb/goiri"
	"github.com/stigsb/gordf/internal/lex"
	"github.com/stigsb/gordf/langtag"
	"github.com/stigsb/gordf/rdf"
)

// Port of oxttl's lexer.rs: the token recognizer of N-Triples, N-Quads,
// Turtle and TriG.
//
// divergence: the N3 mode is not ported. Its only lexer differences are the
// "<=" and "<-" punctuations; variables ("?x") are still recognized in every
// mode, as upstream, and rejected by the grammar.

type tokenKind uint8

const (
	tokIRIRef tokenKind = iota
	tokPrefixedName
	tokVariable
	tokBlankNodeLabel
	tokString
	tokLongString
	tokInteger
	tokDecimal
	tokDouble
	tokLangTag
	tokPunctuation
	tokPlainKeyword
)

// token is oxttl's N3Token. value holds the IRI, the local name of a
// prefixed name, the variable name, the blank node label, the string value,
// the number, the language, the punctuation or the keyword.
type token struct {
	kind              tokenKind
	value             string
	prefix            string            // tokPrefixedName
	mightBeInvalidIRI bool              // tokPrefixedName
	direction         rdf.BaseDirection // tokLangTag
}

func (t token) isPunct(p string) bool { return t.kind == tokPunctuation && t.value == p }

func (t token) isKeyword(k string) bool { return t.kind == tokPlainKeyword && t.value == k }

func punct(p string) token { return token{kind: tokPunctuation, value: p} }

// debugString is the Rust Debug form of the token, used in one error
// message.
func (t token) debugString() string {
	q := rustDebugQuote
	switch t.kind {
	case tokIRIRef:
		return "IriRef(" + q(t.value) + ")"
	case tokPrefixedName:
		return fmt.Sprintf("PrefixedName { prefix: %s, local: %s, might_be_invalid_iri: %t }", q(t.prefix), q(t.value), t.mightBeInvalidIRI)
	case tokVariable:
		return "Variable(" + q(t.value) + ")"
	case tokBlankNodeLabel:
		return "BlankNodeLabel(" + q(t.value) + ")"
	case tokString:
		return "String(" + q(t.value) + ")"
	case tokLongString:
		return "LongString(" + q(t.value) + ")"
	case tokInteger:
		return "Integer(" + q(t.value) + ")"
	case tokDecimal:
		return "Decimal(" + q(t.value) + ")"
	case tokDouble:
		return "Double(" + q(t.value) + ")"
	case tokLangTag:
		dir := "None"
		switch t.direction {
		case rdf.LTR:
			dir = "Some(Ltr)"
		case rdf.RTL:
			dir = "Some(Rtl)"
		}
		return fmt.Sprintf("LangTag { language: %s, direction: %s }", q(t.value), dir)
	case tokPunctuation:
		return "Punctuation(" + q(t.value) + ")"
	default:
		return "PlainKeyword(" + q(t.value) + ")"
	}
}

// rustDebugQuote approximates Rust's Debug for str.
//
// divergence: Rust escapes grapheme extenders and uses its own printable
// table; this uses unicode.IsPrint. Only error messages are affected.
func rustDebugQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case 0:
			b.WriteString(`\0`)
		default:
			if unicode.IsPrint(r) {
				b.WriteRune(r)
			} else {
				fmt.Fprintf(&b, `\u{%x}`, r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

type lexerMode uint8

const (
	modeNTriples lexerMode = iota
	modeTurtle
)

type lexerOptions struct {
	baseIRI    iri.IRI
	hasBaseIRI bool
}

type n3Lexer struct {
	mode    lexerMode
	lenient bool
}

// lexResult is what recognizeNextToken returns when it recognizes
// something: the number of bytes consumed, and a token or an error.
type lexResult struct {
	consumed int
	tok      token
	err      *tokenError
}

func okTok(consumed int, tok token) (lexResult, bool) {
	return lexResult{consumed: consumed, tok: tok}, true
}

func errTok(consumed int, err *tokenError) (lexResult, bool) {
	return lexResult{consumed: consumed, err: err}, true
}

func needMore() (lexResult, bool) { return lexResult{}, false }

func at(data []byte, i int) (byte, bool) {
	if i < len(data) {
		return data[i], true
	}
	return 0, false
}

// recognizeNextToken recognizes the token at the start of data, which is
// not empty. It returns false if more data is needed.
func (l *n3Lexer) recognizeNextToken(data []byte, isEnding bool, options *lexerOptions) (int, token, *tokenError, bool) {
	r, ok := l.recognize(data, isEnding, options)
	return r.consumed, r.tok, r.err, ok
}

func (l *n3Lexer) recognize(data []byte, isEnding bool, options *lexerOptions) (lexResult, bool) {
	if len(data) == 0 {
		return needMore()
	}
	switch data[0] {
	case '<':
		c1, ok := at(data, 1)
		if !ok {
			return needMore()
		}
		if c1 == '<' {
			c2, ok := at(data, 2)
			if !ok {
				return needMore()
			}
			if c2 == '(' {
				return okTok(3, punct("<<("))
			}
			return okTok(2, punct("<<"))
		}
		return l.recognizeIRI(data, options)
	case '>':
		c1, ok := at(data, 1)
		if !ok {
			return needMore()
		}
		if c1 == '>' {
			return okTok(2, punct(">>"))
		}
		return okTok(1, punct(">"))
	case '_':
		c1, ok := at(data, 1)
		if !ok {
			return needMore()
		}
		if c1 == ':' {
			return recognizeBlankNodeLabel(data, isEnding)
		}
		return errTok(1, tokErr(0, 1, fmt.Sprintf("Unexpected character '%c'", rune(c1))))
	case '"':
		if l.mode != modeNTriples {
			c1, ok := at(data, 1)
			if !ok {
				return needMore()
			}
			if c1 == '"' {
				c2, ok := at(data, 2)
				if !ok {
					return needMore()
				}
				if c2 == '"' {
					return l.recognizeLongString(data, '"')
				}
			}
		}
		return l.recognizeString(data, '"')
	case '\'':
		if l.mode == modeNTriples {
			break
		}
		c1, ok := at(data, 1)
		if !ok {
			return needMore()
		}
		if c1 == '\'' {
			c2, ok := at(data, 2)
			if !ok {
				return needMore()
			}
			if c2 == '\'' {
				return l.recognizeLongString(data, '\'')
			}
		}
		return l.recognizeString(data, '\'')
	case '@':
		return l.recognizeLangTag(data)
	case '.':
		c1, ok := at(data, 1)
		switch {
		case ok && lex.IsDigit(c1):
			return recognizeNumber(data, isEnding)
		case ok:
			return okTok(1, punct("."))
		case isEnding:
			return okTok(1, punct("."))
		default:
			return needMore()
		}
	case '^':
		c1, ok := at(data, 1)
		if !ok {
			return needMore()
		}
		if c1 == '^' {
			return okTok(2, punct("^^"))
		}
		return okTok(1, punct("^"))
	case '(':
		return okTok(1, punct("("))
	case ')':
		c1, ok := at(data, 1)
		if !ok {
			return needMore()
		}
		if c1 == '>' {
			c2, ok := at(data, 2)
			if !ok {
				return needMore()
			}
			if c2 == '>' {
				return okTok(3, punct(")>>"))
			}
		}
		return okTok(1, punct(")"))
	case '[':
		return okTok(1, punct("["))
	case ']':
		return okTok(1, punct("]"))
	case '{':
		c1, ok := at(data, 1)
		if !ok {
			return needMore()
		}
		if c1 == '|' {
			return okTok(2, punct("{|"))
		}
		return okTok(1, punct("{"))
	case '}':
		return okTok(1, punct("}"))
	case ',':
		return okTok(1, punct(","))
	case ';':
		return okTok(1, punct(";"))
	case '!':
		return okTok(1, punct("!"))
	case '|':
		c1, ok := at(data, 1)
		if !ok {
			return needMore()
		}
		if c1 == '}' {
			return okTok(2, punct("|}"))
		}
		return okTok(1, punct("|"))
	case '=':
		c1, ok := at(data, 1)
		if !ok {
			return needMore()
		}
		if c1 == '>' {
			return okTok(2, punct("=>"))
		}
		return okTok(1, punct("="))
	case '~':
		return okTok(1, punct("~"))
	case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9', '+', '-':
		return recognizeNumber(data, isEnding)
	case '?':
		return l.recognizeVariable(data, isEnding)
	}
	return l.recognizePNameOrKeyword(data, isEnding)
}

func (l *n3Lexer) recognizeIRI(data []byte, options *lexerOptions) (lexResult, bool) {
	// [18] IRIREF  ::=  '<' ([^#x00-#x20<>"{}|^`\] | UCHAR)* '>' /* #x00=NULL #01-#x1F=control codes #x20=space */
	var buf []byte
	i := 1
	for {
		end := indexAny2(data[i:], '>', '\\')
		if end < 0 {
			return needMore()
		}
		buf = append(buf, data[i:i+end]...)
		i += end
		if data[i] == '>' {
			tok, err := l.parseIRI(buf, 0, i+1, options)
			if err != nil {
				return errTok(i+1, err)
			}
			return okTok(i+1, tok)
		}
		additional, c, err, ok := l.recognizeEscape(data[i:], i, false)
		if !ok {
			return needMore()
		}
		i += additional + 1
		if err != nil {
			return errTok(i, err)
		}
		buf = utf8.AppendRune(buf, c)
	}
}

func (l *n3Lexer) parseIRI(b []byte, start, end int, options *lexerOptions) (token, *tokenError) {
	s, err := stringFromUTF8(b, start, end)
	if err != nil {
		return token{}, err
	}
	switch {
	case options.hasBaseIRI && l.lenient:
		s = options.baseIRI.ResolveUnchecked(s).String()
	case options.hasBaseIRI:
		resolved, rerr := options.baseIRI.Resolve(s)
		if rerr != nil {
			return token{}, tokErr(start, end, rerr.Error())
		}
		s = resolved.String()
	case !l.lenient:
		if _, perr := iri.Parse(s); perr != nil {
			return token{}, tokErr(start, end, perr.Error())
		}
	}
	return token{kind: tokIRIRef, value: s}, nil
}

func (l *n3Lexer) recognizePNameOrKeyword(data []byte, isEnding bool) (lexResult, bool) {
	// [139s]  PNAME_NS   ::=  PN_PREFIX? ':'
	// [140s]  PNAME_LN   ::=  PNAME_NS PN_LOCAL
	// [167s]  PN_PREFIX  ::=  PN_CHARS_BASE ((PN_CHARS | '.')* PN_CHARS)?
	i := 0
	for {
		c, consumed, err, ok := recognizeUnicodeChar(data[i:], i)
		if ok {
			if err != nil {
				return errTok(err.end, err)
			}
			if c == ':' {
				i += consumed
				break
			} else if i == 0 {
				if !lex.IsPNCharsBase(c) {
					return errTok(consumed, tokErr(0, consumed, fmt.Sprintf("'%c' is not allowed at the beginning of a prefix name", c)))
				}
				i += consumed
			} else if lex.IsPNChars(c) || c == '.' {
				i += consumed
			} else {
				for i > 0 && data[i-1] == '.' {
					i--
				}
				return okTok(i, token{kind: tokPlainKeyword, value: string(data[:i])})
			}
		} else if isEnding {
			for i > 0 && data[i-1] == '.' {
				i--
			}
			if i == 0 {
				return errTok(1, tokErr(0, 1, fmt.Sprintf("Unexpected byte %d", data[0])))
			}
			return okTok(i, token{kind: tokPlainKeyword, value: string(data[:i])})
		} else {
			return needMore()
		}
	}
	pnPrefix := string(data[:i-1])
	if strings.HasSuffix(pnPrefix, ".") {
		return errTok(i, tokErr(0, i, fmt.Sprintf("'%s' is not a valid prefix: prefixes are not allowed to end with '.'", pnPrefix)))
	}
	r, ok := l.recognizeOptionalPNLocal(data[i:], isEnding)
	if !ok {
		return needMore()
	}
	// As upstream, error locations inside the local name are not shifted
	// by the prefix length.
	r.consumed += i
	if r.err == nil {
		r.tok.prefix = pnPrefix
	}
	return r, true
}

func (l *n3Lexer) recognizeVariable(data []byte, isEnding bool) (lexResult, bool) {
	// [36]  QUICK_VAR_NAME  ::=  "?" PN_LOCAL
	r, ok := l.recognizeOptionalPNLocal(data[1:], isEnding)
	if !ok {
		return needMore()
	}
	consumed := r.consumed
	r.consumed++
	if r.err == nil {
		if r.tok.value == "" {
			r.err = tokErr(0, consumed, "A variable name is not allowed to be empty")
		} else {
			r.tok = token{kind: tokVariable, value: r.tok.value}
		}
	}
	return r, true
}

// recognizeOptionalPNLocal returns a tokPrefixedName token without prefix.
func (l *n3Lexer) recognizeOptionalPNLocal(data []byte, isEnding bool) (lexResult, bool) {
	// [168s]  PN_LOCAL  ::=  (PN_CHARS_U | ':' | [0-9] | PLX) ((PN_CHARS | '.' | ':' | PLX)* (PN_CHARS | ':' | PLX))?
	i := 0
	var buffer []byte // Buffer if there are some escaped characters
	hasBuffer := false
	positionThatIsAlreadyInBuffer := 0
	mightBeInvalidIRI := false
	endsWithUnescapedDot := 0
	result := func(consumed int, local string) (lexResult, bool) {
		return okTok(consumed, token{kind: tokPrefixedName, value: local, mightBeInvalidIRI: mightBeInvalidIRI})
	}
	for {
		c, consumed, err, ok := recognizeUnicodeChar(data[i:], i)
		if ok {
			if err != nil {
				return errTok(err.end, err)
			}
			switch {
			case c == '%':
				i++
				a, ok := at(data, i)
				if !ok {
					return needMore()
				}
				i++
				b, ok := at(data, i)
				if !ok {
					return needMore()
				}
				if !lex.IsHex(a) || !lex.IsHex(b) {
					return errTok(i+1, tokErr(i-2, i+1, fmt.Sprintf("escapes in IRIs should be %% followed by two hexadecimal characters, found '%%%c%c'", rune(a), rune(b))))
				}
				i++
				endsWithUnescapedDot = 0
			case c == '\\':
				i++
				a, ok := at(data, i)
				if !ok {
					return needMore()
				}
				if l.lenient || lex.IsPNLocalEscIRISafe(a) {
					// ok to escape
				} else if lex.IsPNLocalEscIRIUnsafe(a) {
					// ok to escape but requires IRI validation
					mightBeInvalidIRI = true
				} else {
					return errTok(i+1, tokErr(i, i+1, fmt.Sprintf("The character that are allowed to be escaped in IRIs are _~.-!$&'()*+,;=/?#@%%, found '%c'", rune(a))))
				}
				hasBuffer = true
				// We add the missing bytes
				if i-positionThatIsAlreadyInBuffer > 1 {
					buffer = append(buffer, data[positionThatIsAlreadyInBuffer:i-1]...)
				}
				// As upstream, the escaped byte is read as a Latin-1 char.
				buffer = utf8.AppendRune(buffer, rune(a))
				i++
				positionThatIsAlreadyInBuffer = i
				endsWithUnescapedDot = 0
			case i == 0:
				if !(lex.IsPNCharsU(c) || c == ':' || c >= '0' && c <= '9') {
					return result(0, "")
				}
				if !l.lenient {
					mightBeInvalidIRI = mightBeInvalidIRI || lex.IsPNCharsBaseButNotValidIRI(c) || c == ':'
				}
				i += consumed
			case lex.IsPNChars(c) || c == ':':
				if !l.lenient {
					mightBeInvalidIRI = mightBeInvalidIRI || lex.IsPNCharsBaseButNotValidIRI(c) || c == ':'
				}
				i += consumed
				endsWithUnescapedDot = 0
			case c == '.':
				i += consumed
				endsWithUnescapedDot++
			default:
				var local string
				if hasBuffer {
					buffer = append(buffer, data[positionThatIsAlreadyInBuffer:i]...)
					// We do not include the last dots
					buffer = buffer[:len(buffer)-endsWithUnescapedDot]
					local = string(buffer)
				} else {
					local = string(data[:i-endsWithUnescapedDot])
				}
				i -= endsWithUnescapedDot
				return result(i, local)
			}
		} else if isEnding {
			var local string
			if hasBuffer {
				// As upstream, the bytes after the last escape are not
				// added to the buffer here.
				// We do not include the last dot
				for len(buffer) > 0 && buffer[len(buffer)-1] == '.' {
					buffer = buffer[:len(buffer)-1]
					i--
				}
				local = string(buffer)
			} else {
				d := data[:i]
				// We do not include the last dot
				for len(d) > 0 && d[len(d)-1] == '.' {
					d = d[:len(d)-1]
					i--
				}
				local = string(d)
			}
			return result(i, local)
		} else {
			return needMore()
		}
	}
}

func recognizeBlankNodeLabel(data []byte, isEnding bool) (lexResult, bool) {
	// [141s]  BLANK_NODE_LABEL  ::=  '_:' (PN_CHARS_U | [0-9]) ((PN_CHARS | '.')* PN_CHARS)?
	label := func(i int) (lexResult, bool) {
		return okTok(i, token{kind: tokBlankNodeLabel, value: string(data[2:i])})
	}
	i := 2
	for {
		c, consumed, err, ok := recognizeUnicodeChar(data[i:], i)
		if !ok {
			break
		}
		if err != nil {
			return errTok(err.end, err)
		}
		if i == 2 && lex.IsBlankNodeLabelStart(c) || i > 2 && lex.IsPNChars(c) {
			// Ok
		} else if i == 2 {
			return errTok(i, tokErr(0, i, "A blank node ID cannot be empty"))
		} else if c == '.' {
			if data[i-1] == '.' {
				return label(i - 1)
			}
		} else if data[i-1] == '.' {
			return label(i - 1)
		} else {
			return label(i)
		}
		i += consumed
	}
	if !isEnding {
		return needMore()
	}
	if data[i-1] == '.' {
		i--
	}
	if i > 2 {
		return label(i)
	}
	return errTok(i, tokErr(0, i, "A blank node ID cannot be empty"))
}

func (l *n3Lexer) recognizeLangTag(data []byte) (lexResult, bool) {
	// [39] 	LANG_DIR 	::= 	'@' [a-zA-Z]+ ('-' [a-zA-Z0-9]+)* ('--' [a-zA-Z]+)?
	isLastBlockEmpty := true
	areDigitsAllowed := false
	for i, c := range data[1:] {
		switch {
		case areDigitsAllowed && lex.IsASCIIAlnum(c) || !areDigitsAllowed && lex.IsASCIIAlpha(c):
			isLastBlockEmpty = false
		case i == 0:
			return errTok(1, tokErr(1, 2, "A language code should always start with a letter"))
		case isLastBlockEmpty:
			if c != '-' {
				return l.parseLangTag(i, data[1:i], nil, 1, i-1)
			}
			// We start with '--', we are in a direction
			afterDir := i + 2
			for afterDir < len(data) && lex.IsASCIIAlpha(data[afterDir]) {
				afterDir++
			}
			if afterDir == len(data) {
				return needMore() // Read everything
			}
			return l.parseLangTag(afterDir, data[1:i], data[i+2:afterDir], 1, afterDir)
		case c == '-':
			isLastBlockEmpty = true
			areDigitsAllowed = true
		default:
			return l.parseLangTag(i+1, data[1:i+1], nil, 1, i)
		}
	}
	return needMore()
}

func (l *n3Lexer) parseLangTag(consumed int, langTag, direction []byte, start, end int) (lexResult, bool) {
	language := string(langTag)
	if !l.lenient {
		if _, err := langtag.Parse(language); err != nil {
			return errTok(consumed, tokErr(start, end, err.Error()))
		}
	}
	tok := token{kind: tokLangTag, value: language}
	if direction != nil {
		switch string(direction) {
		case lex.DirectionLTR:
			tok.direction = rdf.LTR
		case lex.DirectionRTL:
			tok.direction = rdf.RTL
		default:
			return errTok(consumed, tokErr(end-len(direction), end,
				fmt.Sprintf("The allowed base directions are --ltr and --rtl, found --%s", lossyString(direction))))
		}
	}
	return okTok(consumed, tok)
}

func (l *n3Lexer) recognizeString(data []byte, delimiter byte) (lexResult, bool) {
	// [22]  STRING_LITERAL_QUOTE         ::=  '"' ([^#x22#x5C#xA#xD] | ECHAR | UCHAR)* '"' /* #x22=" #x5C=\ #xA=new line #xD=carriage return */
	// [23]  STRING_LITERAL_SINGLE_QUOTE  ::=  "'" ([^#x27#x5C#xA#xD] | ECHAR | UCHAR)* "'" /* #x27=' #x5C=\ #xA=new line #xD=carriage return */
	var s []byte
	i := 1
	for {
		end := indexAny2(data[i:], delimiter, '\\')
		if end < 0 {
			return needMore()
		}
		if !l.lenient {
			// We check also line jumps
			if lineJumpEnd := indexAny2(data[i:i+end], '\n', '\r'); lineJumpEnd >= 0 {
				end = lineJumpEnd
			}
		}
		if err := checkUTF8(data[i:i+end], i, i+end); err != nil {
			// As upstream, only end bytes are consumed.
			return errTok(end, err)
		}
		s = append(s, data[i:i+end]...)
		i += end
		switch data[i] {
		case delimiter:
			return okTok(i+1, token{kind: tokString, value: string(s)})
		case '\\':
			additional, c, err, ok := l.recognizeEscape(data[i:], i, true)
			if !ok {
				return needMore()
			}
			i += additional + 1
			if err != nil {
				// We read until the end of string char
				end := bytes.IndexByte(data[i:], delimiter)
				if end < 0 {
					return needMore()
				}
				return errTok(i+end+1, err)
			}
			s = utf8.AppendRune(s, c)
		default: // '\n' or '\r'
			// We read until the end of string char
			end := bytes.IndexByte(data[i:], delimiter)
			if end < 0 {
				return needMore()
			}
			return errTok(i+end+1, tokErr(i, i+1, "Line jumps are not allowed in string literals, use \\n"))
		}
	}
}

func (l *n3Lexer) recognizeLongString(data []byte, delimiter byte) (lexResult, bool) {
	// [24]  STRING_LITERAL_LONG_SINGLE_QUOTE  ::=  "'''" (("'" | "''")? ([^'\] | ECHAR | UCHAR))* "'''"
	// [25]  STRING_LITERAL_LONG_QUOTE         ::=  '"""' (('"' | '""')? ([^"\] | ECHAR | UCHAR))* '"""'
	var s []byte
	i := 3
	for {
		end := indexAny2(data[i:], delimiter, '\\')
		if end < 0 {
			return needMore()
		}
		if err := checkUTF8(data[i:i+end], i, i+end); err != nil {
			// As upstream, only end bytes are consumed.
			return errTok(end, err)
		}
		s = append(s, data[i:i+end]...)
		i += end
		if data[i] == delimiter {
			c1, ok := at(data, i+1)
			if !ok {
				return needMore()
			}
			if c1 == delimiter {
				c2, ok := at(data, i+2)
				if !ok {
					return needMore()
				}
				if c2 == delimiter {
					return okTok(i+3, token{kind: tokLongString, value: string(s)})
				}
			}
			i++
			s = append(s, delimiter)
			continue
		}
		additional, c, err, ok := l.recognizeEscape(data[i:], i, true)
		if !ok {
			return needMore()
		}
		i += additional + 1
		if err != nil {
			return errTok(i, err)
		}
		s = utf8.AppendRune(s, c)
	}
}

func recognizeNumber(data []byte, isEnding bool) (lexResult, bool) {
	// [19]  INTEGER    ::=  [+-]? [0-9]+
	// [20]  DECIMAL    ::=  [+-]? [0-9]* '.' [0-9]+
	// [21]  DOUBLE     ::=  [+-]? ([0-9]+ '.' [0-9]* EXPONENT | '.' [0-9]+ EXPONENT | [0-9]+ EXPONENT)
	// [154s] EXPONENT  ::=  [eE] [+-]? [0-9]+
	i := 0
	if len(data) == 0 {
		return needMore()
	}
	if data[0] == '+' || data[0] == '-' {
		i++
	}
	// We read the digits before .
	countBefore, ok := recognizeDigits(data[i:], isEnding)
	if !ok {
		return needMore()
	}
	i += countBefore

	// We read the digits after .
	if i >= len(data) && !isEnding {
		return needMore()
	}
	countAfter, hasAfter := 0, false
	if i < len(data) && data[i] == '.' {
		i++
		countAfter, ok = recognizeDigits(data[i:], isEnding)
		if !ok {
			return needMore()
		}
		i += countAfter
		hasAfter = true
	}

	// End
	if i >= len(data) && !isEnding {
		return needMore()
	}
	text := func(i int) string { return string(data[:i]) }
	if i < len(data) && (data[i] == 'e' || data[i] == 'E') {
		i++
		if i >= len(data) && !isEnding {
			return needMore()
		}
		if i < len(data) && (data[i] == '+' || data[i] == '-') {
			i++
		}
		countExp, ok := recognizeDigits(data[i:], isEnding)
		if !ok {
			return needMore()
		}
		i += countExp
		switch {
		case countExp == 0:
			return errTok(i, tokErr(0, i, "A double exponent cannot be empty"))
		case countBefore == 0 && countAfter == 0:
			return errTok(i, tokErr(0, i, "A double should not be empty"))
		}
		return okTok(i, token{kind: tokDouble, value: text(i)})
	} else if hasAfter {
		if countAfter == 0 {
			// We do not consume the '.' after all
			i--
			if countBefore == 0 {
				return errTok(i, tokErr(0, i, "An integer should not be empty"))
			}
			return okTok(i, token{kind: tokInteger, value: text(i)})
		}
		return okTok(i, token{kind: tokDecimal, value: text(i)})
	}
	if countBefore == 0 {
		return errTok(i, tokErr(0, i, "An integer should not be empty"))
	}
	return okTok(i, token{kind: tokInteger, value: text(i)})
}

func recognizeDigits(data []byte, isEnding bool) (int, bool) {
	n := lex.ScanDigits(data)
	if n < len(data) || isEnding {
		return n, true
	}
	return 0, false
}

// recognizeEscape reads the escape sequence at the start of data (which
// starts with '\'). It returns the number of bytes after '\' it read.
func (l *n3Lexer) recognizeEscape(data []byte, position int, withEchar bool) (int, rune, *tokenError, bool) {
	// [26]   UCHAR  ::=  '\u' HEX HEX HEX HEX | '\U' HEX HEX HEX HEX HEX HEX HEX HEX
	// [159s] ECHAR  ::=  '\' [tbnrf"'\]
	c1, ok := at(data, 1)
	if !ok {
		return 0, 0, nil, false
	}
	switch c1 {
	case 'u':
		c, err, ok := recognizeHexChar(data[2:], 4, 'u', position)
		if err == nil {
			if !ok {
				return 0, 0, nil, false
			}
			return 5, c, nil, true
		}
		if l.lenient {
			c, err2, ok := recognizeUTF16SurrogatePair(data[2:], position)
			if err2 == nil {
				if !ok {
					return 0, 0, nil, false
				}
				return 11, c, nil, true
			}
			return 5, 0, err2, true
		}
		return 5, 0, err, true
	case 'U':
		c, err, ok := recognizeHexChar(data[2:], 8, 'U', position)
		if err == nil {
			if !ok {
				return 0, 0, nil, false
			}
			return 9, c, nil, true
		}
		return 9, 0, err, true
	}
	if withEchar {
		if c, ok := lex.ECHAR(c1); ok {
			return 1, c, nil, true
		}
	}
	// TODO upstream: read until end of string
	return 1, 0, tokErr(position, position+2, fmt.Sprintf("Unexpected escape character '\\%c'", rune(c1))), true
}

// recognizeHexChar returns ok=false (and no error) if more data is needed.
func recognizeHexChar(data []byte, n int, escapeChar byte, position int) (rune, *tokenError, bool) {
	if len(data) < n {
		return 0, nil, false
	}
	val := func() string {
		if utf8.Valid(data[:n]) {
			return string(data[:n])
		}
		return ""
	}
	cp, bad := lex.HexCodePoint(data[:n])
	if bad >= 0 {
		return 0, tokErr(position+bad+2, position+bad+3,
			fmt.Sprintf("The escape sequence '\\%c%s' is not a valid hexadecimal string", escapeChar, val())), true
	}
	if cp > utf8.MaxRune || cp >= 0xD800 && cp <= 0xDFFF {
		return 0, tokErr(position, position+n+2,
			fmt.Sprintf("The escape sequence '\\%c%s' is encoding %X that is not a valid unicode character", escapeChar, val(), cp)), true
	}
	return rune(cp), nil, true
}

func recognizeUTF16SurrogatePair(data []byte, position int) (rune, *tokenError, bool) {
	if len(data) < 4 {
		return 0, nil, false
	}
	if err := checkUTF8(data[:4], position, position+6); err != nil {
		return 0, err, true
	}
	valHigh := string(data[:4])
	surrogateHigh, perr := parseU16Hex(valHigh)
	if perr != "" {
		return 0, tokErr(position, position+6,
			fmt.Sprintf("The escape sequence '\\u%s' is not a valid hexadecimal string: %s", valHigh, perr)), true
	}
	if !(surrogateHigh >= 0xD800 && surrogateHigh <= 0xDFFF) {
		return 0, tokErr(position, position+6,
			fmt.Sprintf("The escape sequence '\\u%s' is not a UTF-16 surrogate", valHigh)), true
	}
	if len(data) < 6 {
		return 0, nil, false
	}
	if data[4] != '\\' || data[5] != 'u' {
		return 0, tokErr(position, position+6,
			fmt.Sprintf("UTF-16 surrogate escape sequence '\\u%s' must be followed by another surrogate escape sequence", valHigh)), true
	}
	if len(data) < 10 {
		return 0, nil, false
	}
	if err := checkUTF8(data[6:10], position+6, position+12); err != nil {
		return 0, err, true
	}
	valLow := string(data[6:10])
	surrogateLow, perr := parseU16Hex(valLow)
	if perr != "" {
		return 0, tokErr(position+6, position+12,
			fmt.Sprintf("The escape sequence '\\u%s' is not a valid hexadecimal string: %s", valLow, perr)), true
	}
	if surrogateHigh >= 0xD800 && surrogateHigh <= 0xDBFF && surrogateLow >= 0xDC00 && surrogateLow <= 0xDFFF {
		return 0x10000 + (rune(surrogateHigh)-0xD800)<<10 + (rune(surrogateLow) - 0xDC00), nil, true
	}
	return 0, tokErr(position, position+12,
		fmt.Sprintf("Escape sequences '\\u%s\\u%s' do not form a valid UTF-16 surrogate pair", valHigh, valLow)), true
}

// parseU16Hex is Rust's u16::from_str_radix(s, 16) on a 4-byte string. It
// returns the ParseIntError message on failure.
func parseU16Hex(s string) (uint16, string) {
	digits := strings.TrimPrefix(s, "+")
	if digits == "" {
		return 0, "invalid digit found in string"
	}
	var v uint32
	for i := 0; i < len(digits); i++ {
		d, ok := lex.HexValue(digits[i])
		if !ok {
			return 0, "invalid digit found in string"
		}
		v = v*16 + uint32(d)
	}
	return uint16(v), ""
}

// recognizeUnicodeChar decodes one UTF-8 character strictly. ok is false
// when more data is needed.
func recognizeUnicodeChar(data []byte, position int) (rune, int, *tokenError, bool) {
	r, size, bad := lex.DecodeRune(data)
	switch {
	case size > 0:
		return r, size, nil, true
	case bad < 0:
		return 0, 0, nil, false
	default:
		return 0, 0, tokErr(position, position+bad+1, "Invalid UTF-8 character encoding"), true
	}
}

// resolveLocalName builds the IRI of a prefixed name.
func resolveLocalName(prefix, local string, mightBeInvalidIRI bool, prefixes map[string]iri.IRI) (rdf.NamedNode, string) {
	start, ok := prefixes[prefix]
	if !ok {
		return rdf.NamedNode{}, fmt.Sprintf("The prefix %s: has not been declared", prefix)
	}
	s := start.String() + local
	if mightBeInvalidIRI || start.Path() == "" {
		// We validate again. We always validate if the local part might be the IRI authority.
		if _, err := iri.Parse(s); err != nil {
			return rdf.NamedNode{}, fmt.Sprintf("The prefixed name %s:%s builds IRI %s that is invalid: %v", prefix, local, s, err)
		}
	}
	return rdf.NewNamedNodeUnchecked(s), ""
}

// checkUTF8 is upstream's str_from_utf8: data is located at [start, end) in
// the token.
func checkUTF8(data []byte, start, end int) *tokenError {
	validUpTo, errorLen, ok := utf8Error(data)
	if ok {
		return nil
	}
	return tokErr(start+validUpTo, min(end, start+validUpTo+4), "Invalid UTF-8: "+utf8ErrorString(validUpTo, errorLen))
}

func stringFromUTF8(data []byte, start, end int) (string, *tokenError) {
	if err := checkUTF8(data, start, end); err != nil {
		return "", err
	}
	return string(data), nil
}

func indexAny2(data []byte, a, b byte) int {
	for i, c := range data {
		if c == a || c == b {
			return i
		}
	}
	return -1
}
