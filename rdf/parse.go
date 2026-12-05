package rdf

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Port of oxrdf's parser.rs: reading single terms, triples and quads from
// their N-Triples-like text, as oxrdf's FromStr implementations do. It is
// lenient about surrounding whitespace and accepts Turtle-style booleans
// and numbers.

const maxNestedTriples = 128

// TermParseError reports why a term could not be parsed. Messages are
// oxrdf's, word for word.
type TermParseError struct {
	msg string
	err error
}

func (e *TermParseError) Error() string { return e.msg }

// Unwrap returns the underlying IRI, blank node, language tag or variable
// error, if any.
func (e *TermParseError) Unwrap() error { return e.err }

func parseErr(msg string) error { return &TermParseError{msg: msg} }

func wrapErr(kind, value string, err error) error {
	return &TermParseError{
		msg: fmt.Sprintf("Error while parsing the %s '%s': %v", kind, value, err),
		err: err,
	}
}

// ParseNamedNode parses "<iri>". \u and \U escapes in the IRI are decoded.
func ParseNamedNode(s string) (NamedNode, error) {
	n, left, err := readNamedNode(s)
	if err != nil {
		return NamedNode{}, err
	}
	if left != "" {
		return NamedNode{}, parseErr("Named node serialization should end with a >")
	}
	return n, nil
}

// ParseBlankNode parses "_:label".
func ParseBlankNode(s string) (BlankNode, error) {
	b, left, err := readBlankNode(s)
	if err != nil {
		return BlankNode{}, err
	}
	if left != "" {
		return BlankNode{}, parseErr("Blank node serialization should not contain whitespaces")
	}
	return b, nil
}

// ParseLiteral parses a literal: a quoted string with an optional language
// tag or datatype, or a bare boolean, integer, decimal or double.
func ParseLiteral(s string) (Literal, error) {
	l, left, err := readLiteral(s)
	if err != nil {
		return Literal{}, err
	}
	if left != "" {
		return Literal{}, parseErr("Invalid literal serialization")
	}
	return l, nil
}

// ParseTerm parses any term, including a triple term "<<( s p o )>>".
func ParseTerm(s string) (Term, error) {
	t, left, err := readTerm(s, 0)
	if err != nil {
		return nil, err
	}
	if left != "" {
		return nil, parseErr("Invalid term serialization")
	}
	return t, nil
}

// ParseTriple parses "subject predicate object", optionally followed by
// " .".
func ParseTriple(s string) (Triple, error) {
	t, left, err := readTriple(s, 0)
	if err != nil {
		return Triple{}, err
	}
	if l := strings.TrimSpace(left); l != "" && l != "." {
		return Triple{}, parseErr("Invalid triple serialization")
	}
	return t, nil
}

// ParseQuad parses "subject predicate object [graph]", optionally followed
// by " .". Without a graph, the quad is in [DefaultGraph].
func ParseQuad(s string) (Quad, error) {
	t, left, err := readTriple(s, 0)
	if err != nil {
		return Quad{}, err
	}
	if l := strings.TrimSpace(left); l == "" || l == "." {
		return t.InGraph(DefaultGraph{}), nil
	}
	g, left, err := readTerm(left, 0)
	if err != nil {
		return Quad{}, err
	}
	if l := strings.TrimSpace(left); l != "" && l != "." {
		return Quad{}, parseErr("Invalid triple serialization")
	}
	switch g := g.(type) {
	case NamedNode:
		return t.InGraph(g), nil
	case BlankNode:
		return t.InGraph(g), nil
	case Literal:
		return Quad{}, parseErr("Literals are not allowed in graph name position")
	default:
		return Quad{}, parseErr("Triple terms are not allowed in graph name position")
	}
}

// ParseVariable parses "?name" or "$name".
func ParseVariable(s string) (Variable, error) {
	if !strings.HasPrefix(s, "?") && !strings.HasPrefix(s, "$") {
		return Variable{}, parseErr("Variable serialization should start with ? or $")
	}
	v, err := NewVariable(s[1:])
	if err != nil {
		return Variable{}, wrapErr("variable", s, err)
	}
	return v, nil
}

func readNamedNode(s string) (NamedNode, string, error) {
	s = strings.TrimSpace(s)
	remain, ok := strings.CutPrefix(s, "<")
	if !ok {
		return NamedNode{}, "", parseErr("Named node serialization should start with a <")
	}
	end := strings.IndexByte(remain, '>')
	if end < 0 {
		return NamedNode{}, "", parseErr("Named node serialization should end with a >")
	}
	value, remain := remain[:end], remain[end+1:]
	if strings.Contains(value, `\`) {
		var b strings.Builder
		b.Grow(len(value))
		for i := 0; i < len(value); {
			c := value[i]
			if c != '\\' {
				b.WriteByte(c)
				i++
				continue
			}
			i++
			if i >= len(value) {
				b.WriteByte('\\')
				break
			}
			switch value[i] {
			case 'u', 'U':
				n := 4
				if value[i] == 'U' {
					n = 8
				}
				r, size, err := readHexaChar(value[i+1:], n)
				if err != nil {
					return NamedNode{}, "", err
				}
				b.WriteRune(r)
				i += 1 + size
			default:
				_, size := utf8.DecodeRuneInString(value[i:])
				b.WriteByte('\\')
				b.WriteString(value[i : i+size])
				i += size
			}
		}
		value = b.String()
	}
	n, err := NewNamedNode(value)
	if err != nil {
		return NamedNode{}, "", wrapErr("named node", value, err)
	}
	return n, remain, nil
}

func readBlankNode(s string) (BlankNode, string, error) {
	s = strings.TrimSpace(s)
	remain, ok := strings.CutPrefix(s, "_:")
	if !ok {
		return BlankNode{}, "", parseErr("Blank node serialization should start with '_:'")
	}
	end := strings.IndexFunc(remain, func(v rune) bool {
		return unicode.IsSpace(v) || strings.ContainsRune(`<?$"'>@^:(){}[]`, v)
	})
	if end < 0 {
		end = len(remain)
	}
	if pos := strings.Index(remain[:end], ".."); pos >= 0 {
		end = pos
	}
	if strings.HasSuffix(remain[:end], ".") {
		// It can't end with '.'.
		end--
	}
	value, remain := remain[:end], remain[end:]
	b, err := NewBlankNode(value)
	if err != nil {
		return BlankNode{}, "", wrapErr("blank node", value, err)
	}
	return b, remain, nil
}

func readLiteral(s string) (Literal, string, error) {
	s = strings.TrimSpace(s)
	if rest, ok := strings.CutPrefix(s, `"`); ok {
		var value strings.Builder
		value.Grow(len(rest))
		for i := 0; i < len(rest); {
			c := rest[i]
			switch c {
			case '"':
				return finishLiteral(value.String(), strings.TrimSpace(rest[i+1:]))
			case '\\':
				i++
				if i >= len(rest) {
					return Literal{}, "", parseErr("Unexpected literal end")
				}
				var r rune
				switch rest[i] {
				case 't':
					r = '\t'
				case 'b':
					r = '\b'
				case 'n':
					r = '\n'
				case 'r':
					r = '\r'
				case 'f':
					r = '\f'
				case '"':
					r = '"'
				case '\'':
					r = '\''
				case '\\':
					r = '\\'
				case 'u', 'U':
					n := 4
					if rest[i] == 'U' {
						n = 8
					}
					var size int
					var err error
					r, size, err = readHexaChar(rest[i+1:], n)
					if err != nil {
						return Literal{}, "", err
					}
					i += size
				default:
					return Literal{}, "", parseErr("Unexpected escaped char")
				}
				value.WriteRune(r)
				i++
			default:
				value.WriteByte(c)
				i++
			}
		}
		return Literal{}, "", parseErr("Unexpected literal end")
	}
	if remain, ok := strings.CutPrefix(s, "true"); ok {
		return NewTypedLiteral("true", XSDBoolean), remain, nil
	}
	if remain, ok := strings.CutPrefix(s, "false"); ok {
		return NewTypedLiteral("false", XSDBoolean), remain, nil
	}
	return readNumber(s)
}

// finishLiteral reads what follows the closing quote: a language tag, a
// datatype, or nothing. remain is already trimmed.
func finishLiteral(value, remain string) (Literal, string, error) {
	if rest, ok := strings.CutPrefix(remain, "@"); ok {
		end := strings.IndexFunc(rest, func(v rune) bool {
			return !(v < utf8.RuneSelf && (isASCIIAlnum(byte(v)) || v == '-'))
		})
		if end < 0 {
			end = len(rest)
		}
		language, rest := rest[:end], rest[end:]
		if lang, direction, ok := strings.Cut(language, "--"); ok {
			var d BaseDirection
			switch direction {
			case "ltr":
				d = LTR
			case "rtl":
				d = RTL
			default:
				return Literal{}, "", parseErr(fmt.Sprintf("The only two possible base directions are 'rtl' and 'ltr', found '%s'", direction))
			}
			l, err := NewDirectionalLanguageTaggedLiteral(value, lang, d)
			if err != nil {
				return Literal{}, "", wrapErr("language tag", lang, err)
			}
			return l, rest, nil
		}
		l, err := NewLanguageTaggedLiteral(value, language)
		if err != nil {
			return Literal{}, "", wrapErr("language tag", language, err)
		}
		return l, rest, nil
	}
	if rest, ok := strings.CutPrefix(remain, "^^"); ok {
		datatype, rest, err := readNamedNode(rest)
		if err != nil {
			return Literal{}, "", err
		}
		return NewTypedLiteral(value, datatype), rest, nil
	}
	return NewSimpleLiteral(value), remain, nil
}

// readNumber reads a bare integer, decimal or double.
//
// Like upstream, the literal's value is all of s, not just the number: for
// "12 foo" the value is "12 foo" and " foo" is left over, so ParseLiteral
// and ParseTerm reject it. Inside a triple ("_:s <p> 12 .") the value
// likewise includes the rest of the line. Kept for parity.
func readNumber(s string) (Literal, string, error) {
	if s == "" {
		return Literal{}, "", parseErr("Empty term serialization")
	}
	cursor := 0
	if s[0] == '+' || s[0] == '-' {
		cursor = 1
	}
	countBefore := 0
	for cursor < len(s) && isASCIIDigit(s[cursor]) {
		countBefore++
		cursor++
	}
	withDot, countAfter := false, 0
	if cursor < len(s) && s[cursor] == '.' {
		withDot = true
		cursor++
		for cursor < len(s) && isASCIIDigit(s[cursor]) {
			countAfter++
			cursor++
		}
	}
	if cursor < len(s) && (s[cursor] == 'e' || s[cursor] == 'E') {
		cursor++
		if cursor < len(s) && (s[cursor] == '+' || s[cursor] == '-') {
			cursor++
		}
		countExponent := 0
		for cursor < len(s) && isASCIIDigit(s[cursor]) {
			countExponent++
			cursor++
		}
		if countExponent == 0 {
			return Literal{}, "", parseErr("Double serialization with an invalid exponent")
		}
		return NewTypedLiteral(s, XSDDouble), s[cursor:], nil
	}
	if withDot {
		if countAfter == 0 {
			return Literal{}, "", parseErr("Decimal serialization without floating part")
		}
		return NewTypedLiteral(s, XSDDecimal), s[cursor:], nil
	}
	if countBefore == 0 {
		return Literal{}, "", parseErr("Empty integer serialization")
	}
	return NewTypedLiteral(s, XSDInteger), s[cursor:], nil
}

func readTerm(s string, depth int) (Term, string, error) {
	if depth == maxNestedTriples {
		return nil, "", parseErr("Too many nested triples. The parser fails here to avoid a stack overflow.")
	}
	s = strings.TrimSpace(s)
	switch {
	case strings.HasPrefix(s, "<<("):
		t, remain, err := readTriple(s[3:], depth+1)
		if err != nil {
			return nil, "", err
		}
		remain, ok := strings.CutPrefix(strings.TrimLeftFunc(remain, unicode.IsSpace), ")>>")
		if !ok {
			return nil, "", parseErr("Triple term serialization must be enclosed between <<( and )>>")
		}
		return TripleTerm{t}, remain, nil
	case strings.HasPrefix(s, "<"):
		return readNamedNode(s)
	case strings.HasPrefix(s, "_"):
		return readBlankNode(s)
	default:
		return readLiteral(s)
	}
}

func readTriple(s string, depth int) (Triple, string, error) {
	s = strings.TrimSpace(s)
	subject, remain, err := readTerm(s, depth+1)
	if err != nil {
		return Triple{}, "", err
	}
	predicate, remain, err := readNamedNode(remain)
	if err != nil {
		return Triple{}, "", err
	}
	object, remain, err := readTerm(remain, depth+1)
	if err != nil {
		return Triple{}, "", err
	}
	var subj Subject
	switch t := subject.(type) {
	case NamedNode:
		subj = t
	case BlankNode:
		subj = t
	case Literal:
		return Triple{}, "", parseErr("Literals are not allowed in subject position")
	default:
		return Triple{}, "", parseErr("Triple terms are not allowed in subject position")
	}
	return Triple{Subject: subj, Predicate: predicate, Object: object}, remain, nil
}

// readHexaChar decodes n hex digits at the start of s into a character.
// It returns the character and the number of bytes read.
func readHexaChar(s string, n int) (rune, int, error) {
	var value uint32
	i := 0
	for k := 0; k < n; k++ {
		if i >= len(s) {
			return 0, 0, parseErr("Unexpected literal string end")
		}
		c, size := utf8.DecodeRuneInString(s[i:])
		var d uint32
		switch {
		case c >= '0' && c <= '9':
			d = uint32(c - '0')
		case c >= 'a' && c <= 'f':
			d = uint32(c-'a') + 10
		case c >= 'A' && c <= 'F':
			d = uint32(c-'A') + 10
		default:
			return 0, 0, parseErr(fmt.Sprintf("Unexpected character in a unicode escape: %c", c))
		}
		value = value*16 + d
		i += size
	}
	if value > unicode.MaxRune || value >= 0xD800 && value <= 0xDFFF {
		return 0, 0, parseErr("Invalid encoded unicode code point")
	}
	return rune(value), i, nil
}

func isASCIIDigit(c byte) bool { return c >= '0' && c <= '9' }

func isASCIIAlnum(c byte) bool {
	return isASCIIDigit(c) || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
