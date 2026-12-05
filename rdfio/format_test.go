package rdfio

import (
	"slices"
	"testing"
)

// Port of format.rs's test_from_media_type.
func TestFromMediaType(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want Format
		ok   bool
	}{
		{"foo/bar", Format{}, false},
		{"text/csv", Format{}, false},
		{"text/turtle", Turtle, true},
		{"application/x-turtle", Turtle, true},
		{"application/ld+json", JSONLD, true},
		{"application/ld+json;profile=foo", JSONLD, true},
		{"application/ld+json;profile=http://www.w3.org/ns/json-ld#streaming", JSONLDWithProfile(NewJSONLDProfileSet(JSONLDStreaming)), true},
		{"application/ld+json ; profile = \" http://www.w3.org/ns/json-ld#streaming  http://www.w3.org/ns/json-ld#expanded \" ", JSONLDWithProfile(NewJSONLDProfileSet(JSONLDStreaming, JSONLDExpanded)), true},
		// Doc examples.
		{"text/turtle; charset=utf-8", Turtle, true},
		{"application/ld+json ; profile = http://www.w3.org/ns/json-ld#streaming", JSONLDWithProfile(NewJSONLDProfileSet(JSONLDStreaming)), true},
		// Go-specific edge cases, following upstream's code.
		{"application/xml", RDFXML, true},
		{"TEXT/Turtle", Turtle, true},
		{" text / turtle ", Turtle, true},
		{"text/X-turtle", Format{}, false}, // the x- prefix is case-sensitive
		{"text/x-x-turtle", Format{}, false},
		{"image/turtle", Format{}, false},
		{"turtle", Format{}, false},
		{"text/turtle;", Turtle, true},
		{"text/turtle; ", Turtle, true},
		{"text/turtle;charset=utf-8;", Format{}, false}, // empty parameter has no '='
		{"text/turtle;foo", Format{}, false},
		{"text/bar;foo", Format{}, false},
		{"text/turtle;charset=latin1", Format{}, false},
		{"text/turtle;charset=ASCII", Turtle, true},
		{"text/turtle;charset=utf8", Turtle, true},
		{"text/turtle;CHARSET=latin1", Turtle, true}, // parameter names are case-sensitive
		{"text/turtle;profile=http://www.w3.org/ns/json-ld#streaming", Turtle, true},
		{"application/ld+json;profile=\"", JSONLD, true},
		{"application/ld+json;profile=HTTP://www.w3.org/ns/json-ld#streaming", JSONLD, true},
		{"application/json;profile=http://www.w3.org/ns/json-ld#flattened;profile=http://www.w3.org/ns/json-ld#context", JSONLDWithProfile(NewJSONLDProfileSet(JSONLDFlattened, JSONLDContext)), true},
		{"text/plain", NTriples, true},
		{"application/n-quads", NQuads, true},
		{"application/nquads", NQuads, true},
		{"text/n3", N3, true},
		{"application/trig", TriG, true},
		{"application/rdf+xml", RDFXML, true},
		{"application/activity+json", JSONLD, true},
		{"application/jsonld", JSONLD, true},
		{"text/turtle ", Turtle, true}, // trimmed like Rust's str::trim
		{"text/turtle​", Format{}, false},
		{"text/turtKle", Format{}, false}, // KELVIN SIGN is not an ASCII k
	} {
		got, ok := FromMediaType(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("FromMediaType(%q) = %v %v, want %v %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

// Ports of format.rs's doc examples, plus the full table.
func TestFormatTable(t *testing.T) {
	for _, tc := range []struct {
		f                     Format
		iri, mt, ext, name    string
		datasets, rdf12, json bool
	}{
		{N3, "http://www.w3.org/ns/formats/N3", "text/n3", "n3", "N3", false, false, false},
		{NQuads, "http://www.w3.org/ns/formats/N-Quads", "application/n-quads", "nq", "N-Quads", true, true, false},
		{NTriples, "http://www.w3.org/ns/formats/N-Triples", "application/n-triples", "nt", "N-Triples", false, true, false},
		{RDFXML, "http://www.w3.org/ns/formats/RDF_XML", "application/rdf+xml", "rdf", "RDF/XML", false, false, false},
		{TriG, "http://www.w3.org/ns/formats/TriG", "application/trig", "trig", "TriG", true, true, false},
		{Turtle, "http://www.w3.org/ns/formats/Turtle", "text/turtle", "ttl", "Turtle", false, true, false},
		{JSONLD, "https://www.w3.org/ns/formats/data/JSON-LD", "application/ld+json", "jsonld", "JSON-LD", true, false, true},
		{JSONLDWithProfile(NewJSONLDProfileSet(JSONLDExpanded)), "https://www.w3.org/ns/formats/data/JSON-LD", "application/ld+json", "jsonld", "JSON-LD", true, false, true},
		{JSONLDWithProfile(NewJSONLDProfileSet(JSONLDStreaming, JSONLDFramed)), "https://www.w3.org/ns/formats/data/JSON-LD", "application/ld+json;profile=http://www.w3.org/ns/json-ld#streaming", "jsonld", "Streaming JSON-LD", true, false, true},
	} {
		if got := tc.f.IRI(); got != tc.iri {
			t.Errorf("%v.IRI() = %q", tc.f, got)
		}
		if got := tc.f.MediaType(); got != tc.mt {
			t.Errorf("%v.MediaType() = %q", tc.f, got)
		}
		if got := tc.f.FileExtension(); got != tc.ext {
			t.Errorf("%v.FileExtension() = %q", tc.f, got)
		}
		if got := tc.f.Name(); got != tc.name || tc.f.String() != tc.name {
			t.Errorf("Name() = %q", got)
		}
		if got := tc.f.SupportsDatasets(); got != tc.datasets {
			t.Errorf("%v.SupportsDatasets() = %v", tc.f, got)
		}
		if got := tc.f.SupportsRDF12(); got != tc.rdf12 {
			t.Errorf("%v.SupportsRDF12() = %v", tc.f, got)
		}
		if got := tc.f.IsJSONLD(); got != tc.json {
			t.Errorf("%v.IsJSONLD() = %v", tc.f, got)
		}
		// The canonical media type and extension map back to the format
		// (without profiles for the extension).
		if got, ok := FromMediaType(tc.f.MediaType()); !ok || got.kind != tc.f.kind {
			t.Errorf("FromMediaType(%q) = %v %v", tc.f.MediaType(), got, ok)
		}
		if got, ok := FromExtension(tc.f.FileExtension()); !ok || got.kind != tc.f.kind || got.profile != 0 {
			t.Errorf("FromExtension(%q) = %v %v", tc.f.FileExtension(), got, ok)
		}
	}
}

func TestFromExtension(t *testing.T) {
	for in, want := range map[string]Format{
		"nt": NTriples, "NT": NTriples, "txt": NTriples, "nq": NQuads, "ttl": Turtle, "trig": TriG,
		"rdf": RDFXML, "xml": RDFXML, "n3": N3, "json": JSONLD, "jsonld": JSONLD,
	} {
		if got, ok := FromExtension(in); !ok || got != want {
			t.Errorf("FromExtension(%q) = %v %v", in, got, ok)
		}
	}
	for _, in := range []string{"", ".nt", "nquads", "owl", "nK"} {
		if got, ok := FromExtension(in); ok {
			t.Errorf("FromExtension(%q) = %v", in, got)
		}
	}
}

// Ports of oxjsonld's profile.rs doc examples.
func TestJSONLDProfiles(t *testing.T) {
	if got := JSONLDExpanded.IRI(); got != "http://www.w3.org/ns/json-ld#expanded" {
		t.Errorf("IRI = %q", got)
	}
	if p, ok := JSONLDProfileFromIRI("http://www.w3.org/ns/json-ld#expanded"); !ok || p != JSONLDExpanded {
		t.Errorf("FromIRI = %v %v", p, ok)
	}
	for p := range numJSONLDProfiles {
		if q, ok := JSONLDProfileFromIRI(p.IRI()); !ok || q != p {
			t.Errorf("round trip %v", p)
		}
	}
	var s JSONLDProfileSet
	s = s.With(JSONLDExpanded)
	s = s.With(JSONLDStreaming)
	if !s.Contains(JSONLDStreaming) || s.Contains(JSONLDFrame) {
		t.Error("Contains")
	}
	if got := slices.Collect(s.All()); !slices.Equal(got, []JSONLDProfile{JSONLDExpanded, JSONLDStreaming}) {
		t.Errorf("All = %v", got)
	}
}
