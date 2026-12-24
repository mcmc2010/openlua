package lua

import (
	"strings"
	"unsafe"
)

func (st *State) openDebug() {
	t := NewTable()
	reg := func(name string, fn func(*State, []Value) []Value) {
		t.RawSet(name, &GoFunction{Name: name, Fn: fn})
	}
	reg("traceback", func(st *State, args []Value) []Value {
		idx := 0
		var co *Coroutine
		if c, ok := argN(args, 0).(*Coroutine); ok {
			co = c
			idx = 1
		}
		if v := argN(args, idx); v != nil {
			if _, ok := v.(string); !ok {
				return []Value{v}
			}
		}
		msg := ""
		if s, ok := argN(args, idx).(string); ok {
			msg = s
		}
		level := int64(1)
		if co != nil {
			level = 0
		}
		if v := argN(args, idx+1); v != nil {
			if n, ok := numberToInteger(v); ok {
				level = n
			}
		}
		if co != nil {
			return []Value{st.coroutineTraceback(co, int(level), msg)}
		}
		tb := st.tracebackFrom(int(level))
		if msg != "" {
			return []Value{msg + "\n" + tb}
		}
		return []Value{tb}
	})
	reg("getupvalue", func(st *State, args []Value) []Value {
		if gf, ok := argN(args, 0).(*GoFunction); ok {
			n, _ := numberToInteger(argN(args, 1))
			if n >= 1 && int(n) <= len(gf.Upvals) {
				return []Value{"", *gf.Upvals[n-1]}
			}
			return []Value{nil}
		}
		cl, ok := argN(args, 0).(*Closure)
		if !ok {
			return []Value{nil}
		}
		n, _ := numberToInteger(argN(args, 1))
		if n < 1 || int(n) > len(cl.Upvals) {
			return []Value{nil}
		}
		nm := cl.UpNames[n-1]
		if cl.Proto.Strip {
			nm = "(no name)"
		}
		return []Value{nm, *cl.Upvals[n-1]}
	})
	reg("setupvalue", func(st *State, args []Value) []Value {
		if gf, ok := argN(args, 0).(*GoFunction); ok {
			n, _ := numberToInteger(argN(args, 1))
			if n >= 1 && int(n) <= len(gf.Upvals) {
				*gf.Upvals[n-1] = argN(args, 2)
				return []Value{""}
			}
			return []Value{nil}
		}
		cl, ok := argN(args, 0).(*Closure)
		if !ok {
			return []Value{nil}
		}
		n, _ := numberToInteger(argN(args, 1))
		if n < 1 || int(n) > len(cl.Upvals) {
			return []Value{nil}
		}
		*cl.Upvals[n-1] = argN(args, 2)
		nm := cl.UpNames[n-1]
		if cl.Proto.Strip {
			nm = "(no name)"
		}
		return []Value{nm}
	})
	reg("upvalueid", func(st *State, args []Value) []Value {
		var cells []*Value
		switch f := argN(args, 0).(type) {
		case *Closure:
			cells = f.Upvals
		case *GoFunction:
			cells = f.Upvals
		default:
			st.rtError("bad argument #1 to 'upvalueid' (function expected)")
		}
		n, _ := numberToInteger(argN(args, 1))
		if n < 1 || int(n) > len(cells) {
			return []Value{nil}
		}
		ptr := uintptr(unsafe.Pointer(cells[n-1]))
		if st.upvalueIDs == nil {
			st.upvalueIDs = make(map[uintptr]*Userdata)
		}
		if u, ok := st.upvalueIDs[ptr]; ok {
			return []Value{u}
		}
		u := &Userdata{Data: ptr, Light: true}
		st.upvalueIDs[ptr] = u
		return []Value{u}
	})
	reg("upvaluejoin", func(st *State, args []Value) []Value {
		f1, ok1 := argN(args, 0).(*Closure)
		f2, ok2 := argN(args, 2).(*Closure)
		if !ok1 || !ok2 {
			st.rtError("function expected")
		}
		n1, _ := numberToInteger(argN(args, 1))
		n2, _ := numberToInteger(argN(args, 3))
		if n1 < 1 || int(n1) > len(f1.Upvals) || n2 < 1 || int(n2) > len(f2.Upvals) {
			st.rtError("bad upvalue index")
		}
		f1.Upvals[n1-1] = f2.Upvals[n2-1]
		return nil
	})
	reg("sethook", func(st *State, args []Value) []Value {
		idx := 0
		var co *Coroutine
		if c, ok := argN(args, 0).(*Coroutine); ok {
			co = c
			idx = 1
		}
		hook := argN(args, idx)
		mask := ""
		if s, ok := argN(args, idx+1).(string); ok {
			mask = s
		}
		count := int64(0)
		if v := argN(args, idx+2); v != nil {
			count, _ = numberToInteger(v)
		}
		if co != nil && co.impl != nil {
			co.impl.hook = hook
			co.impl.hookMask = mask
		} else {
			st.hook = hook
			st.hookMask = mask
			st.hookCount = int(count)
			st.hookTick = 0
		}
		return nil
	})
	reg("gethook", func(st *State, args []Value) []Value {
		if c, ok := argN(args, 0).(*Coroutine); ok && c.impl != nil {
			return []Value{c.impl.hook, c.impl.hookMask, int64(0)}
		}
		return []Value{st.hook, st.hookMask, int64(st.hookCount)}
	})
	reg("setuservalue", func(st *State, args []Value) []Value {
		u, ok := argN(args, 0).(*Userdata)
		if !ok || u.Light {
			st.rtError("bad argument #1 to 'setuservalue' (full userdata expected, got light userdata)")
		}
		n := 1
		if v := argN(args, 2); v != nil {
			i, _ := numberToInteger(v)
			n = int(i)
		}
		if n < 1 || n > len(u.UserValues) {
			return []Value{nil}
		}
		u.UserValues[n-1] = argN(args, 1)
		return []Value{u}
	})
	reg("getuservalue", func(st *State, args []Value) []Value {
		u, ok := argN(args, 0).(*Userdata)
		if !ok || u.Light {
			st.rtError("bad argument #1 to 'getuservalue' (full userdata expected, got light userdata)")
		}
		n := 1
		if v := argN(args, 2); v != nil {
			i, _ := numberToInteger(v)
			n = int(i)
		}
		if n < 1 || n > len(u.UserValues) {
			return []Value{nil, false}
		}
		return []Value{u.UserValues[n-1], true}
	})
	reg("getregistry", func(st *State, args []Value) []Value {
		return []Value{st.registry}
	})
	reg("getlocal", func(st *State, args []Value) []Value {
		idx := 0
		var co *Coroutine
		if c, ok := argN(args, 0).(*Coroutine); ok {
			co = c
			idx = 1
		}
		target := argN(args, idx)
		n, _ := numberToInteger(argN(args, idx+1))
		if cl, ok := target.(*Closure); ok {
			if n >= 1 && int(n) <= len(cl.Proto.Params) {
				return []Value{cl.Proto.Params[n-1]}
			}
			return []Value{nil}
		}
		lvl, ok := numberToInteger(target)
		if !ok {
			return []Value{nil}
		}
		if lvl == 0 {
			args := []Value{target, argN(args, idx+1)}
			if n >= 1 && int(n) <= len(args) {
				return []Value{"(C temporary)", args[n-1]}
			}
			return []Value{nil}
		}
		if co != nil && co.impl != nil && len(co.impl.stack) > 0 {
			if lvl < 1 || int(lvl) > len(co.impl.stack) {
				return []Value{nil}
			}
			fr := co.impl.stack[len(co.impl.stack)-int(lvl)]
			return getLocalFromFrame(st, fr, n)
		}
		if lvl < 1 || int(lvl) > len(st.callStack) {
			st.rtError("bad argument #1 to 'getlocal' (level out of range)")
		}
		fr := st.callStack[len(st.callStack)-int(lvl)]
		if n < 0 {
			if vals := frameVarargs(fr); vals != nil {
				idx := int(-n) - 1
				if idx >= 0 && idx < len(*vals) {
					return []Value{"(vararg)", (*vals)[idx]}
				}
			}
			return []Value{nil}
		}
		if fr.transfer != nil && (fr.cl == nil || fr.transferReturn || fr.transferCall) {
			ft := int64(1)
			if fr.transferReturn && fr.cl != nil {
				ft = int64(len(fr.cl.Proto.Params) + 1)
			}
			if n >= ft && int(n)-int(ft) < len(fr.transfer) {
				return []Value{"(transfer)", fr.transfer[int(n)-int(ft)]}
			}
			if fr.cl == nil {
				return []Value{nil}
			}
		}
		names, cells := frameLocals(fr)
		if n < 1 || int(n) > len(names) {
			if n > int64(len(names)) && int(n)-len(names) <= len(fr.temps) {
				return []Value{"(temporary)", fr.temps[int(n)-len(names)-1]}
			}
			return []Value{nil}
		}
		return []Value{names[n-1], *cells[n-1]}
	})
	reg("setlocal", func(st *State, args []Value) []Value {
		idx := 0
		var co *Coroutine
		if c, ok := argN(args, 0).(*Coroutine); ok {
			co = c
			idx = 1
		}
		target := argN(args, idx)
		n, _ := numberToInteger(argN(args, idx+1))
		val := argN(args, idx+2)
		lvl, ok := numberToInteger(target)
		if !ok {
			return []Value{nil}
		}
		if co != nil && co.impl != nil && len(co.impl.stack) > 0 {
			if lvl < 1 || int(lvl) > len(co.impl.stack) {
				return []Value{nil}
			}
			fr := co.impl.stack[len(co.impl.stack)-int(lvl)]
			return setLocalInFrame(st, fr, n, val)
		}
		if lvl < 1 || int(lvl) > len(st.callStack) {
			st.rtError("bad argument #1 to 'setlocal' (level out of range)")
		}
		fr := st.callStack[len(st.callStack)-int(lvl)]
		if n < 0 {
			if vals := frameVarargs(fr); vals != nil {
				idx := int(-n) - 1
				if idx >= 0 && idx < len(*vals) {
					(*vals)[idx] = val
					return []Value{"(vararg)"}
				}
			}
			return []Value{nil}
		}
		if fr.transfer != nil && (fr.cl == nil || fr.transferReturn || fr.transferCall) {
			ft := int64(1)
			if fr.transferReturn && fr.cl != nil {
				ft = int64(len(fr.cl.Proto.Params) + 1)
			}
			if n >= ft && int(n)-int(ft) < len(fr.transfer) {
				return []Value{"(transfer)", fr.transfer[int(n)-int(ft)]}
			}
			if fr.cl == nil {
				return []Value{nil}
			}
		}
		names, cells := frameLocals(fr)
		if n < 1 || int(n) > len(names) {
			if n > int64(len(names)) && int(n)-len(names) <= len(fr.temps) {
				fr.temps[int(n)-len(names)-1] = val
				return []Value{"(temporary)"}
			}
			return []Value{nil}
		}
		*cells[n-1] = val
		return []Value{names[n-1]}
	})
	reg("getinfo", func(st *State, args []Value) []Value {
		level := int64(1)
		var fn Value
		var thread *Coroutine
		idx0 := 0
		if c, ok := argN(args, 0).(*Coroutine); ok {
			thread = c
			idx0 = 1
		}
		if n, ok := numberToInteger(argN(args, idx0)); ok {
			level = n
		} else if isFunction(argN(args, idx0)) {
			fn = argN(args, idx0)
		}
		opts := "flnStu"
		if v := argN(args, idx0+1); v != nil {
			s, ok := v.(string)
			if !ok {
				st.rtError("bad argument #2 to 'getinfo' (string expected, got %s)", st.typeNameOf(v))
			}
			opts = s
			for i := 0; i < len(opts); i++ {
				if !strings.ContainsRune("nSlufrtL", rune(opts[i])) {
					st.rtError("bad argument #2 to 'getinfo' (invalid option '%c')", opts[i])
				}
			}
		}
		if level == 0 {
			t := NewTable()
			t.RawSet("currentline", int64(-1))
			t.RawSet("what", "C")
			t.RawSet("source", "=[C]")
			t.RawSet("short_src", "[C]")
			return []Value{t}
		}
		var fr frame
		var cl *Closure
		if fn != nil {
			if c, ok := fn.(*Closure); ok {
				cl = c
				fr = frame{name: "", chunk: c.Proto.Chunk, cl: c}
			} else {
				t := NewTable()
				t.RawSet("currentline", int64(-1))
				t.RawSet("what", "C")
				t.RawSet("source", "=[C]")
				t.RawSet("short_src", "[C]")
				t.RawSet("extraargs", int64(0))
				t.RawSet("istailcall", false)
				t.RawSet("nparams", int64(0))
				t.RawSet("isvararg", true)
				nups := 0
				if gf, ok := fn.(*GoFunction); ok {
					nups = len(gf.Upvals)
				}
				t.RawSet("nups", int64(nups))
				t.RawSet("func", fn)
				return []Value{t}
			}
		} else if thread != nil && thread.impl != nil && len(thread.impl.stack) > 0 {
			stk := thread.impl.stack
			idx := len(stk) - int(level)
			if idx < 0 || idx >= len(stk) {
				return []Value{nil}
			}
			fr = stk[idx]
			cl = fr.cl
		} else {
			idx := len(st.callStack) - int(level)
			if idx < 0 || idx >= len(st.callStack) {
				return []Value{nil}
			}
			fr = st.callStack[idx]
			cl = fr.cl
		}
		t := NewTable()
		if fr.cl == nil {
			t.RawSet("currentline", int64(-1))
			t.RawSet("what", "C")
			t.RawSet("source", "=[C]")
			t.RawSet("short_src", "[C]")
			t.RawSet("linedefined", int64(-1))
			t.RawSet("extraargs", int64(0))
			t.RawSet("istailcall", false)
			t.RawSet("lastlinedefined", int64(-1))
			if fr.gfn != nil {
				t.RawSet("func", fr.gfn)
				t.RawSet("nups", int64(len(fr.gfn.Upvals)))
			}
			if fr.transfer != nil {
				t.RawSet("ftransfer", int64(1))
				t.RawSet("ntransfer", int64(len(fr.transfer)))
			} else {
				t.RawSet("ftransfer", int64(0))
				t.RawSet("ntransfer", int64(0))
			}
			if fr.name != "" {
				t.RawSet("name", fr.name)
			}
			return []Value{t}
		}
		cl2 := st.curLine
		if thread != nil {
			cl2 = fr.line
		} else if fn == nil {
			idx := len(st.callStack) - int(level)
			if idx != len(st.callStack)-1 {
				cl2 = fr.line
			}
		}
		if cl != nil && cl.Proto.Strip {
			cl2 = -1
		}
		t.RawSet("currentline", int64(cl2))
		if cl == nil || !cl.Proto.Strip {
			if fr.name != "" && fr.name != "main chunk" && fr.name != "chunk" {
				t.RawSet("name", fr.name)
			}
		}
		t.RawSet("namewhat", fr.what)
		what := "Lua"
		if fr.name == "main chunk" {
			what = "main"
		}
		t.RawSet("what", what)
		if cl != nil && cl.Proto.Strip {
			t.RawSet("source", "=?")
			t.RawSet("short_src", "?")
		} else {
			t.RawSet("source", fr.chunk)
			t.RawSet("short_src", chunkID(fr.chunk))
		}
		t.RawSet("extraargs", int64(fr.extraargs))
		t.RawSet("istailcall", fr.istail)
		if cl != nil {
			p := cl.Proto
			ld, lld := p.Line, p.LastLine
			if p.Strip {
				ld, lld = 1, 1
			}
			t.RawSet("linedefined", int64(ld))
			t.RawSet("lastlinedefined", int64(lld))
			t.RawSet("nups", int64(len(cl.Upvals)))
			ft := int64(1)
			if fr.transferReturn && cl != nil {
				ft = int64(len(cl.Proto.Params) + 1)
			}
			if fr.transfer != nil {
				t.RawSet("ftransfer", ft)
				t.RawSet("ntransfer", int64(len(fr.transfer)))
			} else {
				t.RawSet("ftransfer", int64(0))
				t.RawSet("ntransfer", int64(0))
			}
			t.RawSet("nparams", int64(len(p.Params)))
			t.RawSet("isvararg", p.IsVararg)
			t.RawSet("func", cl)
			if strings.ContainsRune(opts, 'L') {
				set := map[int64]bool{}
				if !p.Strip {
					collectActivelines(p.Body, set)
					if p.LastLine > 0 {
						set[int64(p.LastLine)] = true
					}
				}
				at := NewTable()
				for ln := range set {
					at.RawSet(ln, true)
				}
				t.RawSet("activelines", at)
			}
		}
		return []Value{t}
	})
	reg("getmetatable", func(st *State, args []Value) []Value {
		v := argN(args, 0)
		if t, ok := v.(*Table); ok {
			return []Value{t.meta}
		}
		return []Value{st.metaOf(v)}
	})
	reg("setmetatable", func(st *State, args []Value) []Value {
		v := argN(args, 0)
		var mt *Table
		if m := argN(args, 1); m != nil {
			var ok bool
			mt, ok = m.(*Table)
			if !ok {
				st.rtError("bad argument #2 to 'setmetatable' (nil or table expected)")
			}
		}
		if t, ok := v.(*Table); ok {
			t.meta = mt
			st.applyWeakness(t)
			if mt != nil && mt.RawGet("__gc") != nil {
				st.markFinalizable(t)
			}
		} else if s, ok := v.(string); ok {
			_ = s
			st.stringMeta = mt
		} else {
			if st.typeMetas == nil {
				st.typeMetas = make(map[string]*Table)
			}
			st.typeMetas[typeName(v)] = mt
		}
		return []Value{v}
	})
	st.globals.RawSet("debug", t)
}

func getLocalFromFrame(st *State, fr frame, n int64) []Value {
	if n < 0 {
		if vals := frameVarargs(fr); vals != nil {
			idx := int(-n) - 1
			if idx >= 0 && idx < len(*vals) {
				return []Value{"(vararg)", (*vals)[idx]}
			}
		}
		return []Value{nil}
	}
	names, cells := frameLocals(fr)
	if n < 1 || int(n) > len(names) {
		if n > int64(len(names)) && int(n)-len(names) <= len(fr.temps) {
			return []Value{"(temporary)", fr.temps[int(n)-len(names)-1]}
		}
		return []Value{nil}
	}
	return []Value{names[n-1], *cells[n-1]}
}

func setLocalInFrame(st *State, fr frame, n int64, val Value) []Value {
	if n < 0 {
		if vals := frameVarargs(fr); vals != nil {
			idx := int(-n) - 1
			if idx >= 0 && idx < len(*vals) {
				(*vals)[idx] = val
				return []Value{"(vararg)"}
			}
		}
		return []Value{nil}
	}
	names, cells := frameLocals(fr)
	if n < 1 || int(n) > len(names) {
		if n > int64(len(names)) && int(n)-len(names) <= len(fr.temps) {
			fr.temps[int(n)-len(names)-1] = val
			return []Value{"(temporary)"}
		}
		return []Value{nil}
	}
	*cells[n-1] = val
	return []Value{names[n-1]}
}

func frameVarargs(fr frame) *[]Value {
	var vals *[]Value
	for e := fr.env; e != nil && e != fr.base; e = e.parent {
		if e.name == hiddenVararg && e.cell != nil {
			switch b := (*e.cell).(type) {
			case *varargBox:
				vals = &b.vals
			case *varargTableBox:
				vals = &b.args
			}
		}
	}
	return vals
}

func frameLocals(fr frame) ([]string, []*Value) {
	var names []string
	var cells []*Value
	for e := fr.env; e != nil && e != fr.base; e = e.parent {
		if e.cell != nil && e.name != "" && e.name != "_ENV" && e.name != hiddenVararg {
			names = append(names, e.name)
			cells = append(cells, e.cell)
		}
	}
	for i, j := 0, len(names)-1; i < j; i, j = i+1, j-1 {
		names[i], names[j] = names[j], names[i]
		cells[i], cells[j] = cells[j], cells[i]
	}
	if fr.cl != nil && fr.cl.Proto.IsVararg {
		switch closureName(fr.cl) {
		case "main chunk", "chunk", "REPL":
		default:
			names = append([]string{"(vararg table)"}, names...)
			cells = append([]*Value{new(Value)}, cells...)
		}
	}
	if fr.cl != nil && fr.cl.Proto.Strip {
		for i := range names {
			names[i] = "(temporary)"
		}
	}
	return names, cells
}

func collectActivelines(b *Block, set map[int64]bool) {
	if b == nil {
		return
	}
	for _, s := range b.Stmts {
		ln := int64(s.Line())
		if ln > 0 {
			set[ln] = true
		}
		switch x := s.(type) {
		case *DoStmt:
			collectActivelines(x.Body, set)
		case *WhileStmt:
			collectActivelines(x.Body, set)
		case *RepeatStmt:
			collectActivelines(x.Body, set)
		case *IfStmt:
			for _, c := range x.Branches {
				collectActivelines(c.Body, set)
			}
			collectActivelines(x.Else, set)
		case *NumForStmt:
			collectActivelines(x.Body, set)
		case *GenForStmt:
			collectActivelines(x.Body, set)
		case *FuncStmt:
			_ = x
		}
	}
}
