package protocol_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// TestWriteFuzzSeedCorpus regenerates the committed seed corpus under testdata/fuzz from fuzzSeeds. It only writes when AETHER_WRITE_FUZZ_CORPUS=1:
//
//	AETHER_WRITE_FUZZ_CORPUS=1 go test -run TestWriteFuzzSeedCorpus ./pkg/protocol
func TestWriteFuzzSeedCorpus(t *testing.T) {
	if os.Getenv("AETHER_WRITE_FUZZ_CORPUS") != "1" {
		t.Skip("set AETHER_WRITE_FUZZ_CORPUS=1 to regenerate testdata/fuzz")
	}
	for name, seeds := range fuzzSeeds() {
		dir := filepath.Join("testdata", "fuzz", name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for i, s := range seeds {
			body := "go test fuzz v1\n[]byte(" + strconv.Quote(string(s)) + ")\n"
			if name == "FuzzDeltaDecoderDecode" {
				// Its second argument is the base snapshot; the committed seeds decode against an empty base.
				body += "[]byte(\"\")\n"
			}
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("seed-%02d", i)), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// TestFuzzSeedCorpusCommitted checks that every fuzz target has a committed seed corpus in testdata/fuzz, so `go test` replays it on every run.
func TestFuzzSeedCorpusCommitted(t *testing.T) {
	for name := range fuzzSeeds() {
		entries, err := os.ReadDir(filepath.Join("testdata", "fuzz", name))
		if err != nil || len(entries) == 0 {
			t.Errorf("%s has no committed seed corpus under testdata/fuzz/%s (regenerate with AETHER_WRITE_FUZZ_CORPUS=1): %v", name, name, err)
		}
	}
}

// fuzzTargetFor names the fuzz target expected for a decoder: DecodeXxx -> FuzzDecodeXxx, the method (*T).Decode -> FuzzTDecode.
func fuzzTargetFor(recv, fn string) string {
	if recv != "" {
		return "Fuzz" + recv + fn
	}
	return "Fuzz" + fn
}

// TestFuzzTargetsCoverEveryDecoder parses pkg/protocol and fails when an exported decoder (a function or method whose name starts with Decode, or AddTargetOf) has no fuzz target with seeds in this package.
func TestFuzzTargetsCoverEveryDecoder(t *testing.T) {
	fset := token.NewFileSet()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var decoders, fuzzers []string
	for _, path := range files {
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || !fd.Name.IsExported() {
				continue
			}
			name := fd.Name.Name
			if strings.HasSuffix(path, "_test.go") {
				if strings.HasPrefix(name, "Fuzz") {
					fuzzers = append(fuzzers, name)
				}
				continue
			}
			if !strings.HasPrefix(name, "Decode") && name != "AddTargetOf" {
				continue
			}
			recv := ""
			if fd.Recv != nil && len(fd.Recv.List) == 1 {
				switch rt := fd.Recv.List[0].Type.(type) {
				case *ast.StarExpr:
					if id, ok := rt.X.(*ast.Ident); ok {
						recv = id.Name
					}
				case *ast.Ident:
					recv = rt.Name
				}
			}
			decoders = append(decoders, fuzzTargetFor(recv, name))
		}
	}
	if len(decoders) == 0 {
		t.Fatal("found no decoders in pkg/protocol")
	}
	have := map[string]bool{}
	for _, n := range fuzzers {
		have[n] = true
	}
	seeds := fuzzSeeds()
	sort.Strings(decoders)
	for _, want := range decoders {
		if !have[want] {
			t.Errorf("decoder has no fuzz target %s", want)
		}
		if _, ok := seeds[want]; !ok {
			t.Errorf("fuzz target %s has no seeds in fuzzSeeds", want)
		}
	}
}
