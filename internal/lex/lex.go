package lex

import "unicode/utf8"

// Character classes from the Turtle and SPARQL grammars. They take runes;
// callers must reject invalid UTF-8 first, because it decodes to U+FFFD,
// which is in PN_CHARS_BASE.

// IsPNCharsBase is PN_CHARS_BASE:
//
//	[A-Z] | [a-z] | [#x00C0-#x00D6] | [#x00D8-#x00F6] | [#x00F8-#x02FF] |
//	[#x0370-#x037D] | [#x037F-#x1FFF] | [#x200C-#x200D] | [#x2070-#x218F] |
//	[#x2C00-#x2FEF] | [#x3001-#xD7FF] | [#xF900-#xFDCF] | [#xFDF0-#xFFFD] |
//	[#x10000-#xEFFFF]
func IsPNCharsBase(c rune) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' ||
		c >= 0xC0 && c <= 0xD6 || c >= 0xD8 && c <= 0xF6 || c >= 0xF8 && c <= 0x2FF ||
		c >= 0x370 && c <= 0x37D || c >= 0x37F && c <= 0x1FFF || c >= 0x200C && c <= 0x200D ||
		c >= 0x2070 && c <= 0x218F || c >= 0x2C00 && c <= 0x2FEF || c >= 0x3001 && c <= 0xD7FF ||
		c >= 0xF900 && c <= 0xFDCF || c >= 0xFDF0 && c <= 0xFFFD || c >= 0x10000 && c <= 0xEFFFF
}

// IsPNCharsU is PN_CHARS_U: PN_CHARS_BASE | '_'.
func IsPNCharsU(c rune) bool { return IsPNCharsBase(c) || c == '_' }

// IsPNChars is PN_CHARS:
// PN_CHARS_U | '-' | [0-9] | #x00B7 | [#x0300-#x036F] | [#x203F-#x2040].
func IsPNChars(c rune) bool {
	return IsPNCharsU(c) || c == '-' || c >= '0' && c <= '9' || c == 0xB7 ||
		c >= 0x300 && c <= 0x36F || c >= 0x203F && c <= 0x2040
}

// IsPNCharsBaseButNotValidIRI reports characters of PN_CHARS_BASE that are
// not allowed in IRIs (specials and non-characters), so that a prefixed name
// using them must be checked as an IRI. Port of oxttl's
// is_possible_pn_chars_base_but_not_valid_iri.
func IsPNCharsBaseButNotValidIRI(c rune) bool {
	return c >= 0xFFF0 && c <= 0xFFFD || c%0xFFFE == 0 || c%0xFFFF == 0
}

// IsDigit is [0-9].
func IsDigit(c byte) bool { return c >= '0' && c <= '9' }

// IsASCIIAlpha is [a-zA-Z].
func IsASCIIAlpha(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// IsASCIIAlnum is [a-zA-Z0-9].
func IsASCIIAlnum(c byte) bool { return IsASCIIAlpha(c) || IsDigit(c) }

// HexValue returns the value of the HEX digit c ([0-9] | [A-F] | [a-f]).
func HexValue(c byte) (rune, bool) {
	switch {
	case c >= '0' && c <= '9':
		return rune(c - '0'), true
	case c >= 'a' && c <= 'f':
		return rune(c-'a') + 10, true
	case c >= 'A' && c <= 'F':
		return rune(c-'A') + 10, true
	}
	return 0, false
}

// IsHex reports whether c is a HEX digit.
func IsHex(c byte) bool {
	_, ok := HexValue(c)
	return ok
}

// IsPNLocalEscIRISafe reports whether c may follow '\' in PN_LOCAL_ESC and
// stays valid in an IRI without further checks: _~.-!$&'()*+,;=
func IsPNLocalEscIRISafe(c byte) bool {
	switch c {
	case '_', '~', '.', '-', '!', '$', '&', '\'', '(', ')', '*', '+', ',', ';', '=':
		return true
	}
	return false
}

// IsPNLocalEscIRIUnsafe reports whether c may follow '\' in PN_LOCAL_ESC
// but can make the IRI built from the prefixed name invalid, so that IRI
// must be checked: /?#@%
func IsPNLocalEscIRIUnsafe(c byte) bool {
	switch c {
	case '/', '?', '#', '@', '%':
		return true
	}
	return false
}

// IsPNLocalEsc reports whether c may follow '\' in PN_LOCAL_ESC:
//
//	'\' ('_' | '~' | '.' | '-' | '!' | '$' | '&' | "'" | '(' | ')' | '*' |
//	     '+' | ',' | ';' | '=' | '/' | '?' | '#' | '@' | '%')
func IsPNLocalEsc(c rune) bool {
	return c < utf8.RuneSelf && (IsPNLocalEscIRISafe(byte(c)) || IsPNLocalEscIRIUnsafe(byte(c)))
}

// ECHAR decodes the character after '\' in ECHAR ('\' [tbnrf"'\]).
func ECHAR(c byte) (rune, bool) {
	switch c {
	case 't':
		return '\t', true
	case 'b':
		return '\b', true
	case 'n':
		return '\n', true
	case 'r':
		return '\r', true
	case 'f':
		return '\f', true
	case '"':
		return '"', true
	case '\'':
		return '\'', true
	case '\\':
		return '\\', true
	}
	return 0, false
}

// HexCodePoint reads the hex digits of a UCHAR (4 after \u, 8 after \U).
// It returns the code point, or the index of the first byte that is not a
// HEX digit. The code point may still be invalid (a surrogate, or above
// U+10FFFF): check it with [utf8.ValidRune]. At most 8 digits fit.
func HexCodePoint(digits []byte) (cp uint32, bad int) {
	for i, c := range digits {
		v, ok := HexValue(c)
		if !ok {
			return 0, i
		}
		cp = cp*16 + uint32(v)
	}
	return cp, -1
}

// IsIRIRefChar reports whether c may appear unescaped inside IRIREF:
// [^#x00-#x20<>"{}|^`\]
func IsIRIRefChar(c rune) bool {
	if c <= 0x20 {
		return false
	}
	switch c {
	case '<', '>', '"', '{', '}', '|', '^', '`', '\\':
		return false
	}
	return true
}

// ScanDigits returns the number of leading [0-9] bytes of s.
func ScanDigits(s []byte) int {
	for i, c := range s {
		if !IsDigit(c) {
			return i
		}
	}
	return len(s)
}

func trimSign(s string) string {
	if s != "" && (s[0] == '+' || s[0] == '-') {
		return s[1:]
	}
	return s
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if !IsDigit(s[i]) {
			return false
		}
	}
	return true
}

// IsInteger reports whether s matches INTEGER: [+-]? [0-9]+
func IsInteger(s string) bool {
	s = trimSign(s)
	return s != "" && allDigits(s)
}

// IsDecimal reports whether s matches DECIMAL: [+-]? [0-9]* '.' [0-9]+
func IsDecimal(s string) bool {
	s = trimSign(s)
	for s != "" && IsDigit(s[0]) {
		s = s[1:]
	}
	if s == "" || s[0] != '.' {
		return false
	}
	s = s[1:]
	return s != "" && allDigits(s)
}

// IsDouble reports whether s matches DOUBLE:
//
//	[+-]? ([0-9]+ '.' [0-9]* EXPONENT | '.' [0-9]+ EXPONENT | [0-9]+ EXPONENT)
//	EXPONENT ::= [eE] [+-]? [0-9]+
func IsDouble(s string) bool {
	s = trimSign(s)
	withBefore, withAfter := false, false
	for s != "" && IsDigit(s[0]) {
		s = s[1:]
		withBefore = true
	}
	if s != "" && s[0] == '.' {
		s = s[1:]
		for s != "" && IsDigit(s[0]) {
			s = s[1:]
			withAfter = true
		}
	}
	if s == "" || (s[0] != 'e' && s[0] != 'E') {
		return false
	}
	s = trimSign(s[1:])
	return (withBefore || withAfter) && s != "" && allDigits(s)
}

// IsBoolean reports whether s is a Turtle/SPARQL boolean keyword.
func IsBoolean(s string) bool { return s == "true" || s == "false" }

// Base directions of RDF 1.2 directional language-tagged strings
// (LANG_DIR ::= '@' [a-zA-Z]+ ('-' [a-zA-Z0-9]+)* ('--' [a-zA-Z]+)?).
const (
	DirectionLTR = "ltr"
	DirectionRTL = "rtl"
)

// IsDirection reports whether s is an allowed base direction.
func IsDirection(s string) bool { return s == DirectionLTR || s == DirectionRTL }

// IsBlankNodeLabelStart reports whether c may start BLANK_NODE_LABEL after
// "_:": PN_CHARS_U | [0-9].
func IsBlankNodeLabelStart(c rune) bool { return IsPNCharsU(c) || c >= '0' && c <= '9' }

// IsBlankNodeLabelChar reports whether c may follow the first character of
// BLANK_NODE_LABEL: PN_CHARS | '.' (the label must not end with '.').
func IsBlankNodeLabelChar(c rune) bool { return IsPNChars(c) || c == '.' }

// IsPNLocalStart reports whether the unescaped character c may start
// PN_LOCAL: PN_CHARS_U | ':' | [0-9] (PLX is handled by the caller).
func IsPNLocalStart(c rune) bool { return IsPNCharsU(c) || c == ':' || c >= '0' && c <= '9' }

// IsPNLocalChar reports whether the unescaped character c may continue
// PN_LOCAL: PN_CHARS | '.' | ':' (it must not end with '.').
func IsPNLocalChar(c rune) bool { return IsPNChars(c) || c == ':' || c == '.' }

// DecodeRune decodes the first UTF-8 encoded character of data strictly,
// as oxttl's recognize_unicode_char does.
//
// It returns the rune and its size. If data holds only a prefix of a valid
// encoding, it returns size 0 and bad -1: the caller needs more input. If
// the encoding is invalid, it returns size 0 and bad >= 0, the index of the
// last byte of the invalid sequence. If the encoding is well formed but the
// code point is not a Unicode scalar value (never the case for valid UTF-8),
// it returns utf8.RuneError with bad >= 0 as well.
func DecodeRune(data []byte) (r rune, size, bad int) {
	if len(data) == 0 {
		return 0, 0, -1
	}
	b := data[0]
	var need int
	lower, upper := byte(0x80), byte(0xBF)
	switch {
	case b <= 0x7F:
		return rune(b), 1, -1
	case b >= 0xC2 && b <= 0xDF:
		need = 1
		r = rune(b) & 0x1F
	case b >= 0xE0 && b <= 0xEF:
		if b == 0xE0 {
			lower = 0xA0
		}
		if b == 0xED {
			upper = 0x9F
		}
		need = 2
		r = rune(b) & 0xF
	case b >= 0xF0 && b <= 0xF4:
		if b == 0xF0 {
			lower = 0x90
		}
		if b == 0xF4 {
			upper = 0x8F
		}
		need = 3
		r = rune(b) & 0x7
	default:
		return 0, 0, 0
	}
	for i := 1; i <= need; i++ {
		if i >= len(data) {
			return 0, 0, -1
		}
		c := data[i]
		if c < lower || upper < c {
			return 0, 0, i
		}
		lower, upper = 0x80, 0xBF
		r = r<<6 | rune(c)&0x3F
	}
	return r, need + 1, -1
}
