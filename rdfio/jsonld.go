package rdfio

import "iter"

// JSONLDProfile is a JSON-LD profile, as used in the profile parameter of
// the application/ld+json media type. Port of oxjsonld 0.2.5's
// JsonLdProfile.
type JSONLDProfile uint8

// The JSON-LD profiles, in upstream's order. See
// https://www.w3.org/TR/json-ld11/#iana-considerations.
const (
	// JSONLDExpanded is the expanded document form.
	JSONLDExpanded JSONLDProfile = iota
	// JSONLDCompacted is the compacted document form.
	JSONLDCompacted
	// JSONLDContext is a context document.
	JSONLDContext
	// JSONLDFlattened is the flattened document form.
	JSONLDFlattened
	// JSONLDFrame is a frame document.
	JSONLDFrame
	// JSONLDFramed is the framed document form.
	JSONLDFramed
	// JSONLDStreaming is the streaming document form.
	JSONLDStreaming
	numJSONLDProfiles
)

var jsonldProfileIRIs = [numJSONLDProfiles]string{
	"http://www.w3.org/ns/json-ld#expanded",
	"http://www.w3.org/ns/json-ld#compacted",
	"http://www.w3.org/ns/json-ld#context",
	"http://www.w3.org/ns/json-ld#flattened",
	"http://www.w3.org/ns/json-ld#frame",
	"http://www.w3.org/ns/json-ld#framed",
	"http://www.w3.org/ns/json-ld#streaming",
}

// IRI returns the profile's canonical IRI.
func (p JSONLDProfile) IRI() string {
	if p < numJSONLDProfiles {
		return jsonldProfileIRIs[p]
	}
	return ""
}

// JSONLDProfileFromIRI returns the profile with the given IRI (compared
// exactly), and false if there is none.
func JSONLDProfileFromIRI(iri string) (JSONLDProfile, bool) {
	for p, s := range jsonldProfileIRIs {
		if s == iri {
			return JSONLDProfile(p), true
		}
	}
	return 0, false
}

// JSONLDProfileSet is a set of JSON-LD profiles. The zero value is the
// empty set. Port of oxjsonld 0.2.5's JsonLdProfileSet.
type JSONLDProfileSet uint64

// NewJSONLDProfileSet returns the set of the given profiles.
func NewJSONLDProfileSet(profiles ...JSONLDProfile) JSONLDProfileSet {
	var s JSONLDProfileSet
	for _, p := range profiles {
		s = s.With(p)
	}
	return s
}

// Contains reports whether p is in the set.
func (s JSONLDProfileSet) Contains(p JSONLDProfile) bool { return s&(1<<p) != 0 }

// With returns the set with p added.
func (s JSONLDProfileSet) With(p JSONLDProfile) JSONLDProfileSet { return s | 1<<p }

// All yields the profiles in the set, in the order of the constants.
func (s JSONLDProfileSet) All() iter.Seq[JSONLDProfile] {
	return func(yield func(JSONLDProfile) bool) {
		for p := range numJSONLDProfiles {
			if s.Contains(p) && !yield(p) {
				return
			}
		}
	}
}
