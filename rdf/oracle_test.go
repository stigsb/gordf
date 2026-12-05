package rdf

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

// TestOracle checks term parsing and canonical String output against oxrdf
// 0.3.3 itself, using testdata/golden/units.jsonl.gz: every N-Triples and
// N-Quads line in the test data (as a triple and as a quad), seeded random
// term strings (as every kind of term), simple literals with every
// character oxrdf escapes, and language-tagged literal construction. Both
// the output and the error message must match.
func TestOracle(t *testing.T) {
	f, err := os.Open("../testdata/golden/units.jsonl.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(zr)
	sc.Buffer(nil, 1<<20)
	counts := map[string]int{}
	failures := 0
	for sc.Scan() {
		var want struct {
			Op, Kind, In, Lang string
			Out, Err           *string
		}
		if err := json.Unmarshal(sc.Bytes(), &want); err != nil {
			t.Fatal(err)
		}
		var out fmt.Stringer
		var err error
		switch want.Op {
		case "term":
			out, err = parseKind(want.Kind, want.In)
		case "simple":
			out = NewSimpleLiteral(want.In)
		case "lang":
			out, err = NewLanguageTaggedLiteral(want.In, want.Lang)
		default:
			continue
		}
		counts[want.Op+" "+want.Kind]++
		got, gotErr := "", ""
		if err != nil {
			gotErr = err.Error()
		} else {
			got = out.String()
		}
		wantOut, wantErr := deref(want.Out), deref(want.Err)
		if got != wantOut || gotErr != wantErr {
			failures++
			if failures <= 40 {
				t.Errorf("%s %s %q:\n got  %q err %q\n want %q err %q", want.Op, want.Kind, want.In, got, gotErr, wantOut, wantErr)
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if failures > 0 {
		t.Errorf("%d results differ", failures)
	}
	t.Logf("checked %v", counts)
}

func parseKind(kind, s string) (fmt.Stringer, error) {
	switch kind {
	case "namednode":
		return ParseNamedNode(s)
	case "blanknode":
		return ParseBlankNode(s)
	case "literal":
		return ParseLiteral(s)
	case "term":
		return ParseTerm(s)
	case "triple":
		return ParseTriple(s)
	case "quad":
		return ParseQuad(s)
	case "variable":
		return ParseVariable(s)
	}
	panic(kind)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
