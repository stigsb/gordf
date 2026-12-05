package sparql

import (
	"bufio"
	"os"
	"strings"
	"testing"
)

// notIdempotentFile lists the accepted golden cases whose normalized text
// spargebra itself does not reproduce when it parses it again (see
// TestOracleRoundTrip, which regenerates it with -update).
const notIdempotentFile = "testdata/not_idempotent.txt"

func readNotIdempotent(t testing.TB) map[string]bool {
	t.Helper()
	f, err := os.Open(notIdempotentFile)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	out := map[string]bool{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line != "" && !strings.HasPrefix(line, "#") {
			out[line] = true
		}
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestRoundTrip checks spargebra's round-trip property on every accepted
// golden case: the normalized text must parse again, and printing that
// must give the same text back, except for the cases where spargebra
// itself gives different text (aggregates get a new generated variable,
// CONSTRUCT/ASK/DESCRIBE bodies print as a sub-SELECT, a FILTER moves to
// the end of its group, ...). Those must differ in the Go port too.
//
// The input is the golden .out text, which TestGolden checks is what the
// Go port prints.
func TestRoundTrip(t *testing.T) {
	notIdempotent := readNotIdempotent(t)
	seen := map[string]bool{}
	same, differ := 0, 0
	for _, c := range loadGoldenCases(t) {
		if c.rejected {
			continue
		}
		key := c.suite + "/" + c.rel
		seen[key] = true
		q, err := ParseQuery(c.want)
		if err != nil {
			t.Errorf("%s: printed query does not parse again: %v\n%s", key, err, c.want)
			continue
		}
		again := relabelSPARQL(q.String())
		switch {
		case again == c.want && notIdempotent[key]:
			t.Errorf("%s: printing is idempotent, but spargebra's is not", key)
		case again != c.want && !notIdempotent[key]:
			t.Errorf("%s: printing is not idempotent\nfirst:  %s\nsecond: %s", key, c.want, again)
		case again == c.want:
			same++
		default:
			differ++
		}
	}
	for k := range notIdempotent {
		if !seen[k] {
			t.Errorf("%s is listed in %s but is not an accepted golden case", k, notIdempotentFile)
		}
	}
	t.Logf("%d idempotent, %d not idempotent (as in spargebra)", same, differ)
}
