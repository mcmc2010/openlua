package luaio

import (
	"bufio"
	"io"
	"strings"
	"testing"

	"openlua/lua"
)

func newTestFile(s string) *luaFile {
	return &luaFile{r: bufio.NewReader(strings.NewReader(s))}
}

func TestReadLuaNumber(t *testing.T) {
	cases := []struct {
		input string
		want  lua.Value
		ok    bool
		rest  string
	}{
		{"123", int64(123), true, ""},
		{"+42 rest", int64(42), true, " rest"},
		{"  0x10 3.5", int64(16), true, " 3.5"},
		{"3.5e2", float64(350), true, ""},
		{"0x1p4", float64(16), true, ""},
		{".5", float64(0.5), true, ""},
		{"1.", float64(1), true, ""},
		{"abc", nil, false, "abc"},
		{"0x", nil, false, ""},
		{"1e", nil, false, ""},
	}
	for _, tc := range cases {
		lf := newTestFile(tc.input)
		got, ok, err := readLuaNumber(lf, false)
		if err != nil {
			t.Fatalf("readLuaNumber(%q) error: %v", tc.input, err)
		}
		if ok != tc.ok {
			t.Errorf("readLuaNumber(%q) ok = %v, want %v", tc.input, ok, tc.ok)
		}
		if ok && got != tc.want {
			t.Errorf("readLuaNumber(%q) = %#v, want %#v", tc.input, got, tc.want)
		}
		rest, _ := io.ReadAll(lf.r)
		if string(rest) != tc.rest {
			t.Errorf("readLuaNumber(%q) left %q, want %q", tc.input, rest, tc.rest)
		}
	}
}

func TestReadLuaNumberDecimalComma(t *testing.T) {
	lf := newTestFile("1,5")
	got, ok, err := readLuaNumber(lf, true)
	if err != nil || !ok || got != float64(1.5) {
		t.Fatalf("readLuaNumber(1,5) = %#v, %v, %v; want 1.5", got, ok, err)
	}
}

func TestReadLuaNumberOverflow(t *testing.T) {
	input := strings.Repeat("1", 201)
	lf := newTestFile(input)
	got, ok, err := readLuaNumber(lf, false)
	if err != nil {
		t.Fatal(err)
	}
	if ok || got != nil {
		t.Fatalf("overflowing numeral = %#v, %v; want nil, false", got, ok)
	}
}
