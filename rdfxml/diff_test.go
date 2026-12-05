package rdfxml

import (
	"math/rand/v2"
	"os"
	"testing"
)

// mutations are snippets spliced into the test inputs by
// TestOracleDifferential.
var mutations = []string{
	"<", ">", "/>", "&", ";", "&amp;", "&#65;", "&#x0;", "&lt;", "\"", "'", "=", " ", "\r\n", ":", "]]>",
	"<!--c-->", "<![CDATA[x<y]]>", "<?pi x?>", "\xEF\xBB\xBF", "\xff",
	` xml:lang="en"`, ` xml:lang=""`, ` xml:lang="EN-gb"`, ` xml:base="http://e.org/b/"`, ` xml:base="rel/"`,
	` rdf:parseType="Literal"`, ` rdf:parseType="Resource"`, ` rdf:parseType="Collection"`,
	` rdf:parseType="Triple"`, ` rdf:parseType="Other"`, ` rdf:version="1.2"`, ` rdf:version="1.2-basic"`,
	` its:dir="rtl"`, ` rdf:ID="i"`, ` rdf:nodeID="n"`, ` rdf:about="a"`, ` rdf:resource="r"`,
	` rdf:datatype="http://e.org/d"`, ` rdf:annotation="http://e.org/an"`, ` rdf:annotationNodeID="an"`,
	` xmlns:its="http://www.w3.org/2005/11/its"`, ` xmlns="http://e.org/ns#"`, ` xmlns:e="http://e.org/"`,
	` e:p="v"`, `<rdf:li>x</rdf:li>`, `<e:p>t</e:p>`, `<rdf:Description/>`, `</rdf:Description>`,
	`<e:p rdf:parseType="Literal"><a b="c">d</a></e:p>`,
}

func mutate(r *rand.Rand, doc []byte) []byte {
	out := append([]byte(nil), doc...)
	for n := 1 + r.IntN(3); n > 0; n-- {
		i := r.IntN(len(out) + 1)
		switch r.IntN(3) {
		case 0: // delete a few bytes
			j := min(len(out), i+1+r.IntN(4))
			out = append(out[:i:i], out[j:]...)
		default: // insert a snippet
			m := mutations[r.IntN(len(mutations))]
			out = append(out[:i:i], append([]byte(m), out[i:]...)...)
		}
	}
	return out
}

// TestOracleDifferential compares the parser with oxrdfxml (the oracle
// binary, see tools/oracle) on randomly mutated test inputs: same
// acceptance, same triples, same error message. It is slow, so it only
// runs when GORDF_ORACLE_DIFF is set to the number of cases.
func TestOracleDifferential(t *testing.T) {
	n := 0
	if v := os.Getenv("GORDF_ORACLE_DIFF"); v != "" {
		for _, c := range v {
			n = n*10 + int(c-'0')
		}
	}
	if n == 0 {
		t.Skip("set GORDF_ORACLE_DIFF=<cases> to run")
	}
	if _, _, _, ok := oracle(t, "", ""); !ok {
		t.Skip("oracle not built")
	}
	cases := goldenCases(t)
	r := rand.New(rand.NewPCG(1, 2))
	var accepted, rejected, outDiff, accDiff, msgDiff int
	for i := 0; i < n; i++ {
		c := cases[r.IntN(len(cases))]
		src, err := os.ReadFile(c.src)
		if err != nil {
			t.Fatal(err)
		}
		doc := mutate(r, src)
		lenient := r.IntN(4) == 0
		p, _ := NewParser().WithBaseIRI(c.base)
		if lenient {
			p = p.Lenient()
		}
		triples, err := parseAll(p, doc)
		if lenient {
			// The oracle has no lenient mode; only check for panics.
			continue
		}
		want, msg, ok, _ := oracle(t, c.base, string(doc))
		switch {
		case ok != (err == nil):
			accDiff++
			t.Errorf("case %d (%s): oracle accepted=%v (%s), we got %v\n%q", i, c.name, ok, msg, err, doc)
		case ok && string(canonical(triples)) != want:
			outDiff++
			t.Errorf("case %d (%s): output differs\n%q\ngot\n%s\nwant\n%s", i, c.name, doc, canonical(triples), want)
		case ok:
			accepted++
		default:
			rejected++
			if err.Error() != msg {
				msgDiff++
				t.Logf("case %d (%s): message %q, oracle %q", i, c.name, err.Error(), msg)
			}
		}
	}
	t.Logf("%d cases: %d accepted equal, %d rejected (%d messages differ), %d acceptance mismatches, %d output mismatches",
		n, accepted, rejected, msgDiff, accDiff, outDiff)
}
