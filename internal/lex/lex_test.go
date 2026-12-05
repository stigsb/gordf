package lex

import (
	"testing"
	"unicode/utf8"
)

func TestNumbers(t *testing.T) {
	for _, c := range []struct {
		s                 string
		integer, dec, dbl bool
	}{
		{"1", true, false, false},
		{"+12", true, false, false},
		{"-0", true, false, false},
		{"", false, false, false},
		{"+", false, false, false},
		{"1.5", false, true, false},
		{".5", false, true, false},
		{"-.5", false, true, false},
		{"1.", false, false, false},
		{"1e5", false, false, true},
		{"1.E-5", false, false, true},
		{".1e+5", false, false, true},
		{"e5", false, false, false},
		{".e5", false, false, false},
		{"1e", false, false, false},
		{"1e+", false, false, false},
		{"1.5.5", false, false, false},
		{"１", false, false, false},
	} {
		if IsInteger(c.s) != c.integer || IsDecimal(c.s) != c.dec || IsDouble(c.s) != c.dbl {
			t.Errorf("%q: integer %v decimal %v double %v", c.s, IsInteger(c.s), IsDecimal(c.s), IsDouble(c.s))
		}
	}
}

// DecodeRune accepts exactly the valid UTF-8 encodings, and asks for more
// data exactly on proper prefixes of them.
func TestDecodeRune(t *testing.T) {
	check := func(b []byte) {
		r, size, bad := DecodeRune(b)
		sr, ssize := utf8.DecodeRune(b)
		valid := !(sr == utf8.RuneError && ssize <= 1)
		switch {
		case valid:
			if size != ssize || r != sr || bad != -1 {
				t.Fatalf("% x: got %U/%d/%d, want %U/%d", b, r, size, bad, sr, ssize)
			}
		case size > 0:
			t.Fatalf("% x: accepted invalid UTF-8", b)
		case bad < 0 && !isPrefix(b):
			t.Fatalf("% x: asks for more data on an invalid sequence", b)
		case bad > 0 && !isPrefix(b[:bad]):
			t.Fatalf("% x: bad index %d after an invalid prefix", b, bad)
		}
	}
	for a := 0; a < 256; a++ {
		check([]byte{byte(a)})
		for b := 0; b < 256; b++ {
			check([]byte{byte(a), byte(b)})
			for _, c := range []byte{0x00, 0x7F, 0x80, 0x8F, 0x90, 0x9F, 0xA0, 0xBF, 0xC0, 0xFF} {
				check([]byte{byte(a), byte(b), c})
				check([]byte{byte(a), byte(b), c, 0x80})
				check([]byte{byte(a), byte(b), c, 0xBF})
				check([]byte{byte(a), byte(b), c, 0xC0})
			}
		}
	}
	if _, size, bad := DecodeRune(nil); size != 0 || bad != -1 {
		t.Error("empty input")
	}
}

var prefixMemo = map[string]bool{}

// isPrefix reports whether b is a proper prefix of a valid encoding.
func isPrefix(b []byte) bool {
	if len(b) == 0 || len(b) >= 4 {
		return len(b) == 0
	}
	if v, ok := prefixMemo[string(b)]; ok {
		return v
	}
	v := false
	for c := 0x80; c <= 0xBF && !v; c++ {
		ext := append(append([]byte{}, b...), byte(c))
		v = utf8.Valid(ext) || isPrefix(ext)
	}
	prefixMemo[string(b)] = v
	return v
}

func TestHexCodePoint(t *testing.T) {
	if cp, bad := HexCodePoint([]byte("FFFFFFFF")); cp != 0xFFFFFFFF || bad != -1 {
		t.Errorf("got %X %d", cp, bad)
	}
	if cp, bad := HexCodePoint([]byte("00e9")); cp != 0xE9 || bad != -1 {
		t.Errorf("got %X %d", cp, bad)
	}
	if _, bad := HexCodePoint([]byte("00g9")); bad != 2 {
		t.Errorf("bad = %d", bad)
	}
}

func TestCharClasses(t *testing.T) {
	for _, c := range []struct {
		r              rune
		base, u, chars bool
	}{
		{'a', true, true, true},
		{'_', false, true, true},
		{'-', false, false, true},
		{'5', false, false, true},
		{0xB7, false, false, true},
		{0xD7, false, false, false},
		{0x300, false, false, true},
		{0x2040, false, false, true},
		{0xFFFD, true, true, true},
		{0xFFFE, false, false, false},
		{0x10000, true, true, true},
		{'.', false, false, false},
		{':', false, false, false},
	} {
		if IsPNCharsBase(c.r) != c.base || IsPNCharsU(c.r) != c.u || IsPNChars(c.r) != c.chars {
			t.Errorf("%U: %v %v %v", c.r, IsPNCharsBase(c.r), IsPNCharsU(c.r), IsPNChars(c.r))
		}
	}
	for _, c := range "_~.-!$&'()*+,;=/?#@%" {
		if !IsPNLocalEsc(c) {
			t.Errorf("%c is PN_LOCAL_ESC", c)
		}
	}
	for _, c := range "a\\:\"<é" {
		if IsPNLocalEsc(c) {
			t.Errorf("%c is not PN_LOCAL_ESC", c)
		}
	}
	if !IsPNCharsBaseButNotValidIRI(0xFFF0) || !IsPNCharsBaseButNotValidIRI(0x1FFFE) || IsPNCharsBaseButNotValidIRI('a') {
		t.Error("IsPNCharsBaseButNotValidIRI")
	}
	for c, want := range map[byte]rune{'t': '\t', 'b': '\b', 'n': '\n', 'r': '\r', 'f': '\f', '"': '"', '\'': '\'', '\\': '\\'} {
		if got, ok := ECHAR(c); !ok || got != want {
			t.Errorf("ECHAR %c", c)
		}
	}
	if _, ok := ECHAR('a'); ok {
		t.Error("ECHAR a")
	}
	if IsIRIRefChar(' ') || IsIRIRefChar('>') || !IsIRIRefChar('é') || !IsIRIRefChar('/') {
		t.Error("IsIRIRefChar")
	}
}
