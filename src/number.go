package main

import (
	"errors"
	"math/big"
	"strconv"
	"strings"
)

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isHexDigit(c byte) bool {
	return isDigit(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func hexValue(c byte) uint64 {
	switch {
	case c >= '0' && c <= '9':
		return uint64(c - '0')
	case c >= 'a' && c <= 'f':
		return uint64(c-'a') + 10
	default:
		return uint64(c-'A') + 10
	}
}

// parseNumber converts a numeral token into an int64 or float64 following
// Lua 5.5 rules: decimal integers that fit become integers, hexadecimal
// integers wrap modulo 2^64, everything else (including overflowing decimal
// integers) becomes a float.
func parseNumber(s string) (Value, bool) {
	if v, ok := parseInteger(s); ok {
		return v, true
	}
	if f, ok := parseLuaFloat(s); ok {
		return f, true
	}
	return nil, false
}

func parseInteger(s string) (int64, bool) {
	i := 0
	neg := false
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		neg = s[i] == '-'
		i++
	}
	if i+1 < len(s) && s[i] == '0' && (s[i+1] == 'x' || s[i+1] == 'X') {
		i += 2
		var a uint64
		n := 0
		for i < len(s) && isHexDigit(s[i]) {
			a = a*16 + hexValue(s[i])
			i++
			n++
		}
		if n == 0 || i != len(s) {
			return 0, false
		}
		if neg {
			a = ^a + 1 // 0 - a (mod 2^64)
		}
		return int64(a), true
	}
	var a uint64
	n := 0
	const maxi = uint64(1)<<63 - 1
	for i < len(s) && isDigit(s[i]) {
		d := uint64(s[i] - '0')
		if a > maxi/10 || (a == maxi/10 && d > maxi%10) {
			if !neg || a > maxi/10 || (a == maxi/10 && d > maxi%10+1) {
				return 0, false
			}
		}
		a = a*10 + d
		i++
		n++
	}
	if n == 0 || i != len(s) {
		return 0, false
	}
	if neg {
		return int64(^a + 1), true
	}
	return int64(a), true
}

// parseLuaFloat mirrors luaO_str2num's float branch (l_str2d + lua_strx2number)
// but uses Go's correctly-rounded parsers instead of strtod.
func parseLuaFloat(s string) (float64, bool) {
	if s == "" || strings.ContainsAny(s, "nN") {
		return 0, false
	}
	// Restrict to the characters C's strtod could consume so that Go-only
	// syntax (underscores, "Inf", "NaN") is rejected.
	for i := 0; i < len(s); i++ {
		c := s[i]
		if isHexDigit(c) || c == 'x' || c == 'X' || c == 'p' || c == 'P' ||
			c == 'e' || c == 'E' || c == '.' || c == '+' || c == '-' {
			continue
		}
		return 0, false
	}
	hex := false
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	if i+1 < len(s) && s[i] == '0' && (s[i+1] == 'x' || s[i+1] == 'X') {
		hex = true
	}
	if hex {
		// C's strtod accepts hex floats without a binary exponent ("0x1.8"),
		// while Go's parser wants one; add a harmless p0 in that case.
		if !strings.ContainsAny(s, "pP") {
			s += "p0"
		}
		f, _, err := big.ParseFloat(s, 0, 53, big.ToNearestEven)
		if err != nil {
			return 0, false
		}
		fv, _ := f.Float64()
		return fv, true
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		if errors.Is(err, strconv.ErrRange) {
			return f, true
		}
		return 0, false
	}
	return f, true
}

// parseIntBase implements tonumber(s, base) for bases 2..36 (luaO_str2num's
// integer path with an explicit base); returns nil when the string is invalid.
func parseIntBase(s string, base int) (int64, bool) {
	i := 0
	for i < len(s) && isSpaceByte(s[i]) {
		i++
	}
	neg := false
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		neg = s[i] == '-'
		i++
	}
	if i >= len(s) {
		return 0, false
	}
	var a uint64
	n := 0
	for i < len(s) {
		c := s[i]
		var d int
		switch {
		case c >= '0' && c <= '9':
			d = int(c - '0')
		case c >= 'a' && c <= 'z':
			d = int(c-'a') + 10
		case c >= 'A' && c <= 'Z':
			d = int(c-'A') + 10
		default:
			d = base
		}
		if d >= base {
			break
		}
		a = a*uint64(base) + uint64(d) // wrap around like Lua
		i++
		n++
	}
	for ; i < len(s); i++ {
		if !isSpaceByte(s[i]) {
			return 0, false
		}
	}
	if n == 0 {
		return 0, false
	}
	if neg {
		a = ^a + 1
	}
	return int64(a), true
}

func isSpaceByte(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\v', '\f', '\r':
		return true
	}
	return false
}
