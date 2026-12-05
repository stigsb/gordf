package rdfxml

import "fmt"

// SyntaxError is an error in the syntax of the parsed file. Port of
// oxrdfxml's RdfXmlSyntaxError.
//
// I/O errors from the underlying reader are returned as they are, not as a
// SyntaxError (oxrdfxml's RdfXmlParseError::Io).
type SyntaxError struct {
	msg string
	err error
}

// Error returns oxrdfxml's message for the error.
func (e *SyntaxError) Error() string { return e.msg }

// Unwrap returns the underlying XML, IRI or language tag error, if any.
func (e *SyntaxError) Unwrap() error { return e.err }

func errMsg(msg string) *SyntaxError { return &SyntaxError{msg: msg} }

func errMsgf(format string, args ...any) *SyntaxError {
	return &SyntaxError{msg: fmt.Sprintf(format, args...)}
}

func errInvalidIRI(iri string, err error) *SyntaxError {
	return &SyntaxError{msg: fmt.Sprintf("error while parsing IRI '%s': %v", iri, err), err: err}
}

func errInvalidLanguageTag(tag string, err error) *SyntaxError {
	return &SyntaxError{msg: fmt.Sprintf("error while parsing language tag '%s': %v", tag, err), err: err}
}

// fromXML converts a tokenizer error: I/O errors pass through, the others
// become syntax errors with quick-xml's message.
func fromXML(err error) error {
	if xe, ok := err.(*xmlError); ok {
		if xe.kind == xmlErrIO {
			return xe.err
		}
		return &SyntaxError{msg: xe.Error(), err: xe}
	}
	return err
}
