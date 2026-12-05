package rdfio

import "strings"

// Format is an RDF serialization format. Port of oxrdfio 0.2.5's RdfFormat.
//
// Formats are comparable values: compare them with ==, or switch on them.
// A JSON-LD format carries a set of JSON-LD profiles, so a JSON-LD format
// with a profile is not == [JSONLD]; use [Format.IsJSONLD] to test for any
// JSON-LD format.
//
// [N3] and [JSONLD] are listed for completeness, so that format negotiation
// gives the same answers as upstream, but gordf has no parser or serializer
// for them.
type Format struct {
	kind    kind
	profile JSONLDProfileSet
}

type kind uint8

const (
	kindN3 kind = iota + 1
	kindNQuads
	kindNTriples
	kindRDFXML
	kindTriG
	kindTurtle
	kindJSONLD
)

// The formats, in upstream's order.
var (
	// N3 is https://w3c.github.io/N3/spec/. gordf has no N3 parser.
	N3 = Format{kind: kindN3}
	// NQuads is https://www.w3.org/TR/n-quads/.
	NQuads = Format{kind: kindNQuads}
	// NTriples is https://www.w3.org/TR/n-triples/.
	NTriples = Format{kind: kindNTriples}
	// RDFXML is https://www.w3.org/TR/rdf-syntax-grammar/.
	RDFXML = Format{kind: kindRDFXML}
	// TriG is https://www.w3.org/TR/trig/.
	TriG = Format{kind: kindTriG}
	// Turtle is https://www.w3.org/TR/turtle/.
	Turtle = Format{kind: kindTurtle}
	// JSONLD is https://www.w3.org/TR/json-ld/ with no profile. gordf has no
	// JSON-LD parser.
	JSONLD = Format{kind: kindJSONLD}
)

// JSONLDWithProfile returns the JSON-LD format with the given profiles.
func JSONLDWithProfile(profile JSONLDProfileSet) Format {
	return Format{kind: kindJSONLD, profile: profile}
}

// IsJSONLD reports whether f is JSON-LD, with any profile.
func (f Format) IsJSONLD() bool { return f.kind == kindJSONLD }

// Profile returns the JSON-LD profiles of a JSON-LD format, and the empty
// set for other formats.
func (f Format) Profile() JSONLDProfileSet { return f.profile }

// IRI returns the format's canonical IRI in the Unique URIs for file
// formats registry (https://www.w3.org/ns/formats/).
func (f Format) IRI() string {
	switch f.kind {
	case kindJSONLD:
		return "https://www.w3.org/ns/formats/data/JSON-LD"
	case kindN3:
		return "http://www.w3.org/ns/formats/N3"
	case kindNQuads:
		return "http://www.w3.org/ns/formats/N-Quads"
	case kindNTriples:
		return "http://www.w3.org/ns/formats/N-Triples"
	case kindRDFXML:
		return "http://www.w3.org/ns/formats/RDF_XML"
	case kindTriG:
		return "http://www.w3.org/ns/formats/TriG"
	case kindTurtle:
		return "http://www.w3.org/ns/formats/Turtle"
	}
	return ""
}

// MediaType returns the format's IANA media type.
func (f Format) MediaType() string {
	switch f.kind {
	case kindJSONLD:
		// TODO (upstream): more combinations
		if f.profile.Contains(JSONLDStreaming) {
			return "application/ld+json;profile=http://www.w3.org/ns/json-ld#streaming"
		}
		return "application/ld+json"
	case kindN3:
		return "text/n3"
	case kindNQuads:
		return "application/n-quads"
	case kindNTriples:
		return "application/n-triples"
	case kindRDFXML:
		return "application/rdf+xml"
	case kindTriG:
		return "application/trig"
	case kindTurtle:
		return "text/turtle"
	}
	return ""
}

// FileExtension returns the format's IANA-registered file extension,
// without the dot.
func (f Format) FileExtension() string {
	switch f.kind {
	case kindJSONLD:
		return "jsonld"
	case kindN3:
		return "n3"
	case kindNQuads:
		return "nq"
	case kindNTriples:
		return "nt"
	case kindRDFXML:
		return "rdf"
	case kindTriG:
		return "trig"
	case kindTurtle:
		return "ttl"
	}
	return ""
}

// Name returns the format's name, such as "N-Triples".
func (f Format) Name() string {
	switch f.kind {
	case kindJSONLD:
		// TODO (upstream): more combinations
		if f.profile.Contains(JSONLDStreaming) {
			return "Streaming JSON-LD"
		}
		return "JSON-LD"
	case kindN3:
		return "N3"
	case kindNQuads:
		return "N-Quads"
	case kindNTriples:
		return "N-Triples"
	case kindRDFXML:
		return "RDF/XML"
	case kindTriG:
		return "TriG"
	case kindTurtle:
		return "Turtle"
	}
	return ""
}

// String returns [Format.Name].
func (f Format) String() string { return f.Name() }

// SupportsDatasets reports whether the format can hold RDF datasets (named
// graphs) and not only RDF graphs.
func (f Format) SupportsDatasets() bool {
	switch f.kind {
	case kindJSONLD, kindNQuads, kindTriG:
		return true
	}
	return false
}

// SupportsRDF12 reports whether the format has syntax for RDF 1.2 triple
// terms. Port of upstream's deprecated supports_rdf_star, which gives the
// same answer.
func (f Format) SupportsRDF12() bool {
	switch f.kind {
	case kindNTriples, kindNQuads, kindTurtle, kindTriG:
		return true
	}
	return false
}

type namedFormat struct {
	name   string
	format Format
}

var mediaSubtypes = [...]namedFormat{
	{"activity+json", JSONLD},
	{"json", JSONLD},
	{"ld+json", JSONLD},
	{"jsonld", JSONLD},
	{"n-quads", NQuads},
	{"n-triples", NTriples},
	{"n3", N3},
	{"nquads", NQuads},
	{"ntriples", NTriples},
	{"plain", NTriples},
	{"rdf+xml", RDFXML},
	{"trig", TriG},
	{"turtle", Turtle},
	{"xml", RDFXML},
}

var utf8Charsets = [...]string{"ascii", "utf8", "utf-8"}

// FromMediaType returns the format of a media type such as
// "text/turtle; charset=utf-8", and false if it is not a known RDF format.
//
// It accepts some aliases: "application/xml" gives [RDFXML] even though
// that is not its canonical media type. The type must be "application" or
// "text"; an "x-" prefix on the subtype is ignored; a charset parameter
// other than UTF-8 or ASCII is rejected; a JSON-LD profile parameter (a
// space-separated list of profile IRIs, optionally quoted) sets the
// profiles. Other parameters are ignored.
func FromMediaType(mediaType string) (Format, bool) {
	typeSubtype, parameters, _ := strings.Cut(mediaType, ";")
	typ, subtype, ok := strings.Cut(typeSubtype, "/")
	if !ok {
		return Format{}, false
	}
	typ = trim(typ)
	if !asciiEqualFold(typ, "application") && !asciiEqualFold(typ, "text") {
		return Format{}, false
	}
	subtype = trim(subtype)
	subtype = strings.TrimPrefix(subtype, "x-")

	type param struct{ key, value string }
	var params []param
	if parameters = trim(parameters); parameters != "" {
		for _, p := range strings.Split(parameters, ";") {
			key, value, ok := strings.Cut(p, "=")
			if !ok {
				return Format{}, false
			}
			params = append(params, param{trim(key), trim(value)})
		}
	}

	for _, candidate := range mediaSubtypes {
		if !asciiEqualFold(candidate.name, subtype) {
			continue
		}
		f := candidate.format
		for _, p := range params {
			switch p.key {
			case "charset":
				utf8 := false
				for _, c := range utf8Charsets {
					if asciiEqualFold(c, p.value) {
						utf8 = true
					}
				}
				if !utf8 {
					return Format{}, false // No other charset than UTF-8 is supported
				}
			case "profile":
				value := p.value
				// We remove enclosing double quotes.
				// divergence: upstream panics on a lone `"`; this treats it as
				// an unquoted value.
				if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
					value = value[1 : len(value)-1]
				}
				if f.kind == kindJSONLD {
					for _, v := range strings.Split(value, " ") {
						if profile, ok := JSONLDProfileFromIRI(trim(v)); ok {
							f.profile = f.profile.With(profile)
						}
					}
				}
			}
		}
		return f, true
	}
	return Format{}, false
}

var extensions = [...]namedFormat{
	{"json", JSONLD},
	{"jsonld", JSONLD},
	{"n3", N3},
	{"nq", NQuads},
	{"nt", NTriples},
	{"rdf", RDFXML},
	{"trig", TriG},
	{"ttl", Turtle},
	{"txt", NTriples},
	{"xml", RDFXML},
}

// FromExtension returns the format of a file extension (without the dot),
// compared without regard to ASCII case, and false if it is not known. It
// accepts some aliases, such as "txt" for [NTriples].
func FromExtension(extension string) (Format, bool) {
	for _, candidate := range extensions {
		if asciiEqualFold(candidate.name, extension) {
			return candidate.format, true
		}
	}
	return Format{}, false
}

// asciiEqualFold is Rust's eq_ignore_ascii_case. strings.EqualFold also
// folds non-ASCII letters (U+212A KELVIN SIGN matches "k"), which upstream
// does not.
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

// trim is Rust's str::trim: it strips leading and trailing characters with
// the Unicode White_Space property.
func trim(s string) string { return strings.TrimFunc(s, isRustWhitespace) }

func isRustWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x85, 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}
