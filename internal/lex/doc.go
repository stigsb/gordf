// Package lex holds the lexical rules shared by the ttl and sparql packages:
// IRIREF, prefixed names (including PN_LOCAL escapes), string escapes,
// numeric literals, language tags and blank node labels.
//
// Upstream oxttl and spargebra each have their own copy of these rules. Here
// they are written once, as small functions over runes, not as one shared
// token stream.
package lex
