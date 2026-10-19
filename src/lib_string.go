package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"unsafe"
)

func strArg(st *State, args []Value, i int) string {
	v := argN(args, i)
	s, ok := v.(string)
	if !ok {
		if i == 0 && st.inMethod > 0 {
			st.rtError("calling '?' on bad self (string expected, got %s)", typeName(v))
		}
		n := i + 1
		if st.inMethod > 0 && i > 0 {
			n = i
		}
		st.rtError("bad argument #%d (string expected, got %s)", n, typeName(v))
	}
	return s
}

func (st *State) openString() {
	t := NewTable()
	reg := func(name string, fn func(*State, []Value) []Value) {
		t.RawSet(name, &GoFunction{Name: name, Fn: fn})
	}
	reg("len", func(st *State, args []Value) []Value { return []Value{int64(len(strArg(st, args, 0)))} })
	reg("sub", func(st *State, args []Value) []Value {
		s := strArg(st, args, 0)
		i := intArgStrict(st, args, 1, 1)
		j := intArgStrict(st, args, 2, -1)
		n := int64(len(s))
		if i < 0 {
			i = n + i + 1
		}
		if i < 1 {
			i = 1
		}
		if j < 0 {
			j = n + j + 1
		}
		if j > n {
			j = n
		}
		if i > j {
			return []Value{""}
		}
		return []Value{s[i-1 : j]}
	})
	reg("upper", func(st *State, args []Value) []Value {
		return []Value{strings.ToUpper(strArg(st, args, 0))}
	})
	reg("lower", func(st *State, args []Value) []Value {
		return []Value{strings.ToLower(strArg(st, args, 0))}
	})
	reg("rep", func(st *State, args []Value) []Value {
		s := strArg(st, args, 0)
		n, ok := numberToInteger(argN(args, 1))
		if !ok {
			st.rtError("bad argument #2 to 'rep' (number has no integer representation)")
		}
		if n > 0 && int64(len(s)) > 0 && n > (int64(1)<<40)/int64(len(s)) {
			st.rtError("resulting string too large")
		}
		if n > 0 && int64(len(s)) == 0 && n > (int64(1)<<40) {
			st.rtError("resulting string too large")
		}
		sep := ""
		if v := argN(args, 2); v != nil {
			sep = strArg(st, args, 2)
		}
		if n <= 0 {
			return []Value{""}
		}
		var b strings.Builder
		for i := int64(0); i < n; i++ {
			if i > 0 {
				b.WriteString(sep)
			}
			b.WriteString(s)
		}
		return []Value{b.String()}
	})
	reg("reverse", func(st *State, args []Value) []Value {
		s := []byte(strArg(st, args, 0))
		for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
			s[i], s[j] = s[j], s[i]
		}
		return []Value{string(s)}
	})
	reg("byte", func(st *State, args []Value) []Value {
		s := strArg(st, args, 0)
		i := intArgStrict(st, args, 1, 1)
		j := intArgStrict(st, args, 2, i)
		n := int64(len(s))
		if i < 0 {
			i = n + i + 1
		}
		if j < 0 {
			j = n + j + 1
		}
		if i < 1 {
			i = 1
		}
		if j > n {
			j = n
		}
		var out []Value
		for k := i; k <= j; k++ {
			out = append(out, int64(s[k-1]))
		}
		return out
	})
	reg("char", func(st *State, args []Value) []Value {
		var b []byte
		for i := range args {
			n, ok := numberToInteger(args[i])
			if !ok || n < 0 || n > 255 {
				st.rtError("bad argument #%d to 'char' (value out of range)", i+1)
			}
			b = append(b, byte(n))
		}
		return []Value{string(b)}
	})
	reg("format", strFormat)
	reg("find", strFind)
	reg("match", strMatch)
	reg("gmatch", strGmatch)
	reg("gsub", strGsub)
	reg("pack", strPack)
	reg("unpack", strUnpack)
	reg("packsize", strPacksize)
	reg("dump", strDump)

	st.globals.RawSet("string", t)
	st.stringMeta = NewTable()
	st.stringMeta.RawSet("__index", t)
}

func padFormat(s, flags string, width int, isChar bool) string {
	if len(s) >= width {
		return s
	}
	pad := width - len(s)
	zero := strings.Contains(flags, "0") && !strings.Contains(flags, "-") && !isChar
	if zero && len(s) > 0 && (s[0] == '-' || s[0] == '+') {
		return s[:1] + strings.Repeat("0", pad) + s[1:]
	}
	fill := " "
	if zero {
		fill = "0"
	}
	if strings.Contains(flags, "-") {
		return s + strings.Repeat(" ", pad)
	}
	return strings.Repeat(fill, pad) + s
}

func quoteLua(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '"':
			b.WriteString("\\\"")
		case '\\':
			b.WriteString("\\\\")
		case '\n':
			b.WriteString("\\\n")
		default:
			if c < 32 || c == 127 {
				if i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '9' {
					fmt.Fprintf(&b, "\\%03d", c)
				} else {
					fmt.Fprintf(&b, "\\%d", c)
				}
			} else {
				b.WriteByte(c)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func strFormat(st *State, args []Value) []Value {
	f := strArg(st, args, 0)
	argi := 1
	var b strings.Builder
	for i := 0; i < len(f); i++ {
		c := f[i]
		if c != '%' {
			b.WriteByte(c)
			continue
		}
		startIdx := i
		i++
		if i < len(f) && f[i] == '%' {
			b.WriteByte('%')
			continue
		}
		var flags string
		for i < len(f) && strings.ContainsRune("-+ #0", rune(f[i])) {
			flags += string(f[i])
			i++
		}
		width := 0
		for i < len(f) && f[i] >= '0' && f[i] <= '9' {
			width = width*10 + int(f[i]-'0')
			i++
		}
		prec := -1
		if i < len(f) && f[i] == '.' {
			i++
			prec = 0
			for i < len(f) && f[i] >= '0' && f[i] <= '9' {
				prec = prec*10 + int(f[i]-'0')
				i++
			}
		}
		if i >= len(f) {
			st.rtError("invalid conversion '%%' to 'format'")
		}
		conv := f[i]
		form := f[startIdx : i+1]
		if argi >= len(args) {
			st.rtError("bad argument #%d to 'format' (no value)", argi+1)
		}
		var allowed string
		precOK := true
		switch conv {
		case 'c', 'p':
			allowed, precOK = "-", false
		case 'd', 'i':
			allowed = "-+0 "
		case 'u':
			allowed = "-0"
		case 'o', 'x', 'X':
			allowed = "-#0"
		case 'a', 'A', 'e', 'E', 'f', 'g', 'G':
			allowed = "-+#0 "
		case 's':
			allowed = "-"
		case 'q':
			allowed = ""
			precOK = false
		default:
			st.rtError("invalid conversion '%%%c' to 'format'", conv)
		}
		if len(form) >= 22 {
			st.rtError("invalid format (too long)")
		}
		checkFormatSpec(form, allowed, precOK)
		switch conv {
		case 'd', 'i', 'u', 'o', 'x', 'X', 'c':
			v := argN(args, argi)
			argi++
			var iv int64
			switch n := v.(type) {
			case int64:
				iv = n
			case float64:
				x, ok := floatToIntExact(n)
				if !ok {
					st.rtError("bad argument #%d to 'format' (number has no integer representation)", argi)
				}
				iv = x
			default:
				st.rtError("bad argument #%d to 'format' (number expected, got %s)", argi, typeName(v))
			}
			if conv == 'c' {
				b.WriteString(padFormat(string([]byte{byte(iv)}), flags, width, true))
				continue
			}
			base := 10
			upper := false
			unsigned := false
			switch conv {
			case 'u':
				unsigned = true
			case 'o':
				base = 8
				unsigned = true
			case 'x':
				base = 16
				unsigned = true
			case 'X':
				base = 16
				upper = true
				unsigned = true
			}
			b.WriteString(formatLuaInt(iv, base, upper, unsigned, flags, width, prec))
		case 'a', 'A':
			v := argN(args, argi)
			argi++
			fv, ok := mathToFloat(v)
			if !ok {
				st.rtError("bad argument #%d to 'format' (number expected, got %s)", argi, typeName(v))
			}
			hs := formatHexFloat(fv, prec, conv == 'A')
			if fv >= 0 {
				if strings.Contains(flags, "+") {
					hs = "+" + hs
				} else if strings.Contains(flags, " ") {
					hs = " " + hs
				}
			}
			b.WriteString(padFormat(hs, flags, width, false))
		case 'f', 'e', 'E', 'g', 'G':
			v := argN(args, argi)
			argi++
			fv, ok := numberToFloat(v)
			if !ok {
				st.rtError("bad argument #%d to 'format' (number expected, got %s)", argi, typeName(v))
			}
			p := prec
			if p < 0 {
				p = 6
			}
			spec := "%"
			if strings.Contains(flags, "-") {
				spec += "-"
			}
			if strings.Contains(flags, "+") {
				spec += "+"
			}
			if strings.Contains(flags, " ") {
				spec += " "
			}
			if strings.Contains(flags, "#") {
				spec += "#"
			}
			if strings.Contains(flags, "0") {
				spec += "0"
			}
			spec += strconv.Itoa(width)
			spec += "." + strconv.Itoa(p) + string(conv)
			b.WriteString(fmt.Sprintf(spec, fv))
		case 's':
			s := st.tostring(argN(args, argi))
			argi++
			if flags != "" || width > 0 || prec >= 0 {
				if strings.IndexByte(s, 0) >= 0 {
					st.rtError("bad argument #%d to 'format' (string contains zeros)", argi)
				}
			}
			if prec >= 0 && len(s) > prec {
				s = s[:prec]
			}
			b.WriteString(padFormat(s, flags, width, false))
		case 'p':
			v := argN(args, argi)
			argi++
			var ptr uintptr
			switch x := v.(type) {
			case *Table:
				ptr = reflect.ValueOf(x).Pointer()
			case *Closure:
				ptr = reflect.ValueOf(x).Pointer()
			case *GoFunction:
				ptr = reflect.ValueOf(x).Pointer()
			case *Userdata:
				ptr = reflect.ValueOf(x).Pointer()
			case *Coroutine:
				ptr = reflect.ValueOf(x).Pointer()
			case string:
				if len(x) <= 40 { // short strings are interned in Lua
					p, ok := st.shortPtrs[x]
					if !ok {
						st.nextPtr += 0x20
						p = st.nextPtr
						st.shortPtrs[x] = p
					}
					ptr = p
				} else {
					ptr = uintptr(unsafe.Pointer(unsafe.StringData(x)))
				}
			}
			s := "(null)"
			if ptr != 0 {
				s = fmt.Sprintf("0x%x", ptr)
			}
			b.WriteString(padFormat(s, flags, width, false))
		case 'q':
			if flags != "" || width > 0 || prec >= 0 {
				st.rtError("specifier '%%q' cannot have modifiers")
			}
			v := argN(args, argi)
			argi++
			switch x := v.(type) {
			case string:
				b.WriteString(quoteLua(x))
			case int64:
				if x == math.MinInt64 {
					fmt.Fprintf(&b, "0x%x", uint64(x))
				} else {
					b.WriteString(strconv.FormatInt(x, 10))
				}
			case float64:
				b.WriteString(quoteFloat(x))
			case nil:
				b.WriteString("nil")
			case bool:
				if x {
					b.WriteString("true")
				} else {
					b.WriteString("false")
				}
			default:
				st.rtError("bad argument #%d to 'format' (value has no literal form)", argi)
			}
		default:
			st.rtError("invalid conversion '%%%c' to 'format'", conv)
		}
	}
	return []Value{b.String()}
}

var luaChunkHeader = []byte{
	0x1b, 'L', 'u', 'a', 0x55, 0x00,
	0x19, 0x93, '\r', '\n', 0x1a, '\n',
	0x04, 0x88, 0xa9, 0xff, 0xff,
	0x04, 0x78, 0x56, 0x34, 0x12,
	0x08, 0x88, 0xa9, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
	0x08, 0x00, 0x00, 0x00, 0x00, 0x00, 0x28, 0x77, 0xc0,
}

func strDump(st *State, args []Value) []Value {
	cl, ok := argN(args, 0).(*Closure)
	if !ok {
		st.rtError("bad argument #1 to 'dump' (function expected, got %s)", typeName(argN(args, 0)))
	}
	strip := truthy(argN(args, 1))
	if st.dumps == nil {
		st.dumps = make(map[uint64]dumpEntry)
	}
	st.dumpSeq++
	id := uint64(st.dumpSeq)
	st.dumps[id] = dumpEntry{proto: cl.Proto, strip: strip}

	var consts []string
	seen := map[string]bool{}
	collectProtoStrings(cl.Proto, seen, &consts)

	var buf bytes.Buffer
	buf.Write(luaChunkHeader)
	buf.WriteString("OLua")
	var tmp [8]byte
	binary.LittleEndian.PutUint64(tmp[:], id)
	buf.Write(tmp[:])
	if strip {
		buf.WriteByte(1)
	} else {
		buf.WriteByte(0)
	}
	buf.Write(make([]byte, 8)) // total length, patched below
	src := cl.Proto.Chunk
	if src == "" {
		src = cl.Proto.Source
	}
	if strip {
		src = ""
	}
	binary.LittleEndian.PutUint32(tmp[:4], uint32(len(src)))
	buf.Write(tmp[:4])
	buf.WriteString(src)
	binary.LittleEndian.PutUint32(tmp[:4], uint32(len(consts)))
	buf.Write(tmp[:4])
	for _, c := range consts {
		binary.LittleEndian.PutUint32(tmp[:4], uint32(len(c)))
		buf.Write(tmp[:4])
		buf.WriteString(c)
	}
	out := buf.Bytes()
	binary.LittleEndian.PutUint64(out[53:61], uint64(len(out)))
	return []Value{string(out)}
}

func collectProtoStrings(p *FuncProto, seen map[string]bool, out *[]string) {
	if p == nil {
		return
	}
	var addExpr func(e Expr)
	var addBlock func(b *Block)
	addExpr = func(e Expr) {
		switch x := e.(type) {
		case nil:
		case *LitExpr:
			if v, ok := x.Val.(string); ok && !seen[v] {
				seen[v] = true
				*out = append(*out, v)
			}
		case *IndexExpr:
			addExpr(x.Obj)
			addExpr(x.Key)
		case *CallExpr:
			addExpr(x.Fn)
			for _, a := range x.Args {
				addExpr(a)
			}
		case *MethodCallExpr:
			addExpr(x.Obj)
			for _, a := range x.Args {
				addExpr(a)
			}
		case *BinExpr:
			addExpr(x.X)
			addExpr(x.Y)
		case *UnExpr:
			addExpr(x.X)
		case *ParenExpr:
			addExpr(x.X)
		case *TableExpr:
			for _, f := range x.Fields {
				addExpr(f.Key)
				addExpr(f.Value)
			}
		case *FuncExpr:
			collectProtoStrings(x.Proto, seen, out)
		}
	}
	addBlock = func(b *Block) {
		if b == nil {
			return
		}
		for _, st := range b.Stmts {
			switch x := st.(type) {
			case *LocalStmt:
				for _, e := range x.Exprs {
					addExpr(e)
				}
			case *LocalFuncStmt:
				addExpr(x.Func)
			case *AssignStmt:
				for _, e := range x.Lhs {
					addExpr(e)
				}
				for _, e := range x.Rhs {
					addExpr(e)
				}
			case *CallStmt:
				addExpr(x.Call)
			case *DoStmt:
				addBlock(x.Body)
			case *WhileStmt:
				addExpr(x.Cond)
				addBlock(x.Body)
			case *RepeatStmt:
				addBlock(x.Body)
				addExpr(x.Cond)
			case *IfStmt:
				for _, br := range x.Branches {
					addExpr(br.Cond)
					addBlock(br.Body)
				}
				addBlock(x.Else)
			case *NumForStmt:
				addExpr(x.Start)
				addExpr(x.Limit)
				addExpr(x.Step)
				addBlock(x.Body)
			case *GenForStmt:
				for _, e := range x.Exprs {
					addExpr(e)
				}
				addBlock(x.Body)
			case *FuncStmt:
				addExpr(x.Func)
			case *ReturnStmt:
				for _, e := range x.Exprs {
					addExpr(e)
				}
			}
		}
	}
	addBlock(p.Body)
}

func quoteFloat(f float64) string {
	if math.IsInf(f, 1) {
		return "1e9999"
	}
	if math.IsInf(f, -1) {
		return "-1e9999"
	}
	if math.IsNaN(f) {
		return "(0/0)"
	}
	return strconv.FormatFloat(f, 'x', -1, 64)
}

func formatHexFloat(f float64, prec int, upper bool) string {
	var s string
	switch {
	case math.IsInf(f, 1):
		s = "inf"
	case math.IsInf(f, -1):
		s = "-inf"
	case math.IsNaN(f):
		s = "nan"
	default:
		s = strconv.FormatFloat(f, 'x', prec, 64)
		if i := strings.IndexByte(s, 'p'); i >= 0 {
			mant, exp := s[:i], s[i+1:]
			sign := ""
			if len(exp) > 0 && (exp[0] == '+' || exp[0] == '-') {
				sign, exp = string(exp[0]), exp[1:]
			}
			exp = strings.TrimLeft(exp, "0")
			if exp == "" {
				exp = "0"
			}
			s = mant + "p" + sign + exp
		}
	}
	if upper {
		s = strings.ToUpper(s)
	}
	return s
}

func formatLuaInt(iv int64, base int, upper, unsigned bool, flags string, width, prec int) string {
	neg := false
	var u uint64
	if unsigned {
		u = uint64(iv)
	} else if iv < 0 {
		neg = true
		u = uint64(-iv)
	} else {
		u = uint64(iv)
	}
	digits := strconv.FormatUint(u, base)
	if upper {
		digits = strings.ToUpper(digits)
	}
	if prec == 0 && u == 0 {
		digits = ""
	}
	if prec > len(digits) {
		digits = strings.Repeat("0", prec-len(digits)) + digits
	}
	prefix := ""
	switch {
	case neg:
		prefix = "-"
	case strings.Contains(flags, "+"):
		prefix = "+"
	case strings.Contains(flags, " "):
		prefix = " "
	}
	if strings.Contains(flags, "#") {
		if base == 8 && (digits == "" || digits[0] != '0') {
			prefix += "0"
		}
		if base == 16 && u != 0 {
			if upper {
				prefix += "0X"
			} else {
				prefix += "0x"
			}
		}
	}
	s := prefix + digits
	pad := width - len(s)
	if pad <= 0 {
		return s
	}
	if strings.Contains(flags, "-") {
		return s + strings.Repeat(" ", pad)
	}
	if strings.Contains(flags, "0") && prec < 0 {
		return prefix + strings.Repeat("0", pad) + digits
	}
	return strings.Repeat(" ", pad) + s
}

func checkFormatSpec(form, allowed string, precOK bool) {
	spec := form[1 : len(form)-1]
	i := 0
	for i < len(spec) && strings.IndexByte(allowed, spec[i]) >= 0 {
		i++
	}
	if i < len(spec) && spec[i] != '0' {
		for n := 0; n < 2 && i < len(spec) && spec[i] >= '0' && spec[i] <= '9'; n++ {
			i++
		}
		if i < len(spec) && spec[i] == '.' && precOK {
			i++
			for n := 0; n < 2 && i < len(spec) && spec[i] >= '0' && spec[i] <= '9'; n++ {
				i++
			}
		}
	}
	if i != len(spec) {
		panic(&LuaError{Value: "invalid conversion specification: '" + form + "'"})
	}
}

func intArgStrict(st *State, args []Value, i int, def int64) int64 {
	v := argN(args, i)
	if v == nil {
		return def
	}
	n, ok := numberToInteger(v)
	if !ok {
		idx := i + 1
		if st.inMethod > 0 && i > 0 {
			idx = i
		}
		st.rtError("bad argument #%d (number has no integer representation)", idx)
	}
	return n
}
