package ttl

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// TestSerializerOracle checks the serializers byte for byte against
// oxttl's, through "oracle serialize" (tools/oracle/src/ttl.rs). It needs
// the oracle binary and the .out golden files, so it only runs when
// GORDF_ORACLE names the binary:
//
//	tools/oracle/gen-goldens.sh
//	GORDF_ORACLE=$PWD/tools/oracle/target/release/oracle go test ./ttl -run Oracle
//
// Each golden .out file is canonical N-Quads with blank nodes already
// relabelled, so both sides serialize the same quads.
func TestSerializerOracle(t *testing.T) {
	oracle := os.Getenv("GORDF_ORACLE")
	if oracle == "" {
		t.Skip("set GORDF_ORACLE to the oracle binary to run")
	}
	type job struct {
		rel, format string
		args        []string
		opts        []Option
		input       []byte
	}
	var jobs []job
	for _, c := range goldenCases(t) {
		if c.want == nil {
			continue
		}
		base := c.base
		var prefixArgs []string
		var prefixOpts []Option
		for _, p := range roundTripPrefixes {
			prefixArgs = append(prefixArgs, "prefix="+p[0]+"="+p[1])
			prefixOpts = append(prefixOpts, WithPrefix(p[0], p[1]))
		}
		formats := []string{"nquads", "trig"}
		if c.format == "turtle" || c.format == "ntriples" {
			formats = append(formats, "ntriples", "turtle")
		}
		for _, f := range formats {
			jobs = append(jobs, job{c.rel, f, nil, nil, c.want})
			if f == "trig" || f == "turtle" {
				jobs = append(jobs,
					job{c.rel, f, prefixArgs, prefixOpts, c.want},
					job{c.rel, f, append([]string{"base=" + base}, prefixArgs...), append([]Option{WithBaseIRI(base)}, prefixOpts...), c.want})
			}
		}
	}
	// Local names that need escaping, with and without the ex: prefix.
	for _, f := range []string{"nquads", "trig", "turtle", "ntriples"} {
		jobs = append(jobs, job{"localNameDoc", f, nil, nil, localNameDoc()})
		if f == "trig" || f == "turtle" {
			jobs = append(jobs,
				job{"localNameDoc", f, []string{"prefix=ex=http://ex/"}, []Option{WithPrefix("ex", "http://ex/")}, localNameDoc()},
				job{"localNameDoc", f, []string{"base=http://ex/base/", "prefix=ex=http://ex/"}, []Option{WithBaseIRI("http://ex/base/"), WithPrefix("ex", "http://ex/")}, localNameDoc()})
		}
	}
	var mu sync.Mutex
	matched := 0
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			cmd := exec.Command(oracle, append([]string{"serialize", j.format}, j.args...)...)
			cmd.Stdin = bytes.NewReader(j.input)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			want, err := cmd.Output()
			if err != nil {
				t.Errorf("%s: oracle: %v: %s", j.rel, err, stderr.String())
				return
			}
			quads, err := parseAll("nquads", j.input, "")
			if err != nil {
				t.Errorf("%s: %v", j.rel, err)
				return
			}
			got, err := serializeAs(j.format, quads, j.opts...)
			if err != nil {
				t.Errorf("%s: %v", j.rel, err)
				return
			}
			if !bytes.Equal(got, want) {
				t.Errorf("%s: %s %s: serializer output differs\ngot:\n%s\nwant:\n%s", j.rel, j.format, strings.Join(j.args, " "), got, want)
				return
			}
			mu.Lock()
			matched++
			mu.Unlock()
		}()
	}
	wg.Wait()
	t.Logf("serializer oracle: %d of %d outputs byte-identical", matched, len(jobs))
}

// TestParserOracleCorpus compares the parsers with oxttl's on the golden
// inputs and on the inputs the fuzzers found (in the Go fuzz cache): same
// acceptance, the same canonical output, and the same first error message
// (with its location). Like TestSerializerOracle it runs only when
// GORDF_ORACLE names the oracle binary.
func TestParserOracleCorpus(t *testing.T) {
	oracle := os.Getenv("GORDF_ORACLE")
	if oracle == "" {
		t.Skip("set GORDF_ORACLE to the oracle binary to run")
	}
	cache, err := exec.Command("go", "env", "GOCACHE").Output()
	if err != nil {
		t.Skip(err)
	}
	total, mismatches, messages := 0, 0, 0
	check := func(format string, data []byte, base string) {
		total++
		args := []string{"rdf", format}
		if base != "" {
			args = append(args, base)
		}
		cmd := exec.Command(oracle, args...)
		cmd.Stdin = bytes.NewReader(data)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		want, oerr := cmd.Output()
		quads, gerr := parseAll(format, data, base)
		switch {
		case (oerr == nil) != (gerr == nil):
			mismatches++
			t.Errorf("%s %q: oracle error %v, Go error %v", format, data, oerr, gerr)
		case gerr == nil && !bytes.Equal(canonical(quads), want):
			mismatches++
			t.Errorf("%s %q:\ngot:\n%s\nwant:\n%s", format, data, canonical(quads), want)
		case gerr != nil && gerr.Error() != strings.TrimSuffix(stderr.String(), "\n"):
			messages++
			t.Errorf("%s %q: error message differs:\ngot  %s\nwant %s", format, data, gerr, stderr.String())
		}
	}
	for _, c := range goldenCases(t) {
		base := c.base
		if c.format == "ntriples" || c.format == "nquads" {
			base = ""
		}
		check(c.format, must(os.ReadFile(c.input)), base)
	}
	for fuzzer, format := range map[string]string{"FuzzNTriples": "ntriples", "FuzzNQuads": "nquads", "FuzzTurtle": "turtle", "FuzzTriG": "trig"} {
		dir := filepath.Join(strings.TrimSpace(string(cache)), "fuzz", "github.com/stigsb/gordf/ttl", fuzzer)
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.SplitN(string(raw), "\n", 3)
			if len(lines) < 2 || !strings.HasPrefix(lines[1], "[]byte(") {
				continue
			}
			s, err := strconv.Unquote(strings.TrimSuffix(strings.TrimPrefix(lines[1], "[]byte("), ")"))
			if err != nil {
				continue
			}
			base := ""
			if format == "turtle" || format == "trig" {
				base = fuzzBase
			}
			check(format, []byte(s), base)
		}
	}
	t.Logf("parser oracle on the golden inputs and the fuzz corpus: %d inputs, %d mismatches, %d different error messages", total, mismatches, messages)
}
