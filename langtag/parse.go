package langtag

import "strings"

// ParseError reports why a language tag is not well formed. Messages are
// oxilangtag's, word for word.
type ParseError struct{ kind errKind }

type errKind int

const (
	errEmptyExtension errKind = iota
	errEmptyPrivateUse
	errInvalidSubtag
	errInvalidLanguage
	errSubtagTooLong
	errEmptySubtag
	errTooManyExtlangs
)

func (e *ParseError) Error() string {
	switch e.kind {
	case errEmptyExtension:
		return "If an extension subtag is present, it must not be empty"
	case errEmptyPrivateUse:
		return "If the `x` subtag is present, it must not be empty"
	case errInvalidSubtag:
		return "A subtag fails to parse, it does not match any other subtags"
	case errInvalidLanguage:
		return "The given language subtag is invalid"
	case errSubtagTooLong:
		return "A subtag may be eight characters in length at maximum"
	case errEmptySubtag:
		return "A subtag should not be empty"
	case errTooManyExtlangs:
		return "At maximum three extlangs are allowed"
	}
	return "invalid language tag"
}

func fail(k errKind) (positions, error) { return positions{}, &ParseError{kind: k} }

// out collects the normalized tag. A nil out only validates (upstream's
// VoidOutputBuffer).
type out = strings.Builder

func push(o *out, s string) {
	if o != nil {
		o.WriteString(s)
	}
}

func allPositions(n int) positions { return positions{n, n, n, n, n, n} }

func parseLanguageTag(input string, o *out) (positions, error) {
	// Grandfathered tags
	if len(input) >= 5 {
		for _, tag := range grandfathered {
			if asciiEqualFold(tag, input) {
				push(o, tag)
				return allPositions(len(tag)), nil
			}
		}
	}
	if strings.HasPrefix(input, "x-") || strings.HasPrefix(input, "X-") {
		return parsePrivateUse(input, o)
	}
	return parseLangtag(input, o)
}

type state int

const (
	stateStart state = iota
	stateAfterLanguage
	stateAfterExtLang
	stateAfterScript
	stateAfterRegion
	stateInExtension
	stateInPrivateUse
)

func parseLangtag(input string, o *out) (positions, error) {
	var p positions
	st := stateStart
	// expected: in an extension or private use, no subtag has followed the
	// singleton yet.
	expected := false
	extlangsCount := 0

	position := 0
	for _, subtag := range strings.Split(input, "-") {
		end := position + len(subtag)
		position = end + 1

		switch {
		case subtag == "":
			return fail(errEmptySubtag)
		case len(subtag) > 8:
			return fail(errSubtagTooLong)
		case st == stateStart:
			// Primary language
			if len(subtag) < 2 || !isAlphabetic(subtag) {
				return fail(errInvalidLanguage)
			}
			p.languageEnd = end
			push(o, strings.ToLower(subtag))
			if len(subtag) < 4 {
				// Extlangs are only allowed after short language subtags.
				st = stateAfterLanguage
			} else {
				st = stateAfterExtLang
			}
		case st == stateInPrivateUse:
			if !isAlphanumeric(subtag) {
				return fail(errInvalidSubtag)
			}
			push(o, "-")
			push(o, strings.ToLower(subtag))
			expected = false
		case subtag == "x" || subtag == "X":
			if st == stateInExtension && expected {
				return fail(errEmptyExtension)
			}
			push(o, "-x")
			st, expected = stateInPrivateUse, true
		case len(subtag) == 1 && isAlphanumeric(subtag):
			if st == stateInExtension && expected {
				return fail(errEmptyExtension)
			}
			push(o, "-")
			push(o, strings.ToLower(subtag))
			st, expected = stateInExtension, true
		case st == stateInExtension:
			if !isAlphanumeric(subtag) {
				return fail(errInvalidSubtag)
			}
			p.extensionEnd = end
			push(o, "-")
			push(o, strings.ToLower(subtag))
			expected = false
		case st == stateAfterLanguage && len(subtag) == 3 && isAlphabetic(subtag):
			extlangsCount++
			if extlangsCount > 3 {
				return fail(errTooManyExtlangs)
			}
			p.extlangEnd = end
			push(o, "-")
			push(o, strings.ToLower(subtag))
		case (st == stateAfterLanguage || st == stateAfterExtLang) &&
			len(subtag) == 4 && isAlphabetic(subtag):
			// Script
			p.scriptEnd = end
			push(o, "-")
			push(o, strings.ToUpper(subtag[:1])+strings.ToLower(subtag[1:]))
			st = stateAfterScript
		case (st == stateAfterLanguage || st == stateAfterExtLang || st == stateAfterScript) &&
			(len(subtag) == 2 && isAlphabetic(subtag) || len(subtag) == 3 && isNumeric(subtag)):
			// Region
			p.regionEnd = end
			push(o, "-")
			push(o, strings.ToUpper(subtag))
			st = stateAfterRegion
		case (st == stateAfterLanguage || st == stateAfterExtLang || st == stateAfterScript || st == stateAfterRegion) &&
			isAlphanumeric(subtag) &&
			(len(subtag) >= 5 && isASCIIAlpha(subtag[0]) || len(subtag) >= 4 && isASCIIDigit(subtag[0])):
			// Variant
			p.variantEnd = end
			push(o, "-")
			push(o, strings.ToLower(subtag))
			st = stateAfterRegion
		default:
			return fail(errInvalidSubtag)
		}
	}

	// Check the final state.
	if st == stateInExtension && expected {
		return fail(errEmptyExtension)
	}
	if st == stateInPrivateUse && expected {
		return fail(errEmptyPrivateUse)
	}

	// Parts that are absent end where the previous part ends.
	p.extlangEnd = max(p.extlangEnd, p.languageEnd)
	p.scriptEnd = max(p.scriptEnd, p.extlangEnd)
	p.regionEnd = max(p.regionEnd, p.scriptEnd)
	p.variantEnd = max(p.variantEnd, p.regionEnd)
	p.extensionEnd = max(p.extensionEnd, p.variantEnd)
	return p, nil
}

func parsePrivateUse(input string, o *out) (positions, error) {
	stripped := input[2:]
	if stripped == "" {
		return fail(errEmptyPrivateUse)
	}
	for _, subtag := range strings.Split(stripped, "-") {
		switch {
		case subtag == "":
			return fail(errEmptySubtag)
		case len(subtag) > 8:
			return fail(errSubtagTooLong)
		case !isAlphanumeric(subtag):
			return fail(errInvalidSubtag)
		}
	}
	push(o, strings.ToLower(input))
	return allPositions(len(input)), nil
}

func isASCIIAlpha(b byte) bool { return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' }
func isASCIIDigit(b byte) bool { return b >= '0' && b <= '9' }

func isAlphabetic(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isASCIIAlpha(s[i]) {
			return false
		}
	}
	return true
}

func isNumeric(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isASCIIDigit(s[i]) {
			return false
		}
	}
	return true
}

func isAlphanumeric(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isASCIIAlpha(s[i]) && !isASCIIDigit(s[i]) {
			return false
		}
	}
	return true
}

// asciiEqualFold is Rust's eq_ignore_ascii_case: only ASCII letters fold.
// strings.EqualFold would also fold non-ASCII letters, such as the Kelvin
// sign with "k".
func asciiEqualFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		x, y := a[i], b[i]
		if 'A' <= x && x <= 'Z' {
			x += 'a' - 'A'
		}
		if 'A' <= y && y <= 'Z' {
			y += 'a' - 'A'
		}
		if x != y {
			return false
		}
	}
	return true
}

var grandfathered = [...]string{
	"art-lojban",
	"cel-gaulish",
	"en-GB-oed",
	"i-ami",
	"i-bnn",
	"i-default",
	"i-enochian",
	"i-hak",
	"i-klingon",
	"i-lux",
	"i-mingo",
	"i-navajo",
	"i-pwn",
	"i-tao",
	"i-tay",
	"i-tsu",
	"no-bok",
	"no-nyn",
	"sgn-BE-FR",
	"sgn-BE-NL",
	"sgn-CH-DE",
	"zh-guoyu",
	"zh-hakka",
	"zh-min",
	"zh-min-nan",
	"zh-xiang",
}
