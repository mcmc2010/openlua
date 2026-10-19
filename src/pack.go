package main

import (
	"encoding/binary"
	"math"
)

type packConfig struct {
	big      bool
	maxAlign int
}

func nativeBig() bool {
	var tmp [2]byte
	binary.NativeEndian.PutUint16(tmp[:], 1)
	return tmp[0] == 0
}

func packSize(opt byte, size int) int {
	switch opt {
	case 'b', 'B':
		return 1
	case 'h', 'H':
		return 2
	case 'l', 'L', 'j', 'J', 'T', 'n', 'd':
		return 8
	case 'i', 'I':
		if size > 0 {
			return size
		}
		return 4
	case 'f':
		return 4
	}
	return 0
}

func (st *State) packParseFormat(f string, pos int, cfg *packConfig) (opt byte, size int, next int, ok bool) {
	for pos < len(f) {
		c := f[pos]
		if c == ' ' {
			pos++
			continue
		}
		switch c {
		case '<':
			cfg.big = false
			pos++
			continue
		case '>':
			cfg.big = true
			pos++
			continue
		case '=':
			cfg.big = nativeBig()
			pos++
			continue
		case '!':
			pos++
			n := 0
			has := false
			for pos < len(f) && f[pos] >= '0' && f[pos] <= '9' {
				n = n*10 + int(f[pos]-'0')
				has = true
				pos++
			}
			if !has {
				n = 8
			}
			if n < 1 || n > 16 {
				st.rtError("integral size (%d) out of limits [1,16]", n)
			}
			cfg.maxAlign = n
			continue
		}
		switch c {
		case 'b', 'B', 'h', 'H', 'l', 'L', 'j', 'J', 'T', 'i', 'I', 'f', 'd', 'n', 'c', 's', 'z', 'x', 'X':
		default:
			st.rtError("invalid format option '%c'", c)
		}
		opt = c
		pos++
		size = 0
		if c == 'i' || c == 'I' || c == 's' || c == 'c' {
			has := false
			var acc int64
			for pos < len(f) && f[pos] >= '0' && f[pos] <= '9' {
				d := int64(f[pos] - '0')
				if acc > (math.MaxInt64-d)/10 {
					st.rtError("invalid format")
				}
				acc = acc*10 + d
				has = true
				pos++
			}
			size = int(acc)
			if c == 'i' || c == 'I' || c == 's' {
				if !has {
					size = 4
					if c == 's' {
						size = 8
					}
				}
				if size < 1 || size > 16 {
					st.rtError("integral size (%d) out of limits [1,16]", size)
				}
			}
			if c == 'c' && !has {
				st.rtError("missing size for format option 'c'")
			}
		}
		return opt, size, pos, true
	}
	return 0, 0, pos, false
}

func alignOf(st *State, cfg *packConfig, size int) int {
	align := size
	if align > cfg.maxAlign {
		align = cfg.maxAlign
	}
	if align > 1 && align&(align-1) != 0 {
		st.rtError("format asks for alignment not power of 2")
	}
	return align
}

func padFor(st *State, buf *[]byte, cfg *packConfig, size int) {
	if cfg.maxAlign <= 1 || size <= 1 {
		return
	}
	align := alignOf(st, cfg, size)
	for len(*buf)%align != 0 {
		*buf = append(*buf, 0)
	}
}

func strPack(st *State, args []Value) []Value {
	f := strArg(st, args, 0)
	cfg := packConfig{big: nativeBig(), maxAlign: 1}
	var buf []byte
	var totalsize int64
	argi := 1
	for pos := 0; pos < len(f); {
		opt, size, next, ok := st.packParseFormat(f, pos, &cfg)
		if !ok {
			break
		}
		pos = next
		if opt == 'X' {
			if pos >= len(f) || f[pos] == ' ' {
				st.rtError("invalid next option for option 'X'")
			}
			nopt, ss, nnext, ok := st.packParseFormat(f, pos, &cfg)
			eff := packSize(nopt, ss)
			if !ok || nopt == 'c' || nopt == 'z' || eff == 0 {
				st.rtError("invalid next option for option 'X'")
			}
			pos = nnext
			padFor(st, &buf, &cfg, eff)
			continue
		}
		sz := packSize(opt, size)
		padFor(st, &buf, &cfg, sz)
		itemSize := int64(sz)
		if opt == 'x' {
			itemSize = 1
		} else if opt == 'c' {
			itemSize = int64(size)
		} else if opt == 'z' {
			itemSize = 1
		} else if opt == 's' {
			itemSize = int64(size)
		}
		if totalsize > math.MaxInt64-itemSize {
			st.rtError("result too long")
		}
		totalsize += itemSize
		switch opt {
		case 'x':
			buf = append(buf, 0)
			continue
		case 'c':
			s := strArg(st, args, argi)
			argi++
			if len(s) > size {
				st.rtError("string longer than given size")
			}
			buf = append(buf, []byte(s)...)
			for i := len(s); i < size; i++ {
				buf = append(buf, 0)
			}
			continue
		case 'z':
			s := strArg(st, args, argi)
			argi++
			if idx := indexByteStr(s, 0); idx >= 0 {
				st.rtError("string contains zeros")
			}
			buf = append(buf, []byte(s)...)
			buf = append(buf, 0)
			continue
		case 's':
			s := strArg(st, args, argi)
			argi++
			if size < 8 && uint64(len(s)) >= (uint64(1)<<(uint(size)*8)) {
				st.rtError("string length does not fit in given size")
			}
			appendUintFill(&buf, uint64(len(s)), size, cfg.big, 0)
			buf = append(buf, []byte(s)...)
			continue
		case 'f':
			fl, _ := numberToFloat(argN(args, argi))
			argi++
			bits := math.Float32bits(float32(fl))
			var tmp [4]byte
			if cfg.big {
				binary.BigEndian.PutUint32(tmp[:], bits)
			} else {
				binary.LittleEndian.PutUint32(tmp[:], bits)
			}
			buf = append(buf, tmp[:]...)
			continue
		case 'd', 'n':
			fl, _ := numberToFloat(argN(args, argi))
			argi++
			bits := math.Float64bits(fl)
			var tmp [8]byte
			if cfg.big {
				binary.BigEndian.PutUint64(tmp[:], bits)
			} else {
				binary.LittleEndian.PutUint64(tmp[:], bits)
			}
			buf = append(buf, tmp[:]...)
			continue
		}
		// integers
		iv, ok := numberToInteger(argN(args, argi))
		if !ok {
			st.rtError("bad argument #%d to 'pack' (number has no integer representation)", argi+1)
		}
		argi++
		unsigned := opt == 'B' || opt == 'H' || opt == 'L' || opt == 'J' || opt == 'T' || opt == 'I'
		if sz < 8 {
			bits := uint(sz * 8)
			if unsigned && (iv < 0 || uint64(iv) >= (uint64(1)<<(uint(sz)*8))) {
				st.rtError("unsigned overflow")
			}
			if !unsigned {
				min := -int64(1) << (bits - 1)
				max := int64(1)<<(bits-1) - 1
				if iv < min || iv > max {
					st.rtError("integer overflow")
				}
			}
		}
		fill := byte(0)
		if !unsigned && iv < 0 {
			fill = 0xff
		}
		appendUintFill(&buf, uint64(iv), sz, cfg.big, fill)
	}
	return []Value{string(buf)}
}

func appendUint(buf *[]byte, v uint64, size int, big bool) {
	appendUintFill(buf, v, size, big, 0)
}

func appendUintFill(buf *[]byte, v uint64, size int, big bool, fill byte) {
	tmp := make([]byte, size)
	if size <= 8 {
		if big {
			for i := size - 1; i >= 0; i-- {
				tmp[i] = byte(v)
				v >>= 8
			}
		} else {
			for i := 0; i < size; i++ {
				tmp[i] = byte(v)
				v >>= 8
			}
		}
	} else if big {
		for i := 0; i < size-8; i++ {
			tmp[i] = fill
		}
		for i := size - 1; i >= size-8; i-- {
			tmp[i] = byte(v)
			v >>= 8
		}
	} else {
		for i := 0; i < 8; i++ {
			tmp[i] = byte(v)
			v >>= 8
		}
		for i := 8; i < size; i++ {
			tmp[i] = fill
		}
	}
	*buf = append(*buf, tmp...)
}

func indexByteStr(s string, b byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			return i
		}
	}
	return -1
}

func strUnpack(st *State, args []Value) []Value {
	f := strArg(st, args, 0)
	s := strArg(st, args, 1)
	start := int64(1)
	if v := argN(args, 2); v != nil {
		start, _ = numberToInteger(v)
	}
	if start < 0 {
		start = int64(len(s)) + start + 1
	}
	pos := int(start - 1)
	if pos < 0 || pos > len(s) {
		st.rtError("initial position out of string")
	}
	cfg := packConfig{big: nativeBig(), maxAlign: 1}
	var out []Value
	for fp := 0; fp < len(f); {
		opt, size, next, ok := st.packParseFormat(f, fp, &cfg)
		if !ok {
			break
		}
		fp = next
		if opt == 'X' {
			if fp >= len(f) || f[fp] == ' ' {
				st.rtError("invalid next option for option 'X'")
			}
			nopt, ss, nnext, ok := st.packParseFormat(f, fp, &cfg)
			eff := packSize(nopt, ss)
			if !ok || nopt == 'c' || nopt == 'z' || eff == 0 {
				st.rtError("invalid next option for option 'X'")
			}
			fp = nnext
			pos = alignPos(st, pos, eff, cfg)
			continue
		}
		sz := packSize(opt, size)
		pos = alignPos(st, pos, sz, cfg)
		switch opt {
		case 'x':
			pos++
			continue
		case 'c':
			if pos+size > len(s) {
				st.rtError("data string too short")
			}
			out = append(out, s[pos:pos+size])
			pos += size
			continue
		case 'z':
			end := indexByteStr(s[pos:], 0)
			if end < 0 {
				st.rtError("unfinished string for format 'z'")
			}
			out = append(out, s[pos:pos+end])
			pos += end + 1
			continue
		case 's':
			n := int(readUint([]byte(s), pos, size, cfg.big))
			pos += size
			if pos+n > len(s) {
				st.rtError("data string too short")
			}
			out = append(out, s[pos:pos+n])
			pos += n
			continue
		case 'f':
			if pos+4 > len(s) {
				st.rtError("data string too short")
			}
			var bits uint32
			if cfg.big {
				bits = binary.BigEndian.Uint32([]byte(s[pos:]))
			} else {
				bits = binary.LittleEndian.Uint32([]byte(s[pos:]))
			}
			out = append(out, float64(math.Float32frombits(bits)))
			pos += 4
			continue
		case 'd', 'n':
			if pos+8 > len(s) {
				st.rtError("data string too short")
			}
			var bits uint64
			if cfg.big {
				bits = binary.BigEndian.Uint64([]byte(s[pos:]))
			} else {
				bits = binary.LittleEndian.Uint64([]byte(s[pos:]))
			}
			out = append(out, math.Float64frombits(bits))
			pos += 8
			continue
		}
		if pos+sz > len(s) {
			st.rtError("data string too short")
		}
		unsigned := opt == 'B' || opt == 'H' || opt == 'L' || opt == 'J' || opt == 'T' || opt == 'I'
		if sz > 8 && !fitsLuaInteger([]byte(s), pos, sz, cfg.big, unsigned) {
			st.rtError("%d-byte integer does not fit into Lua Integer", sz)
		}
		u := readUint([]byte(s), pos, sz, cfg.big)
		pos += sz
		if unsigned {
			out = append(out, int64(u))
		} else {
			var v int64
			if sz < 8 && u&(1<<(uint(sz)*8-1)) != 0 {
				v = int64(u | (^uint64(0) << (uint(sz) * 8)))
			} else {
				v = int64(u)
			}
			out = append(out, v)
		}
	}
	return append(out, int64(pos+1))
}

func fitsLuaInteger(s []byte, pos, size int, big bool, unsigned bool) bool {
	extra := size - 8
	var hi []byte
	if big {
		hi = s[pos : pos+extra]
	} else {
		hi = s[pos+8 : pos+size]
	}
	allZero, allFF := true, true
	for _, b := range hi {
		if b != 0 {
			allZero = false
		}
		if b != 0xff {
			allFF = false
		}
	}
	low := readUint(s, pos, 8, big)
	if unsigned {
		return allZero
	}
	if allZero {
		return low <= 1<<63-1
	}
	if allFF {
		return low >= 1<<63
	}
	return false
}

func readUint(s []byte, pos, size int, big bool) uint64 {
	var v uint64
	if big {
		for i := 0; i < size; i++ {
			v = v<<8 | uint64(s[pos+i])
		}
	} else {
		for i := size - 1; i >= 0; i-- {
			v = v<<8 | uint64(s[pos+i])
		}
	}
	return v
}

func alignPos(st *State, pos, size int, cfg packConfig) int {
	if cfg.maxAlign <= 1 || size <= 1 {
		return pos
	}
	align := alignOf(st, &cfg, size)
	for pos%align != 0 {
		pos++
	}
	return pos
}

func strPacksize(st *State, args []Value) []Value {
	f := strArg(st, args, 0)
	cfg := packConfig{big: nativeBig(), maxAlign: 1}
	size := 0
	for pos := 0; pos < len(f); {
		opt, osize, next, ok := st.packParseFormat(f, pos, &cfg)
		if !ok {
			break
		}
		pos = next
		if opt == 'X' {
			if pos >= len(f) || f[pos] == ' ' {
				st.rtError("invalid next option for option 'X'")
			}
			nopt, ss, nnext, ok := st.packParseFormat(f, pos, &cfg)
			eff := packSize(nopt, ss)
			if !ok || nopt == 'c' || nopt == 'z' || eff == 0 {
				st.rtError("invalid next option for option 'X'")
			}
			pos = nnext
			size = alignPos(st, size, eff, cfg)
			continue
		}
		sz := packSize(opt, osize)
		size = alignPos(st, size, sz, cfg)
		var add int64
		switch opt {
		case 'x':
			add = 1
		case 'c':
			add = int64(osize)
		case 'z', 's':
			st.rtError("variable-length format")
		default:
			add = int64(sz)
		}
		if int64(size) > math.MaxInt64-add {
			st.rtError("format result too large")
		}
		size += int(add)
	}
	return []Value{int64(size)}
}
