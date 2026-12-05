package sparql

// Lexical rules of spargebra's grammar, as small functions over runes.
//
// TODO: merge these into internal/lex once the ttl and sparql ports are both
// in; they are kept here so the two packages could be written in parallel.
// Note that spargebra's PN_CHARS_BASE stops at U+FFFD (no U+10000 to
// U+EFFFF range), unlike oxttl's; the merged helper needs a flag or two
// functions for that.

import (
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"
)

// isPNCharsBase is spargebra's PN_CHARS_BASE.
//
// divergence from the SPARQL grammar, kept for parity: spargebra omits the
// range U+10000 to U+EFFFF.
func isPNCharsBase(c rune) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' ||
		c >= 0xC0 && c <= 0xD6 || c >= 0xD8 && c <= 0xF6 || c >= 0xF8 && c <= 0x2FF ||
		c >= 0x370 && c <= 0x37D || c >= 0x37F && c <= 0x1FFF || c >= 0x200C && c <= 0x200D ||
		c >= 0x2070 && c <= 0x218F || c >= 0x2C00 && c <= 0x2FEF || c >= 0x3001 && c <= 0xD7FF ||
		c >= 0xF900 && c <= 0xFDCF || c >= 0xFDF0 && c <= 0xFFFD
}

// isPNCharsU is PN_CHARS_U.
func isPNCharsU(c rune) bool { return c == '_' || isPNCharsBase(c) }

// isPNCharsExtra is the part PN_CHARS and VARNAME add to PN_CHARS_U, apart
// from '-'.
func isPNCharsExtra(c rune) bool {
	return c >= '0' && c <= '9' || c == 0xB7 || c >= 0x300 && c <= 0x36F || c >= 0x203F && c <= 0x2040
}

// isPNChars is PN_CHARS.
func isPNChars(c rune) bool { return c == '-' || isPNCharsExtra(c) || isPNCharsU(c) }

// isVarnameStart is the first character of VARNAME.
func isVarnameStart(c rune) bool { return c >= '0' && c <= '9' || isPNCharsU(c) }

// isVarnameRest is a later character of VARNAME.
func isVarnameRest(c rune) bool { return isPNCharsExtra(c) || isPNCharsU(c) }

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'A' && c <= 'F' || c >= 'a' && c <= 'f'
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// isPNLocalEsc is the character after '\' in PN_LOCAL_ESC.
func isPNLocalEsc(c byte) bool {
	return strings.IndexByte("_~.-!$&'()*+,;=/?#@%", c) >= 0
}

var errEscape = errors.New(`\u escape sequence should be followed by hexadecimal digits`)

// readHexChar is spargebra's read_hex_char: size hex digits that must name
// a Unicode scalar value.
func readHexChar(s string, size int) (rune, string, error) {
	if len(s) < size {
		return 0, "", errEscape
	}
	// Rust's str::get(..size) also fails if size is not on a char boundary,
	// and from_str_radix rejects a leading '+', which ParseUint does too.
	h := s[:size]
	for i := 0; i < len(h); i++ {
		if !isHex(h[i]) {
			return 0, "", errEscape
		}
	}
	n, err := strconv.ParseUint(h, 16, 32)
	if err != nil || n > utf8.MaxRune || n >= 0xD800 && n <= 0xDFFF {
		return 0, "", errEscape
	}
	return rune(n), s[size:], nil
}

// unescapeIRIRef is spargebra's unescape_iriref.
func unescapeIRIRef(s string) (string, error) {
	i := strings.IndexByte(s, '\\')
	if i < 0 {
		return s, nil
	}
	var b strings.Builder
	b.Grow(len(s))
	for i >= 0 {
		b.WriteString(s[:i])
		s = s[i+1:]
		if s == "" {
			return "", errors.New(`IRIs are not allowed to end with a '\'`)
		}
		var r rune
		var err error
		switch s[0] {
		case 'u':
			r, s, err = readHexChar(s[1:], 4)
		case 'U':
			r, s, err = readHexChar(s[1:], 8)
		default:
			return "", errors.New(`IRIs are only allowed to contain escape sequences \uXXXX and \UXXXXXXXX`)
		}
		if err != nil {
			return "", err
		}
		b.WriteRune(r)
		i = strings.IndexByte(s, '\\')
	}
	b.WriteString(s)
	return b.String(), nil
}

// unescapeString is spargebra's unescape_string.
func unescapeString(s string) (string, error) {
	i := strings.IndexByte(s, '\\')
	if i < 0 {
		return s, nil
	}
	var b strings.Builder
	b.Grow(len(s))
	for i >= 0 {
		b.WriteString(s[:i])
		s = s[i+1:]
		if s == "" {
			return "", errors.New(`strings are not allowed to end with a '\'`)
		}
		c := s[0]
		var r rune
		var err error
		switch c {
		case 't':
			r, s = '\t', s[1:]
		case 'b':
			r, s = '\b', s[1:]
		case 'n':
			r, s = '\n', s[1:]
		case 'r':
			r, s = '\r', s[1:]
		case 'f':
			r, s = '\f', s[1:]
		case '"':
			r, s = '"', s[1:]
		case '\'':
			r, s = '\'', s[1:]
		case '\\':
			r, s = '\\', s[1:]
		case 'u':
			r, s, err = readHexChar(s[1:], 4)
		case 'U':
			r, s, err = readHexChar(s[1:], 8)
		default:
			return "", errors.New(`The character that can be escaped in strings are tbnrf"'\`)
		}
		if err != nil {
			return "", err
		}
		b.WriteRune(r)
		i = strings.IndexByte(s, '\\')
	}
	b.WriteString(s)
	return b.String(), nil
}
