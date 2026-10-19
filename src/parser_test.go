package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mustParse(t *testing.T, src string) *Block {
	t.Helper()
	b, err := Parse("=test", []byte(src))
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	return b
}

func parseErr(t *testing.T, src string) string {
	t.Helper()
	_, err := Parse("=test", []byte(src))
	if err == nil {
		t.Fatalf("%q: expected error", src)
	}
	return err.Error()
}

func TestParseReferenceTests(t *testing.T) {
	dir := "../tests"
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Skipf("no tests dir: %v", err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".lua") {
			continue
		}
		src, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Parse("@"+e.Name(), src); err != nil {
			t.Errorf("%s: %v", e.Name(), err)
		}
	}
}

func TestParseConstAssignment(t *testing.T) {
	msg := parseErr(t, "local x <const> = 1; x = 2")
	if !strings.Contains(msg, "attempt to assign to const variable 'x'") {
		t.Fatalf("got %q", msg)
	}
}

func TestParseGlobalNotDeclared(t *testing.T) {
	msg := parseErr(t, "do global y; y = 1; x = 1 end")
	if !strings.Contains(msg, "variable 'x' not declared") {
		t.Fatalf("got %q", msg)
	}
}

func TestParseGlobalConstCollective(t *testing.T) {
	parseErr(t, "global<const> *; math = nil")
	mustParse(t, "global x = 1; global x") // re-declaration shadows
}

func TestParseBreakOutsideLoop(t *testing.T) {
	msg := parseErr(t, "break")
	if !strings.Contains(msg, "break outside loop") {
		t.Fatalf("got %q", msg)
	}
}

func TestParseGotoErrors(t *testing.T) {
	msg := parseErr(t, "goto nowhere")
	if !strings.Contains(msg, "no visible label 'nowhere'") {
		t.Fatalf("got %q", msg)
	}
	msg = parseErr(t, "goto done; local x = 1; ::done:: io.write(x)")
	if !strings.Contains(msg, "jumps into the scope of 'x'") {
		t.Fatalf("got %q", msg)
	}
	// label at end of block may be jumped to over locals
	mustParse(t, "goto done; local x = 1; ::done::")
	msg = parseErr(t, "::a:: ::a::")
	if !strings.Contains(msg, "label 'a' already defined") {
		t.Fatalf("got %q", msg)
	}
}

func TestParseVararg(t *testing.T) {
	msg := parseErr(t, "local function f() return ... end")
	if !strings.Contains(msg, "cannot use '...' outside a vararg function") {
		t.Fatalf("got %q", msg)
	}
	mustParse(t, "local function f(a, ...args) return args.n end")
	mustParse(t, "return ...")
}

func TestParseAttributes(t *testing.T) {
	msg := parseErr(t, "local x <foo> = 1")
	if !strings.Contains(msg, "unknown attribute 'foo'") {
		t.Fatalf("got %q", msg)
	}
	msg = parseErr(t, "local x <close>, y <close> = a, b")
	if !strings.Contains(msg, "multiple to-be-closed variables") {
		t.Fatalf("got %q", msg)
	}
	msg = parseErr(t, "global x <close>")
	if !strings.Contains(msg, "global variables cannot be to-be-closed") {
		t.Fatalf("got %q", msg)
	}
}

func TestParseSyntaxErrors(t *testing.T) {
	for _, src := range []string{
		"if true then",
		"local = 1",
		"f(,)",
		"a.b =",
		"return 1; return 2",
	} {
		parseErr(t, src)
	}
}
