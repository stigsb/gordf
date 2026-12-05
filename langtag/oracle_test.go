package langtag

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// TestOracle checks Parse and ParseAndNormalize against oxilangtag 0.1.6
// itself, using the "langtag" results in testdata/golden/units.jsonl.gz
// (inputs: every string in oxilangtag's tests, plus seeded random tags).
func TestOracle(t *testing.T) {
	n := 0
	readUnits(t, "langtag", func(raw []byte) {
		var want struct {
			In    string `json:"in"`
			Parse any    `json:"parse"`
			Err   *string
			Norm  any `json:"norm"`
		}
		if err := json.Unmarshal(raw, &want); err != nil {
			t.Fatal(err)
		}
		n++
		tag, err := Parse(want.In)
		if got := partsOrNil(tag, err); !reflect.DeepEqual(got, want.Parse) {
			t.Errorf("Parse(%q) = %v, want %v", want.In, got, want.Parse)
		}
		if want.Err != nil && (err == nil || err.Error() != *want.Err) {
			t.Errorf("Parse(%q) error = %v, want %q", want.In, err, *want.Err)
		}
		norm, err := ParseAndNormalize(want.In)
		if got := partsOrNil(norm, err); !reflect.DeepEqual(got, want.Norm) {
			t.Errorf("ParseAndNormalize(%q) = %v, want %v", want.In, got, want.Norm)
		}
	})
	if n == 0 {
		t.Fatal("no langtag results")
	}
	t.Logf("checked %d tags", n)
}

// partsOrNil mirrors the oracle's JSON for a tag, after a JSON round trip,
// so it compares with what json.Unmarshal gives for the expected value.
func partsOrNil(tag Tag, err error) any {
	if err != nil {
		return nil
	}
	opt := func(s string, ok bool) any {
		if !ok {
			return nil
		}
		return s
	}
	list := func(ss []string) []any {
		out := []any{}
		for _, s := range ss {
			out = append(out, s)
		}
		return out
	}
	exts := []any{}
	for _, e := range tag.ExtensionSubtags() {
		exts = append(exts, []any{string(e.Singleton), e.Content})
	}
	return []any{
		tag.String(),
		tag.PrimaryLanguage(),
		opt(tag.ExtendedLanguage()),
		list(tag.ExtendedLanguageSubtags()),
		tag.FullLanguage(),
		opt(tag.Script()),
		opt(tag.Region()),
		opt(tag.Variant()),
		list(tag.VariantSubtags()),
		opt(tag.Extension()),
		exts,
		opt(tag.PrivateUse()),
		list(tag.PrivateUseSubtags()),
	}
}

func readUnits(t *testing.T, op string, fn func([]byte)) {
	t.Helper()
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
	for sc.Scan() {
		var head struct{ Op string }
		if err := json.Unmarshal(sc.Bytes(), &head); err != nil {
			t.Fatal(err)
		}
		if head.Op == op {
			fn(sc.Bytes())
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
}
