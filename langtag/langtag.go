// Package langtag parses BCP 47 (RFC 5646) language tags and checks that
// they are well formed.
//
// Port of the Rust crate oxilangtag 0.1.6. [Parse] keeps the tag's original
// text, including case, which RDF needs; [ParseAndNormalize] returns the
// RFC 5646 case conventions instead. Neither checks tags against the IANA
// registry, unlike golang.org/x/text/language, which also rewrites them.
package langtag

import "strings"

// positions holds the byte offsets where each part of a tag ends. Port of
// oxilangtag's TagElementsPositions.
type positions struct {
	languageEnd  int
	extlangEnd   int
	scriptEnd    int
	regionEnd    int
	variantEnd   int
	extensionEnd int
}

// Tag is a well-formed BCP 47 language tag. Compare two Tags with their
// String values.
type Tag struct {
	tag string
	pos positions
}

// Parse checks that s is a well-formed language tag and returns it as
// given.
func Parse(s string) (Tag, error) {
	pos, err := parseLanguageTag(s, nil)
	if err != nil {
		return Tag{}, err
	}
	return Tag{tag: s, pos: pos}, nil
}

// ParseAndNormalize checks that s is a well-formed language tag and returns
// it in normalized case: language, extensions and private use in lower case,
// script in title case, region in upper case. Grandfathered tags take their
// registered form.
func ParseAndNormalize(s string) (Tag, error) {
	var b strings.Builder
	b.Grow(len(s))
	pos, err := parseLanguageTag(s, &b)
	if err != nil {
		return Tag{}, err
	}
	return Tag{tag: b.String(), pos: pos}, nil
}

// String returns the tag.
func (t Tag) String() string { return t.tag }

// PrimaryLanguage returns the primary language subtag, such as "zh" in
// "zh-yue-HK". For a grandfathered or private use tag it is the whole tag.
func (t Tag) PrimaryLanguage() string { return t.tag[:t.pos.languageEnd] }

// ExtendedLanguage returns the extended language subtags, such as "yue" in
// "zh-yue-HK", and whether there are any.
func (t Tag) ExtendedLanguage() (string, bool) {
	return t.part(t.pos.languageEnd, t.pos.extlangEnd)
}

// ExtendedLanguageSubtags returns the extended language subtags one by one.
func (t Tag) ExtendedLanguageSubtags() []string {
	s, _ := t.ExtendedLanguage()
	return splitTerminator(s)
}

// FullLanguage returns the primary language with its extended language
// subtags, such as "zh-yue" in "zh-yue-HK".
func (t Tag) FullLanguage() string { return t.tag[:t.pos.extlangEnd] }

// Script returns the script subtag, such as "Latn" in "sr-Latn", and whether
// there is one.
func (t Tag) Script() (string, bool) { return t.part(t.pos.extlangEnd, t.pos.scriptEnd) }

// Region returns the region subtag, such as "HK" in "zh-yue-HK", and
// whether there is one.
func (t Tag) Region() (string, bool) { return t.part(t.pos.scriptEnd, t.pos.regionEnd) }

// Variant returns the variant subtags, such as "rozaj-biske" in
// "sl-rozaj-biske", and whether there are any.
func (t Tag) Variant() (string, bool) { return t.part(t.pos.regionEnd, t.pos.variantEnd) }

// VariantSubtags returns the variant subtags one by one.
func (t Tag) VariantSubtags() []string {
	s, _ := t.Variant()
	return splitTerminator(s)
}

// Extension returns the extension subtags, such as "u-co-phonebk" in
// "de-DE-u-co-phonebk", and whether there are any.
func (t Tag) Extension() (string, bool) { return t.part(t.pos.variantEnd, t.pos.extensionEnd) }

// ExtensionSubtag is one extension: its singleton, such as 'u', and its
// content, such as "co-phonebk".
type ExtensionSubtag struct {
	Singleton byte
	Content   string
}

// ExtensionSubtags returns the extensions one by one.
func (t Tag) ExtensionSubtags() []ExtensionSubtag {
	s, _ := t.Extension()
	return extensions(s)
}

// PrivateUse returns the private use part, such as "x-whatever" in
// "en-US-x-whatever", and whether there is one.
func (t Tag) PrivateUse() (string, bool) {
	switch {
	case strings.HasPrefix(t.tag, "x-"):
		return t.tag, true
	case t.pos.extensionEnd == len(t.tag):
		return "", false
	default:
		return t.tag[t.pos.extensionEnd+1:], true
	}
}

// PrivateUseSubtags returns the private use subtags one by one, without the
// leading "x".
func (t Tag) PrivateUseSubtags() []string {
	s, ok := t.PrivateUse()
	if !ok {
		return nil
	}
	return splitTerminator(s[2:])
}

// MarshalText implements [encoding.TextMarshaler].
func (t Tag) MarshalText() ([]byte, error) { return []byte(t.tag), nil }

// UnmarshalText implements [encoding.TextUnmarshaler]. It validates the
// input like [Parse].
func (t *Tag) UnmarshalText(text []byte) error {
	v, err := Parse(string(text))
	if err != nil {
		return err
	}
	*t = v
	return nil
}

func (t Tag) part(start, end int) (string, bool) {
	if start == end {
		return "", false
	}
	return t.tag[start+1 : end], true
}

// splitTerminator splits on "-" like Rust's split_terminator: an empty
// string gives no parts, and a trailing "-" gives no empty last part.
func splitTerminator(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "-"), "-")
}

// extensions is a port of oxilangtag's ExtensionsIterator.
func extensions(input string) []ExtensionSubtag {
	var out []ExtensionSubtag
	for {
		parts := splitTerminator(input)
		if len(parts) == 0 {
			return out
		}
		singleton := parts[0][0]
		contentSize := 2
		found := false
		for _, part := range parts[1:] {
			if len(part) == 1 {
				out = append(out, ExtensionSubtag{singleton, input[2 : contentSize-1]})
				input = input[contentSize:]
				found = true
				break
			}
			contentSize += len(part) + 1
		}
		if found {
			continue
		}
		if len(input) >= 2 {
			out = append(out, ExtensionSubtag{singleton, input[2:]})
		}
		return out
	}
}
