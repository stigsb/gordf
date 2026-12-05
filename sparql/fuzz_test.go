package sparql

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// FuzzParseQuery checks spargebra's fuzz properties on arbitrary input:
// the parser does not panic, a query it accepts prints a normalized text
// that it accepts again, and parsing that text twice prints the same thing
// (after relabelling generated names). The round-trip is not required to
// be a fixpoint: spargebra's is not (see TestRoundTrip).
//
// With GORDF_ORACLE_FUZZ=1 and the oracle binary built, every input is also
// run through the oracle, and the Go port must agree with it on
// accept/reject and on the printed text, for the input and for the second
// round.
//
// The corpus is seeded with the W3C and extra .rq inputs.
func FuzzParseQuery(f *testing.F) {
	for _, dir := range []string{"../testdata/rdf-tests/sparql", "../testdata/sparql-extra"} {
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(path, ".rq") {
				if b, err := os.ReadFile(path); err == nil {
					f.Add(string(b))
				}
			}
			return nil
		})
	}
	oracle := ""
	if os.Getenv("GORDF_ORACLE_FUZZ") == "1" {
		oracle = oraclePath(f)
	}
	const base = "https://example.test/fuzz.rq"
	f.Fuzz(func(t *testing.T, in string) {
		p, _ := NewParser().WithBaseIRI(base)
		q, err := p.ParseQuery(in)
		if oracle != "" {
			want, wantOK, oerr := runOracle(oracle, base, in)
			if oerr == nil {
				if wantOK != (err == nil) {
					t.Fatalf("accept/reject differs: go err=%v, oracle accepts=%v", err, wantOK)
				}
				if wantOK {
					if got := relabelSPARQL(q.String()); got != want {
						t.Fatalf("output differs\n got: %s\nwant: %s", got, want)
					}
				}
			}
		}
		if err != nil {
			return
		}
		raw1 := q.String()
		if q.String() != raw1 {
			t.Fatal("printing is not deterministic")
		}
		// Re-parse the raw text: relabelling can merge a generated
		// variable with a user variable that is called ?g0.
		q2, err := ParseQuery(raw1)
		if err != nil {
			t.Fatalf("printed query does not parse again: %v\n%s", err, raw1)
		}
		raw2 := q2.String()
		if _, err := ParseQuery(raw2); err != nil {
			t.Fatalf("second-round text does not parse: %v\n%s", err, raw2)
		}
		q3, err := ParseQuery(raw1)
		if err != nil {
			t.Fatalf("printed query does not parse a second time: %v", err)
		}
		if a, b := relabelSPARQL(q3.String()), relabelSPARQL(raw2); a != b {
			t.Fatalf("parsing the same text twice prints different things\n%s\n%s", a, b)
		}
		if oracle != "" {
			s1 := relabelSPARQL(raw1)
			got, gotOK := goResult("", s1)
			want, ok, oerr := runOracle(oracle, "", s1)
			if oerr == nil && (ok != gotOK || want != got) {
				t.Fatalf("second round differs from the oracle\n got: %s (accepted=%v)\nwant: %s (accepted=%v)", got, gotOK, want, ok)
			}
		}
	})
}
