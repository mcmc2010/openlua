package main

import (
	"math"
	"strings"
	"testing"
)

func lexAll(t *testing.T, src string) []Token {
	t.Helper()
	l := NewLexer("=test", []byte(src))
	var out []Token
	for {
		tok := l.Next()
		out = append(out, tok)
		if tok.Kind == TKEOF {
			return out
		}
	}
}

func TestKeywordsAndSymbols(t *testing.T) {
	src := "and break do else elseif end false for function goto if in local nil not or repeat return then true until while // .. ... == >= <= ~= << >> :: + - * / % ^ # & | ~ < > = ( ) { } [ ] ; : , ."
	toks := lexAll(t, src)
	want := []TokenKind{
		TKAnd, TKBreak, TKDo, TKElse, TKElseif, TKEnd, TKFalse, TKFor, TKFunction,
		TKGoto, TKIf, TKIn, TKLocal, TKNil, TKNot, TKOr, TKRepeat, TKReturn, TKThen,
		TKTrue, TKUntil, TKWhile, TKIDiv, TKConcat, TKDots, TKEq, TKGe, TKLe, TKNe,
		TKShl, TKShr, TKDbColon, TKAdd, TKSub, TKMul, TKDiv, TKMod, TKPow, TKLength,
		TKBitAnd, TKBitOr, TKBitXor, TKLt, TKGt, TKAssign, TKLPar, TKRPar, TKLBrace,
		TKRBrace, TKLBracket, TKRBracket, TKSemi, TKColon, TKComma, TKDot, TKEOF,
	}
	if len(toks) != len(want) {
		t.Fatalf("got %d tokens, want %d", len(toks), len(want))
	}
	for i, k := range want {
		if toks[i].Kind != k {
			t.Fatalf("token %d: got %v, want %v", i, toks[i].Kind, k)
		}
	}
}

func TestNumbers(t *testing.T) {
	cases := []struct {
		src  string
		want Value
	}{
		{"0", int64(0)},
		{"42", int64(42)},
		{"3.5", 3.5},
		{".5", 0.5},
		{"1e3", 1000.0},
		{"0x10", int64(16)},
		{"0xFFFFFFFFFFFFFFFF", int64(-1)},
		{"0x1p4", 16.0},
		{"0x1.8p1", 3.0},
		{"9223372036854775807", int64(9223372036854775807)},
		{"9223372036854775808", float64(9223372036854775808.0)},
		{"1e999", math.Inf(1)},
	}
	for _, c := range cases {
		toks := lexAll(t, c.src)
		got := toks[0].N
		if got != c.want {
			t.Errorf("%q: got %#v (%T), want %#v (%T)", c.src, got, got, c.want, c.want)
		}
	}
}

func TestStrings(t *testing.T) {
	src := `"a\nb" 'a\65\x42\u{4F60}' "line\
next" [[
long
string]] [==[x]==]`
	toks := lexAll(t, src)
	got := []string{toks[0].S, toks[1].S, toks[2].S, toks[3].S, toks[4].S}
	want := []string{"a\nb", "aAB你", "line\nnext", "long\nstring", "x"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("string %d: got %q, want %q", i, got[i], want[i])
		}
	}
}

func TestCommentsAndLines(t *testing.T) {
	src := "-- comment\nx --[[ long\ncomment ]] = 1\n--[[\nblock\n]]y"
	toks := lexAll(t, src)
	var names []string
	var lines []int
	for _, tok := range toks {
		if tok.Kind == TKName {
			names = append(names, tok.S)
			lines = append(lines, tok.Line)
		}
	}
	if strings.Join(names, ",") != "x,y" {
		t.Fatalf("names = %v", names)
	}
	if len(lines) != 2 || lines[0] != 2 || lines[1] != 6 {
		t.Fatalf("lines: %v", lines)
	}
}

func TestGlobalIsContextualName(t *testing.T) {
	toks := lexAll(t, "global")
	if toks[0].Kind != TKName || toks[0].S != "global" {
		t.Fatalf("global should lex as a name, got %v", toks[0].Kind)
	}
}

func TestParseNumberSigned(t *testing.T) {
	if v, ok := parseNumber("-9223372036854775808"); !ok || v != int64(-9223372036854775808) {
		t.Fatalf("got %#v %v", v, ok)
	}
	if v, ok := parseNumber("-0xFFFFFFFFFFFFFFFF"); !ok || v != int64(1) {
		t.Fatalf("hex wrap: got %#v %v", v, ok)
	}
	if v, ok := parseNumber("0x1p4"); !ok || v != float64(16) {
		t.Fatalf("hex float: got %#v %v", v, ok)
	}
}

func TestMalformed(t *testing.T) {
	for _, src := range []string{"1e", "0x", `"abc`, `"\q"`, "[[abc", "1..2"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%q: expected error", src)
				}
			}()
			lexAll(t, src)
		}()
	}
}

func TestParseNumberReference(t *testing.T) {
	cases := []struct {
		src  string
		want Value
	}{
		{"0x1.8", 1.5},
		{"0xA.8p1", 21.0},
		{"3e2", 300.0},
		{"0e0", 0.0},
		{"0x.8p1", 1.0},
		{"0x1p-2", 0.25},
		{"1e-3", 0.001},
		{"0x7FFFFFFFFFFFFFFF", int64(9223372036854775807)},
		{"0x8000000000000000", int64(-9223372036854775808)},
		{"0x1p100000", math.Inf(1)},
		{"0x1p-100000", 0.0},
	}
	for _, c := range cases {
		got, ok := parseNumber(c.src)
		if !ok || got != c.want {
			t.Errorf("%q: got %#v ok=%v, want %#v", c.src, got, ok, c.want)
		}
	}
}
