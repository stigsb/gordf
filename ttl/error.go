package ttl

import (
	"fmt"
	"unicode/utf8"

	"github.com/stigsb/gordf/internal/lex"
)

// Port of oxttl's toolkit/error.rs.

// TextPosition is a position in a text: a line number and a column number
// (in code points), both from 0, and a byte offset from 0.
type TextPosition struct {
	Line   uint64
	Column uint64
	Offset uint64
}

// SyntaxError is an error in the syntax of the parsed document: a message
// and its location in the input. Port of oxttl's TurtleSyntaxError.
//
// Parsers return I/O errors from the underlying reader as they are, and
// syntax errors as *SyntaxError.
type SyntaxError struct {
	start, end TextPosition
	message    string
}

func newSyntaxError(start, end TextPosition, message string) *SyntaxError {
	return &SyntaxError{start: start, end: end, message: message}
}

// Location returns the start and end (exclusive) of the error in the input.
func (e *SyntaxError) Location() (start, end TextPosition) { return e.start, e.end }

// Message returns the error message, without the location.
func (e *SyntaxError) Message() string { return e.message }

// Error formats the error as oxttl does.
func (e *SyntaxError) Error() string {
	switch {
	case e.start.Offset+1 >= e.end.Offset:
		return fmt.Sprintf("Parser error at line %d column %d: %s",
			e.start.Line+1, e.start.Column+1, e.message)
	case e.start.Line == e.end.Line:
		return fmt.Sprintf("Parser error at line %d between columns %d and %d: %s",
			e.start.Line+1, e.start.Column+1, e.end.Column+1, e.message)
	default:
		return fmt.Sprintf("Parser error between line %d column %d and line %d column %d: %s",
			e.start.Line+1, e.start.Column+1, e.end.Line+1, e.end.Column+1, e.message)
	}
}

// utf8Error describes the first invalid UTF-8 sequence in b like Rust's
// std::str::Utf8Error: the length of the valid prefix, and the length of
// the invalid sequence (0 if b ends in the middle of a sequence).
func utf8Error(b []byte) (validUpTo, errorLen int, ok bool) {
	for i := 0; i < len(b); {
		_, size, bad := lex.DecodeRune(b[i:])
		if size > 0 {
			i += size
			continue
		}
		if bad < 0 {
			return i, 0, false
		}
		if bad == 0 {
			return i, 1, false
		}
		return i, bad, false
	}
	return len(b), 0, true
}

// utf8ErrorString formats the error like Rust's Utf8Error Display.
func utf8ErrorString(validUpTo, errorLen int) string {
	if errorLen > 0 {
		return fmt.Sprintf("invalid utf-8 sequence of %d bytes from index %d", errorLen, validUpTo)
	}
	return fmt.Sprintf("incomplete utf-8 byte sequence from index %d", validUpTo)
}

// lossyString is Rust's String::from_utf8_lossy: each maximal invalid
// subsequence becomes one U+FFFD.
func lossyString(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	out := make([]byte, 0, len(b)+8)
	for len(b) > 0 {
		validUpTo, errorLen, ok := utf8Error(b)
		out = append(out, b[:validUpTo]...)
		if ok {
			break
		}
		out = utf8.AppendRune(out, utf8.RuneError)
		if errorLen == 0 {
			break
		}
		b = b[validUpTo+errorLen:]
	}
	return string(out)
}
