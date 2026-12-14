package lua

import (
	"testing"
	"time"
)

func TestFormatTime(t *testing.T) {
	tm := time.Unix(0, 0).UTC()
	cases := []struct {
		format string
		want   string
	}{
		{"%Y-%m-%d %H:%M:%S", "1970-01-01 00:00:00"},
		{"%c", "Thu Jan  1 00:00:00 1970"},
		{"%x|%X|%r", "01/01/70|00:00:00|12:00:00 AM"},
		{"%a|%A|%b|%B|%p", "Thu|Thursday|Jan|January|AM"},
		{"%j|%U|%W|%V|%G|%g", "001|00|00|01|1970|70"},
		{"%u|%w|%C|%y|%e|%I", "4|4|19|70| 1|12"},
		{"%D|%F|%R|%T", "01/01/70|1970-01-01|00:00|00:00:00"},
		{"%n%t%%", "\n\t%"},
	}
	for _, tc := range cases {
		got, bad, ok := formatTime(tm, tc.format)
		if !ok {
			t.Fatalf("formatTime(%q) rejected specifier %q", tc.format, bad)
		}
		if got != tc.want {
			t.Errorf("formatTime(%q) = %q, want %q", tc.format, got, tc.want)
		}
	}
}

func TestFormatTimeInvalid(t *testing.T) {
	tm := time.Unix(0, 0).UTC()
	for _, tc := range []struct {
		format string
		bad    string
	}{
		{"%Q", "Q"},
		{"%", ""},
		{"%E", "E"},
		{"%Ez", "Ez"},
	} {
		if _, bad, ok := formatTime(tm, tc.format); ok || bad != tc.bad {
			t.Errorf("formatTime(%q) = bad %q, ok %v; want bad %q", tc.format, bad, ok, tc.bad)
		}
	}
}
