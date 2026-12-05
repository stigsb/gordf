package rdfxml

import "strings"

// isName reports whether name matches the XML Name production.
func isName(name string) bool {
	for i, c := range name {
		if i == 0 {
			if !isNameStartChar(c) {
				return false
			}
		} else if !isNameChar(c) {
			return false
		}
	}
	return name != ""
}

// isNCName reports whether name matches the XML NCName production.
func isNCName(name string) bool {
	return isName(name) && !strings.Contains(name, ":")
}

func isNameStartChar(c rune) bool {
	return c == ':' || c >= 'A' && c <= 'Z' || c == '_' || c >= 'a' && c <= 'z' ||
		c >= 0xC0 && c <= 0xD6 || c >= 0xD8 && c <= 0xF6 || c >= 0xF8 && c <= 0x2FF ||
		c >= 0x370 && c <= 0x37D || c >= 0x37F && c <= 0x1FFF || c >= 0x200C && c <= 0x200D ||
		c >= 0x2070 && c <= 0x218F || c >= 0x2C00 && c <= 0x2FEF || c >= 0x3001 && c <= 0xD7FF ||
		c >= 0xF900 && c <= 0xFDCF || c >= 0xFDF0 && c <= 0xFFFD || c >= 0x10000 && c <= 0xEFFFF
}

func isNameChar(c rune) bool {
	return isNameStartChar(c) || c == '-' || c == '.' || c >= '0' && c <= '9' || c == 0xB7 ||
		c >= 0x300 && c <= 0x36F || c >= 0x203F && c <= 0x2040
}
