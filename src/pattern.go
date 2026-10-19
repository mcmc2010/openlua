package main

import (
	"fmt"
	"strings"
)

// Port of lstrlib.c's pattern matcher (byte-oriented, as in Lua).

const (
	capUnfinished = -1
	capPosition   = -2
	maxCaptures   = 32
)

type capture struct {
	init int
	len  int
}

type matchState struct {
	src   []byte
	pat   []byte
	level int
	depth int
	caps  [maxCaptures]capture
}

func (ms *matchState) classEnd(p int) int {
	if p >= len(ms.pat) {
		return -1
	}
	c := ms.pat[p]
	p++
	switch c {
	case '%':
		if p >= len(ms.pat) {
			return -1
		}
		if ms.pat[p] == 'b' {
			if p+2 >= len(ms.pat) {
				return -1
			}
			return p + 3
		}
		return p + 1
	case '[':
		if p < len(ms.pat) && ms.pat[p] == '^' {
			p++
		}
		for {
			if p >= len(ms.pat) {
				return -1
			}
			c := ms.pat[p]
			p++
			if c == '%' && p < len(ms.pat) {
				p++
			}
			if p >= len(ms.pat) {
				return -1
			}
			if ms.pat[p] == ']' {
				return p + 1
			}
		}
	}
	return p
}

func isAlphaByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}
func isDigitByte(c byte) bool { return c >= '0' && c <= '9' }
func isLowerByte(c byte) bool { return c >= 'a' && c <= 'z' }
func isUpperByte(c byte) bool { return c >= 'A' && c <= 'Z' }
func isSpaceByteC(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\v' || c == '\f' || c == '\r'
}
func isPunctByte(c byte) bool {
	return c > 32 && c < 127 && !isAlphaByte(c) && !isDigitByte(c)
}
func isCntrlByte(c byte) bool { return c < 32 || c == 127 }
func isGraphByte(c byte) bool { return c > 32 && c < 127 }
func isXDigitByte(c byte) bool {
	return isDigitByte(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func matchClass(c byte, cl byte) bool {
	var res bool
	switch cl | 0x20 {
	case 'a':
		res = isAlphaByte(c)
	case 'c':
		res = isCntrlByte(c)
	case 'd':
		res = isDigitByte(c)
	case 'g':
		res = isGraphByte(c)
	case 'l':
		res = isLowerByte(c)
	case 'p':
		res = isPunctByte(c)
	case 's':
		res = isSpaceByteC(c)
	case 'u':
		res = isUpperByte(c)
	case 'w':
		res = isAlphaByte(c) || isDigitByte(c)
	case 'x':
		res = isXDigitByte(c)
	case 'z':
		res = c == 0
	default:
		return cl == c
	}
	if cl >= 'A' && cl <= 'Z' {
		return !res
	}
	return res
}

func (ms *matchState) matchBracketClass(c byte, p, ec int) bool {
	sig := true
	p++
	if p < ec && ms.pat[p] == '^' {
		sig = false
		p++
	}
	for p < ec {
		if ms.pat[p] == '%' {
			p++
			if p < ec && matchClass(c, ms.pat[p]) {
				return sig
			}
			p++
			continue
		}
		if p+2 < ec && ms.pat[p+1] == '-' {
			if ms.pat[p] <= c && c <= ms.pat[p+2] {
				return sig
			}
			p += 3
			continue
		}
		if ms.pat[p] == c {
			return sig
		}
		p++
	}
	return !sig
}

func (ms *matchState) singleMatch(s, p, ep int) bool {
	if s >= len(ms.src) {
		return false
	}
	c := ms.src[s]
	switch ms.pat[p] {
	case '.':
		return true
	case '%':
		return matchClass(c, ms.pat[p+1])
	case '[':
		return ms.matchBracketClass(c, p, ep-1)
	default:
		return ms.pat[p] == c
	}
}

func (ms *matchState) matchBalance(s, p int) int {
	if p+1 >= len(ms.pat) {
		panic(&LuaError{Value: "malformed pattern (missing arguments to '%b')"})
	}
	if s >= len(ms.src) || ms.src[s] != ms.pat[p] {
		return -1
	}
	open, close := ms.pat[p], ms.pat[p+1]
	cont := 1
	for s++; s < len(ms.src); s++ {
		if ms.src[s] == close {
			cont--
			if cont == 0 {
				return ms.match(s+1, p+2)
			}
		} else if ms.src[s] == open {
			cont++
		}
	}
	return -1
}

func (ms *matchState) maxExpand(s, p, ep int) int {
	i := 0
	for ms.singleMatch(s+i, p, ep) {
		i++
	}
	for ; i >= 0; i-- {
		if res := ms.match(s+i, ep+1); res != -1 {
			return res
		}
	}
	return -1
}

func (ms *matchState) minExpand(s, p, ep int) int {
	for {
		if res := ms.match(s, ep+1); res != -1 {
			return res
		}
		if ms.singleMatch(s, p, ep) {
			s++
		} else {
			return -1
		}
	}
}

func (ms *matchState) startCapture(s, p, what int) int {
	if ms.level >= maxCaptures {
		panic(&LuaError{Value: "too many captures"})
	}
	ms.caps[ms.level] = capture{init: s, len: what}
	ms.level++
	res := ms.match(s, p)
	if res == -1 {
		ms.level--
	}
	return res
}

func (ms *matchState) captureToClose() int {
	for l := ms.level - 1; l >= 0; l-- {
		if ms.caps[l].len == capUnfinished {
			return l
		}
	}
	panic(&LuaError{Value: "invalid pattern capture"})
}

func (ms *matchState) endCapture(s, p int) int {
	l := ms.captureToClose()
	ms.caps[l].len = s - ms.caps[l].init
	res := ms.match(s, p)
	if res == -1 {
		ms.caps[l].len = capUnfinished
	}
	return res
}

func (ms *matchState) matchCapture(s, l, p int) int {
	if l < 0 || l >= ms.level || ms.caps[l].len == capUnfinished {
		panic(&LuaError{Value: fmt.Sprintf("invalid capture index %%%d", l+1)})
	}
	init := ms.caps[l].init
	ln := ms.caps[l].len
	if ms.caps[l].len == capPosition {
		ln = 0
		init = ms.caps[l].init
	}
	if len(ms.src)-s >= ln && string(ms.src[init:init+ln]) == string(ms.src[s:s+ln]) {
		return ms.match(s+ln, p)
	}
	return -1
}

func (ms *matchState) match(s, p int) int {
	ms.depth++
	if ms.depth > 200 {
		panic(&LuaError{Value: "pattern too complex"})
	}
	defer func() { ms.depth-- }()
	if p >= len(ms.pat) {
		return s
	}
	switch ms.pat[p] {
	case '(':
		if p+1 < len(ms.pat) && ms.pat[p+1] == ')' {
			return ms.startCapture(s, p+2, capPosition)
		}
		return ms.startCapture(s, p+1, capUnfinished)
	case ')':
		return ms.endCapture(s, p+1)
	case '$':
		if p+1 == len(ms.pat) {
			if s == len(ms.src) {
				return s
			}
			return -1
		}
	case '%':
		if p+1 < len(ms.pat) {
			switch ms.pat[p+1] {
			case 'b':
				return ms.matchBalance(s, p+2)
			case 'f':
				p += 2
				if p >= len(ms.pat) || ms.pat[p] != '[' {
					panic(&LuaError{Value: "missing '[' after '%f' in pattern"})
				}
				ep := ms.classEnd(p)
				if ep == -1 {
					panic(&LuaError{Value: "malformed pattern (missing ']')"})
				}
				var prev byte
				if s > 0 {
					prev = ms.src[s-1]
				}
				if ms.matchBracketClass(prev, p, ep-1) {
					return -1
				}
				var cur byte
				if s < len(ms.src) {
					cur = ms.src[s]
				}
				if ms.matchBracketClass(cur, p, ep-1) {
					return ms.match(s, ep)
				}
				return -1
			case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
				return ms.matchCapture(s, int(ms.pat[p+1])-int('1'), p+2)
			}
		}
	}
	ep := ms.classEnd(p)
	if ep == -1 {
		panic(&LuaError{Value: "malformed pattern"})
	}
	if ep < len(ms.pat) {
		switch ms.pat[ep] {
		case '?':
			if ms.singleMatch(s, p, ep) {
				if res := ms.match(s+1, ep+1); res != -1 {
					return res
				}
			}
			return ms.match(s, ep+1)
		case '+':
			if !ms.singleMatch(s, p, ep) {
				return -1
			}
			return ms.maxExpand(s+1, p, ep)
		case '*':
			return ms.maxExpand(s, p, ep)
		case '-':
			return ms.minExpand(s, p, ep)
		}
	}
	if !ms.singleMatch(s, p, ep) {
		return -1
	}
	return ms.match(s+1, ep)
}

func (ms *matchState) pushOneCapture(i, s, e int) Value {
	if i >= ms.level {
		if i == 0 {
			return string(ms.src[s:e])
		}
		panic(&LuaError{Value: fmt.Sprintf("invalid capture index %%%d", i+1)})
	}
	c := ms.caps[i]
	if c.len == capUnfinished {
		panic(&LuaError{Value: "unfinished capture"})
	}
	if c.len == capPosition {
		return int64(c.init + 1)
	}
	return string(ms.src[c.init : c.init+c.len])
}

func (ms *matchState) pushCaptures(s, e int, wholeIfNone bool) []Value {
	n := ms.level
	if n == 0 && wholeIfNone {
		return []Value{string(ms.src[s:e])}
	}
	out := make([]Value, n)
	for i := 0; i < n; i++ {
		out[i] = ms.pushOneCapture(i, s, e)
	}
	return out
}

// pattern helpers exposed to the string library

func posRelat(pos int64, l int) int {
	if pos >= 0 {
		return int(pos)
	}
	if -pos > int64(l) {
		return 0
	}
	return l + int(pos) + 1
}

func (st *State) newMatch(s, p string) *matchState {
	return &matchState{src: []byte(s), pat: []byte(p)}
}

func strFind(st *State, args []Value) []Value {
	s := strArg(st, args, 0)
	p := strArg(st, args, 1)
	init := int64(1)
	if v := argN(args, 2); v != nil {
		init, _ = numberToInteger(v)
	}
	plain := truthy(argN(args, 3))
	if plain {
		idx := strings.Index(s[maxInt(0, posRelat(init, len(s))-1):], p)
		if idx < 0 {
			return []Value{nil}
		}
		start := idx + maxInt(0, posRelat(init, len(s))-1)
		return []Value{int64(start + 1), int64(start + len(p))}
	}
	ms := st.newMatch(s, p)
	anchor := len(p) > 0 && p[0] == '^'
	pp := 0
	if anchor {
		pp = 1
	}
	start := posRelat(init, len(s)) - 1
	if start < 0 {
		start = 0
	}
	for s1 := start; s1 <= len(ms.src); s1++ {
		ms.level = 0
		if e := ms.match(s1, pp); e != -1 {
			out := []Value{int64(s1 + 1), int64(e)}
			out = append(out, ms.pushCaptures(s1, e, false)...)
			return out
		}
		if anchor {
			break
		}
	}
	return []Value{nil}
}

func strMatch(st *State, args []Value) []Value {
	s := strArg(st, args, 0)
	p := strArg(st, args, 1)
	init := int64(1)
	if v := argN(args, 2); v != nil {
		init, _ = numberToInteger(v)
	}
	ms := st.newMatch(s, p)
	anchor := len(p) > 0 && p[0] == '^'
	pp := 0
	if anchor {
		pp = 1
	}
	start := posRelat(init, len(s)) - 1
	if start < 0 {
		start = 0
	}
	for s1 := start; s1 <= len(ms.src); s1++ {
		ms.level = 0
		if e := ms.match(s1, pp); e != -1 {
			return ms.pushCaptures(s1, e, true)
		}
		if anchor {
			break
		}
	}
	return []Value{nil}
}

func strGmatch(st *State, args []Value) []Value {
	s := strArg(st, args, 0)
	p := strArg(st, args, 1)
	ms := st.newMatch(s, p)
	pos := 0
	if v := argN(args, 2); v != nil {
		n, _ := numberToInteger(v)
		pos = posRelat(n, len(s)) - 1
		if pos < 0 {
			pos = 0
		}
	}
	lastmatch := -1
	cell1, cell2 := new(Value), new(Value)
	iter := &GoFunction{Name: "gmatch_iter", Upvals: []*Value{cell1, cell2}, Fn: func(st *State, _ []Value) []Value {
		for s1 := pos; s1 <= len(ms.src); s1++ {
			ms.level = 0
			if e := ms.match(s1, 0); e != -1 && e != lastmatch {
				pos = e
				lastmatch = e
				return ms.pushCaptures(s1, e, true)
			}
		}
		pos = len(ms.src) + 1
		return []Value{nil}
	}}
	return []Value{iter}
}

func strGsub(st *State, args []Value) []Value {
	s := strArg(st, args, 0)
	p := strArg(st, args, 1)
	repl := argN(args, 2)
	maxN := int64(-1)
	if v := argN(args, 3); v != nil {
		maxN, _ = numberToInteger(v)
	}
	ms := st.newMatch(s, p)
	anchor := len(p) > 0 && p[0] == '^'
	pp := 0
	if anchor {
		pp = 1
	}
	var b strings.Builder
	pos := 0
	lastmatch := -1
	count := int64(0)
	changed := false
	for maxN < 0 || count < maxN {
		ms.level = 0
		e := ms.match(pos, pp)
		if e != -1 && e != lastmatch {
			count++
			var caps []Value
			if ms.level == 0 {
				caps = []Value{s[pos:e]}
			} else {
				caps = ms.pushCaptures(pos, e, false)
			}
			rep, did := st.gsubReplacement(repl, caps, s[pos:e])
			b.WriteString(rep)
			changed = changed || did
			pos = e
			lastmatch = e
		} else if pos < len(ms.src) {
			b.WriteByte(ms.src[pos])
			pos++
		} else {
			break
		}
		if anchor {
			break
		}
	}
	b.WriteString(s[pos:])
	if !changed {
		return []Value{s, count}
	}
	return []Value{b.String(), count}
}

func (st *State) gsubReplacement(repl Value, caps []Value, whole string) (string, bool) {
	var value Value
	switch r := repl.(type) {
	case string:
		var b strings.Builder
		for i := 0; i < len(r); i++ {
			if r[i] == '%' && i+1 < len(r) {
				i++
				d := r[i]
				if d == '%' {
					b.WriteByte('%')
				} else if d >= '0' && d <= '9' {
					idx := int(d - '0')
					if idx == 0 {
						b.WriteString(whole)
					} else if idx <= len(caps) {
						b.WriteString(st.tostring(caps[idx-1]))
					} else {
						st.rtError("invalid capture index %%%d", idx)
					}
				} else {
					st.rtError("invalid use of '%%' in replacement string")
				}
			} else {
				b.WriteByte(r[i])
			}
		}
		return b.String(), true
	case *Table:
		var key Value = whole
		if len(caps) > 0 {
			key = caps[0]
		}
		value = st.index(r, key)
	default:
		if isFunction(repl) {
			func() {
				st.nonYield++
				defer func() { st.nonYield-- }()
				value = firstValue(st.call(repl, caps))
			}()
		} else {
			st.rtError("bad argument #3 to 'gsub' (string/function/table expected)")
		}
	}
	if value == nil || value == false {
		return whole, false
	}
	s, ok := concatString(value)
	if !ok {
		st.rtError("invalid replacement value (a %s)", typeName(value))
	}
	return s, true
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
