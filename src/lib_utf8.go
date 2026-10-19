package main

// Port of lutf8lib.c: strict/lax UTF-8 decoding (Lua allows up to 6-byte
// extended sequences when lax).

func utf8Decode(s []byte, pos int, lax bool) (uint32, int, bool) {
	if pos >= len(s) {
		return 0, 0, false
	}
	c := s[pos]
	if c < 0x80 {
		return uint32(c), 1, true
	}
	var count int
	var cp uint32
	switch {
	case c&0xE0 == 0xC0:
		count, cp = 1, uint32(c&0x1F)
	case c&0xF0 == 0xE0:
		count, cp = 2, uint32(c&0x0F)
	case c&0xF8 == 0xF0:
		count, cp = 3, uint32(c&0x07)
	case c&0xFC == 0xF8:
		count, cp = 4, uint32(c&0x03)
	case c&0xFE == 0xFC:
		count, cp = 5, uint32(c&0x01)
	default:
		return 0, 0, false
	}
	if pos+count >= len(s)+0 && pos+count > len(s)-1 {
		// not enough bytes
		if pos+count >= len(s) {
			return 0, 0, false
		}
	}
	for i := 1; i <= count; i++ {
		b := s[pos+i]
		if b&0xC0 != 0x80 {
			return 0, 0, false
		}
		cp = cp<<6 | uint32(b&0x3F)
	}
	// reject overlong encodings
	var min uint32 = 0
	switch count {
	case 1:
		min = 0x80
	case 2:
		min = 0x800
	case 3:
		min = 0x10000
	case 4:
		min = 0x200000
	case 5:
		min = 0x4000000
	}
	if cp < min {
		return 0, 0, false
	}
	if !lax {
		if count >= 3 && count <= 5 && cp > 0x10FFFF {
			return 0, 0, false
		}
		if cp >= 0xD800 && cp <= 0xDFFF {
			return 0, 0, false
		}
	}
	return cp, count + 1, true
}

func (st *State) openUTF8() {
	t := NewTable()
	reg := func(name string, fn func(*State, []Value) []Value) {
		t.RawSet(name, &GoFunction{Name: name, Fn: fn})
	}
	reg("char", func(st *State, args []Value) []Value {
		var b []byte
		for i, v := range args {
			n, ok := numberToInteger(v)
			if !ok || n < 0 || n > 0x7FFFFFFF {
				st.rtError("bad argument #%d to 'char' (value out of range)", i+1)
			}
			b = append(b, utf8Encode(uint32(n))...)
		}
		return []Value{string(b)}
	})
	posArgs := func(st *State, args []Value) (string, int, int) {
		s := strArg(st, args, 0)
		i := int64(1)
		if v := argN(args, 1); v != nil {
			n, ok := numberToInteger(v)
			if !ok {
				st.rtError("bad argument #2 to 'utf8' (number has no integer representation)")
			}
			i = n
		}
		j := int64(len(s))
		if v := argN(args, 2); v != nil {
			n, ok := numberToInteger(v)
			if !ok {
				st.rtError("bad argument #3 to 'utf8' (number has no integer representation)")
			}
			j = n
		}
		if i < 0 {
			i = int64(len(s)) + i + 1
		}
		if j < 0 {
			j = int64(len(s)) + j + 1
		}
		if i < 1 || i > int64(len(s))+1 || j < 0 || j > int64(len(s)) {
			st.rtError("bad argument to 'utf8' (out of bounds)")
		}
		return s, int(i - 1), int(j)
	}
	reg("len", func(st *State, args []Value) []Value {
		s, i, j := posArgs(st, args)
		lax := truthy(argN(args, 3))
		count := int64(0)
		for p := i; p < j; {
			_, size, ok := utf8Decode([]byte(s), p, lax)
			if !ok {
				return []Value{nil, int64(p + 1)}
			}
			p += size
			count++
		}
		return []Value{count}
	})
	reg("codes", func(st *State, args []Value) []Value {
		s := strArg(st, args, 0)
		lax := truthy(argN(args, 1))
		pos := 0
		iter := &GoFunction{Name: "codes_iter", Fn: func(st *State, _ []Value) []Value {
			if pos >= len(s) {
				return []Value{nil}
			}
			cp, size, ok := utf8Decode([]byte(s), pos, lax)
			if !ok {
				st.rtError("invalid UTF-8 code")
			}
			p := pos + 1
			pos += size
			return []Value{int64(p), int64(cp)}
		}}
		return []Value{iter, s, int64(0)}
	})
	reg("codepoint", func(st *State, args []Value) []Value {
		s := strArg(st, args, 0)
		i := intArgStrict(st, args, 1, 1)
		if i < 0 {
			i = int64(len(s)) + i + 1
		}
		j := i
		if v := argN(args, 2); v != nil {
			j = intArgStrict(st, args, 2, i)
			if j < 0 {
				j = int64(len(s)) + j + 1
			}
		}
		lax := truthy(argN(args, 3))
		if i < 1 || i > int64(len(s))+1 || j < 0 || j > int64(len(s)) {
			st.rtError("bad argument to 'codepoint' (out of bounds)")
		}
		var out []Value
		for p := i - 1; p < j; {
			cp, size, ok := utf8Decode([]byte(s), int(p), lax)
			if !ok {
				st.rtError("invalid UTF-8 code")
			}
			out = append(out, int64(cp))
			p += int64(size)
		}
		return out
	})
	reg("offset", func(st *State, args []Value) []Value {
		s := strArg(st, args, 0)
		n, ok := numberToInteger(argN(args, 1))
		if !ok {
			st.rtError("bad argument #2 to 'offset' (number has no integer representation)")
		}
		posi := int64(1)
		if n < 0 {
			posi = int64(len(s)) + 1
		}
		if v := argN(args, 2); v != nil {
			posi = intArgStrict(st, args, 2, posi)
		}
		if posi < 0 {
			posi = int64(len(s)) + posi + 1
		}
		if posi < 1 || posi > int64(len(s))+1 {
			st.rtError("bad argument #3 to 'offset' (position out of bounds)")
		}
		pos := posi - 1
		isCont := func(p int64) bool {
			return p >= 0 && p < int64(len(s)) && s[p]&0xC0 == 0x80
		}
		if n == 0 {
			for pos > 0 && isCont(pos) {
				pos--
			}
		} else {
			if isCont(pos) {
				st.rtError("bad argument #3 to 'offset' (initial position is a continuation byte)")
			}
			if n < 0 {
				for n < 0 && pos > 0 {
					pos--
					for pos > 0 && isCont(pos) {
						pos--
					}
					n++
				}
			} else {
				n--
				for n > 0 && pos < int64(len(s)) {
					pos++
					for isCont(pos) {
						pos++
					}
					n--
				}
			}
		}
		if n != 0 {
			return []Value{nil}
		}
		if pos >= int64(len(s)) {
			return []Value{pos + 1, pos + 1}
		}
		startPos := pos + 1
		if s[pos]&0x80 != 0 {
			if isCont(pos) {
				st.rtError("bad argument #3 to 'offset' (initial position is a continuation byte)")
			}
			for isCont(pos + 1) {
				pos++
			}
		}
		return []Value{startPos, pos + 1}
	})
	t.RawSet("charpattern", "[\x00-\x7F\xC2-\xFD][\x80-\xBF]*")
	st.globals.RawSet("utf8", t)
}
