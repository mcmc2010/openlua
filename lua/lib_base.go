package lua

import (
	"encoding/binary"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
)

func argN(args []Value, i int) Value {
	if i < len(args) {
		return args[i]
	}
	return nil
}

func (st *State) tostring(v Value) string {
	if h := st.getMetafield(v, "__tostring"); h != nil {
		r := st.call(h, []Value{v})
		s := firstValue(r)
		if str, ok := s.(string); ok {
			return str
		}
		st.rtError("'__tostring' must return a string")
	}
	if mt := st.metaOf(v); mt != nil {
		if name, ok := mt.RawGet("__name").(string); ok {
			switch x := v.(type) {
			case *Table:
				return fmt.Sprintf("%s: %p", name, x)
			case *Userdata:
				return fmt.Sprintf("%s: %p", name, x)
			}
		}
	}
	switch x := v.(type) {
	case nil:
		return "nil"
	case bool:
		if x {
			return "true"
		}
		return "false"
	case int64, float64:
		return numberToString(x)
	case string:
		return x
	case *Table:
		return fmt.Sprintf("table: %p", x)
	case *Closure:
		return fmt.Sprintf("function: %p", x)
	case *GoFunction:
		return fmt.Sprintf("function: %p", x)
	case *Userdata:
		return fmt.Sprintf("userdata: %p", x)
	case *Coroutine:
		return fmt.Sprintf("thread: %p", x)
	}
	return "?"
}

func (st *State) openBase() {
	reg := func(t *Table, name string, fn func(*State, []Value) []Value) {
		t.RawSet(name, &GoFunction{Name: name, Fn: fn})
	}
	st.globals.RawSet("_G", st.globals)
	st.globals.RawSet("_VERSION", "Lua 5.5")

	reg(st.globals, "print", func(st *State, args []Value) []Value {
		var b strings.Builder
		for i, v := range args {
			if i > 0 {
				b.WriteByte('\t')
			}
			b.WriteString(st.tostring(v))
		}
		b.WriteByte('\n')
		os.Stdout.WriteString(b.String())
		return nil
	})
	reg(st.globals, "type", func(st *State, args []Value) []Value {
		if len(args) == 0 {
			st.rtError("bad argument #1 to 'type' (value expected)")
		}
		return []Value{typeName(args[0])}
	})
	reg(st.globals, "tostring", func(st *State, args []Value) []Value {
		if len(args) == 0 {
			st.rtError("bad argument #1 to 'tostring' (value expected)")
		}
		return []Value{st.tostring(args[0])}
	})
	reg(st.globals, "tonumber", baseTonumber)
	reg(st.globals, "assert", func(st *State, args []Value) []Value {
		if len(args) == 0 {
			st.rtError("bad argument #1 to 'assert' (value expected)")
		}
		v := args[0]
		if truthy(v) {
			return args
		}
		var msg Value = "assertion failed!"
		if len(args) > 1 {
			msg = args[1]
		}
		if s, ok := msg.(string); ok && len(st.origins) > 0 && st.origins[len(st.origins)-1] {
			msg = st.position() + s
		}
		panic(&LuaError{Value: msg, Frames: append([]frame(nil), st.callStack...)})
	})
	reg(st.globals, "error", baseError)
	reg(st.globals, "pcall", basePCall)
	reg(st.globals, "xpcall", baseXPCall)
	reg(st.globals, "next", func(st *State, args []Value) []Value {
		t, ok := argN(args, 0).(*Table)
		if !ok {
			st.rtError("bad argument #1 to 'next' (table expected, got %s)", typeName(argN(args, 0)))
		}
		k, v, found, invalid := t.Next(argN(args, 1))
		if invalid {
			st.rtError("invalid key to 'next'")
		}
		if !found {
			return []Value{nil}
		}
		return []Value{k, v}
	})
	reg(st.globals, "pairs", func(st *State, args []Value) []Value {
		if len(args) == 0 {
			st.rtError("bad argument #1 to 'pairs' (value expected)")
		}
		t := argN(args, 0)
		if h := st.getMetafield(t, "__pairs"); h != nil {
			return st.call(h, []Value{t})
		}
		if _, ok := t.(*Table); !ok {
			st.rtError("bad argument #1 to 'pairs' (table expected, got %s)", typeName(t))
		}
		return []Value{st.globals.RawGet("next"), t, nil}
	})
	ipairsIter := &GoFunction{Name: "ipairs_iter", Fn: func(st *State, args []Value) []Value {
		i, _ := numberToInteger(argN(args, 1))
		i++
		v := st.index(argN(args, 0), i)
		if v == nil {
			return []Value{nil}
		}
		return []Value{i, v}
	}}
	reg(st.globals, "ipairs", func(st *State, args []Value) []Value {
		if len(args) == 0 {
			st.rtError("bad argument #1 to 'ipairs' (value expected)")
		}
		return []Value{ipairsIter, args[0], int64(0)}
	})
	reg(st.globals, "select", func(st *State, args []Value) []Value {
		n := argN(args, 0)
		if s, ok := n.(string); ok && s == "#" {
			return []Value{int64(len(args) - 1)}
		}
		i, ok := numberToInteger(n)
		if !ok || i == 0 {
			st.rtError("bad argument #1 to 'select' (index out of range)")
		}
		if i < 0 {
			i = int64(len(args)) + i
		}
		if i < 1 {
			st.rtError("bad argument #1 to 'select' (index out of range)")
		}
		if int(i) >= len(args) {
			return nil
		}
		return args[i:]
	})
	reg(st.globals, "rawget", func(st *State, args []Value) []Value {
		t, ok := argN(args, 0).(*Table)
		if !ok {
			st.rtError("bad argument #1 to 'rawget' (table expected)")
		}
		return []Value{t.RawGet(argN(args, 1))}
	})
	reg(st.globals, "rawset", func(st *State, args []Value) []Value {
		t, ok := argN(args, 0).(*Table)
		if !ok {
			st.rtError("bad argument #1 to 'rawset' (table expected)")
		}
		t.Set(argN(args, 1), argN(args, 2))
		return []Value{t}
	})
	reg(st.globals, "rawequal", func(st *State, args []Value) []Value {
		return []Value{argN(args, 0) == argN(args, 1)}
	})
	reg(st.globals, "rawlen", func(st *State, args []Value) []Value {
		switch x := argN(args, 0).(type) {
		case string:
			return []Value{int64(len(x))}
		case *Table:
			return []Value{x.Len()}
		}
		st.rtError("bad argument #1 to 'rawlen' (table or string expected)")
		return nil
	})
	reg(st.globals, "setmetatable", func(st *State, args []Value) []Value {
		t, ok := argN(args, 0).(*Table)
		if !ok {
			st.rtError("bad argument #1 to 'setmetatable' (table expected)")
		}
		mt := argN(args, 1)
		if mt != nil {
			if _, ok := mt.(*Table); !ok {
				st.rtError("bad argument #2 to 'setmetatable' (nil or table expected)")
			}
		}
		if t.meta != nil && t.meta.RawGet("__metatable") != nil {
			st.rtError("cannot change a protected metatable")
		}
		if mt == nil {
			t.meta = nil
		} else {
			t.meta = mt.(*Table)
		}
		st.applyWeakness(t)
		if t.meta != nil && t.meta.RawGet("__gc") != nil {
			st.markFinalizable(t)
		}
		return []Value{t}
	})
	reg(st.globals, "getmetatable", func(st *State, args []Value) []Value {
		mt := st.metaOf(argN(args, 0))
		if mt == nil {
			return []Value{nil}
		}
		if p := mt.RawGet("__metatable"); p != nil {
			return []Value{p}
		}
		return []Value{mt}
	})
	reg(st.globals, "collectgarbage", func(st *State, args []Value) []Value {
		opt := "collect"
		if av := argN(args, 0); av != nil {
			s, ok := av.(string)
			if !ok {
				st.rtError("bad argument #1 to 'collectgarbage' (string expected, got %s)", st.typeNameOf(av))
			}
			opt = s
		}
		if st.gcParams == nil {
			st.gcParams = map[string]int64{"pause": 200, "stepmul": 100, "stepsize": 13}
		}
		if st.gcMode == "" {
			st.gcMode = "incremental"
		}
		if st.collecting && opt == "collect" {
			return nil
		}
		switch opt {
		case "count":
			if st.gcStopped {
				st.gcFake += 100
				return []Value{st.gcCount + st.gcFake}
			}
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			cur := float64(ms.HeapAlloc / 1024)
			if st.gcCount == 0 || cur-st.gcCount >= 16 || st.gcCount-cur >= 16 {
				st.gcCount = cur
			}
			return []Value{float64(int64(st.gcCount) / 16)}
		case "step":
			n := int64(0)
			if v := argN(args, 1); v != nil {
				n, _ = numberToInteger(v)
			}
			if n < 1 {
				n = 1
			}
			st.gcStepAcc += n
			if st.gcStepAcc >= 1000 {
				st.gcStepAcc = 0
				st.runPendingFinalizers()
				var ms runtime.MemStats
				runtime.ReadMemStats(&ms)
				st.gcCount = float64(ms.HeapAlloc / 1024)
				return []Value{true}
			}
			return []Value{false}
		case "isrunning":
			return []Value{true}
		case "incremental", "generational":
			prev := st.gcMode
			st.gcMode = opt
			return []Value{prev}
		case "param":
			name, _ := argN(args, 1).(string)
			if name == "" {
				st.rtError("bad argument #2 to 'collectgarbage' (invalid option)")
			}
			old, ok := st.gcParams[name]
			if !ok {
				st.rtError("bad argument #2 to 'collectgarbage' (invalid option '%s')", name)
			}
			if v := argN(args, 2); v != nil {
				n, _ := numberToInteger(v)
				st.gcParams[name] = n
			}
			return []Value{old}
		case "stop":
			debug.SetGCPercent(-1)
			st.gcStopped = true
			st.gcFake = 0
			return []Value{int64(0)}
		case "restart":
			debug.SetGCPercent(100)
			st.gcStopped = false
			st.gcFake = 0
			st.runPendingFinalizers()
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			st.gcCount = float64(ms.HeapAlloc / 1024)
			return []Value{int64(0)}
		case "collect", "setpause", "setstepmul":
			debug.SetGCPercent(100)
			st.gcStopped = false
			st.gcFake = 0
			st.runPendingFinalizers()
			runtime.GC()
			runtime.GC()
			runtime.GC()
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			st.gcCount = float64(ms.HeapAlloc / 1024)
			return []Value{int64(0)}
		default:
			st.rtError("bad argument #1 to 'collectgarbage' (invalid option '%s')", opt)
		}
		return nil
	})
	reg(st.globals, "load", baseLoad)
	reg(st.globals, "loadfile", baseLoadFile)
	reg(st.globals, "dofile", baseDofile)
}

// OpenLibs installs the full standard library, including os/debug/package and
// any registered extensions (io/web).
func (st *State) OpenLibs() {
	st.openBase()
	st.openString()
	st.openTable()
	st.openMath()
	st.openOS()
	st.openUTF8()
	st.openCoroutine()
	st.openDebug()
	st.openPackage()
	st.openExtensions()
}

// OpenSafeLibs installs a restricted library set for short-lived user/request
// States: base, string, table, math, utf8 and coroutine.  Filesystem,
// process, package/require, debug and collectgarbage controls are omitted.
func (st *State) OpenSafeLibs() {
	st.openBase()
	st.openString()
	st.openTable()
	st.openMath()
	st.openUTF8()
	st.openCoroutine()
	for _, name := range []string{"loadfile", "dofile", "collectgarbage"} {
		st.globals.RawSet(name, nil)
	}
}

func baseTonumber(st *State, args []Value) []Value {
	if len(args) == 0 {
		st.rtError("bad argument #1 to 'tonumber' (value expected)")
	}
	v := argN(args, 0)
	if base := argN(args, 1); base != nil {
		b, ok := numberToInteger(base)
		if !ok || b < 2 || b > 36 {
			st.rtError("bad argument #2 to 'tonumber' (base out of range)")
		}
		s, ok := v.(string)
		if !ok {
			st.rtError("bad argument #1 to 'tonumber' (string expected, got %s)", typeName(v))
		}
		if n, ok := parseIntBase(s, int(b)); ok {
			return []Value{n}
		}
		return []Value{nil}
	}
	switch x := v.(type) {
	case int64, float64:
		return []Value{x}
	case string:
		if n, ok := st.parseNum(x); ok {
			return []Value{n}
		}
	}
	return []Value{nil}
}

func baseError(st *State, args []Value) []Value {
	v := argN(args, 0)
	level := int64(1)
	if l := argN(args, 1); l != nil {
		if n, ok := numberToInteger(l); ok {
			level = n
		}
	}
	frames := append([]frame(nil), st.callStack...)
	if s, ok := v.(string); ok && level > 0 {
		idx := len(st.callStack) - int(level)
		if idx >= 0 && idx < len(st.callStack) {
			fr := st.callStack[idx]
			v = fmt.Sprintf("%s:%d: %s", chunkID(fr.chunk), fr.line, s)
		} else {
			v = s
		}
	}
	panic(&LuaError{Value: v, Frames: frames})
}

func basePCall(st *State, args []Value) (out []Value) {
	fn := argN(args, 0)
	rest := args[1:]
	defer func() {
		if r := recover(); r != nil {
			if le, ok := r.(*LuaError); ok {
				v := le.Value
				if v == nil {
					v = "<no error object>"
				}
				out = []Value{false, v}
				return
			}
			panic(r)
		}
	}()
	res := st.call(fn, rest)
	return append([]Value{true}, res...)
}

func baseXPCall(st *State, args []Value) (out []Value) {
	fn := argN(args, 0)
	handler := argN(args, 1)
	rest := args[2:]
	defer func() {
		if r := recover(); r != nil {
			if le, ok := r.(*LuaError); ok {
				ev := le.Value
				if ev == nil {
					ev = "<no error object>"
				}
				for i := 0; i < 250; i++ {
					st.errFrames = le.Frames
					res, errv, caught := st.callProtected(handler, []Value{ev})
					st.errFrames = nil
					if !caught {
						out = []Value{false, firstValue(res)}
						return
					}
					if gf, ok := handler.(*GoFunction); ok && gf.Name == "error" {
						out = []Value{false, "error in error handling"}
						return
					}
					if errv == ev {
						out = []Value{false, "error in error handling"}
						return
					}
					ev = errv
				}
				out = []Value{false, "C stack overflow"}
				return
			}
			panic(r)
		}
	}()
	res := st.call(fn, rest)
	return append([]Value{true}, res...)
}

func baseLoad(st *State, args []Value) []Value {
	chunk := argN(args, 0)
	name := "=(load)"
	if s, ok := argN(args, 1).(string); ok {
		name = s
	} else if c, ok := chunk.(string); ok {
		name = c
	}
	var src []byte
	switch c := chunk.(type) {
	case string:
		src = []byte(c)
	default:
		// reader function
		for {
			r, rerr, caught := st.callProtected(chunk, nil)
			if caught {
				return []Value{nil, rerr}
			}
			part := firstValue(r)
			if part == nil {
				break
			}
			s, ok := part.(string)
			if !ok {
				return []Value{nil, "reader function must return a string"}
			}
			if len(s) == 0 {
				break
			}
			src = append(src, s...)
		}
	}
	var envVal Value = st.globals
	if e := argN(args, 3); e != nil {
		envVal = e
	}
	mode := "bt"
	if m, ok := argN(args, 2).(string); ok {
		mode = m
	}
	isBinary := len(src) > 0 && src[0] == 0x1b
	if isBinary && !strings.Contains(mode, "b") {
		return []Value{nil, "attempt to load a binary chunk"}
	}
	if !isBinary && !strings.Contains(mode, "t") {
		return []Value{nil, "attempt to load a text chunk"}
	}
	if len(src) > 0 && src[0] == 0x1b {
		if len(src) < 40 {
			return []Value{nil, "truncated binary chunk"}
		}
		if string(src[:40]) != string(luaChunkHeader) {
			return []Value{nil, "bad binary format"}
		}
		if len(src) < 65 {
			return []Value{nil, "truncated binary chunk"}
		}
		if string(src[40:44]) != "OLua" {
			return []Value{nil, "bad binary format"}
		}
		id := binary.LittleEndian.Uint64(src[44:52])
		strip := src[52] == 1
		total := binary.LittleEndian.Uint64(src[53:61])
		srcLen := binary.LittleEndian.Uint32(src[61:65])
		if uint64(len(src)) < total || uint64(len(src)) < 65+uint64(srcLen) {
			return []Value{nil, "truncated binary chunk"}
		}
		ent, ok := st.dumps[id]
		if !ok {
			return []Value{nil, "bad binary format (not an OpenLua chunk)"}
		}
		proto := ent.proto
		proto.Strip = strip || proto.NoDebug
		if strip {
			proto.NoDebug = true
			markStrippedBlock(proto.Body)
		}
		cl := &Closure{Proto: proto, Env: (&Env{}).bind("_ENV", envVal), UpNames: proto.UpvalNames, Name: proto.Name}
		for _, n := range proto.UpvalNames {
			cell := new(Value)
			if n == "_ENV" {
				*cell = envVal
			}
			cl.Upvals = append(cl.Upvals, cell)
		}
		return []Value{cl}
	}
	block, err := Parse(name, src)
	if err != nil {
		return []Value{nil, err.(*LuaError).Value}
	}
	cl := st.newClosure(&FuncProto{Body: block, IsVararg: true, Name: "chunk", Chunk: name, UpvalNames: block.UpvalNames, LastLine: block.LastLine, Source: block.Source}, (&Env{}).bind("_ENV", envVal))
	return []Value{cl}
}

func baseLoadFile(st *State, args []Value) []Value {
	var filename string
	if s, ok := argN(args, 0).(string); ok {
		filename = s
	}
	var src []byte
	var err error
	if filename == "" {
		return []Value{nil, "cannot read stdin"}
	}
	src, err = os.ReadFile(filename)
	if err != nil {
		return []Value{nil, fmt.Sprintf("cannot open %s", filename)}
	}
	block, perr := Parse("@"+filename, src)
	if perr != nil {
		return []Value{nil, perr.(*LuaError).Value}
	}
	cl := st.newClosure(&FuncProto{Body: block, IsVararg: true, Name: "chunk", Chunk: "@" + filename, UpvalNames: block.UpvalNames, LastLine: block.LastLine, Source: block.Source}, (&Env{}).bind("_ENV", st.globals))
	return []Value{cl}
}

func baseDofile(st *State, args []Value) []Value {
	r := baseLoadFile(st, args)
	if r[0] == nil {
		panic(&LuaError{Value: r[1]})
	}
	return st.call(r[0], nil)
}

func (st *State) callProtected(fn Value, args []Value) (res []Value, errVal Value, caught bool) {
	defer func() {
		if r := recover(); r != nil {
			if le, ok := r.(*LuaError); ok {
				errVal = le.Value
				caught = true
				return
			}
			panic(r)
		}
	}()
	res = st.call(fn, args)
	return res, nil, false
}
