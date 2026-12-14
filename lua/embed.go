package lua

import "strings"

// EnableEmbeddedMode makes a state suitable for a host such as Unity:
// print/io.write are captured instead of written to stdout, and os.exit is
// disabled (calling it raises a Lua error instead of terminating the host).
func (st *State) EnableEmbeddedMode() {
	st.globals.RawSet("print", &GoFunction{Name: "print", Fn: func(st *State, args []Value) []Value {
		var b strings.Builder
		for i, v := range args {
			if i > 0 {
				b.WriteByte('\t')
			}
			b.WriteString(st.tostring(v))
		}
		b.WriteByte('\n')
		st.embeddedMu.Lock()
		st.embeddedOut.WriteString(b.String())
		st.embeddedMu.Unlock()
		return nil
	}})
	if ioTbl, ok := st.globals.RawGet("io").(*Table); ok {
		ioTbl.RawSet("write", &GoFunction{Name: "write", Fn: func(st *State, args []Value) []Value {
			var b strings.Builder
			for _, v := range args {
				if s, ok := concatString(v); ok {
					b.WriteString(s)
				}
			}
			st.embeddedMu.Lock()
			st.embeddedOut.WriteString(b.String())
			st.embeddedMu.Unlock()
			return []Value{ioTbl.RawGet("stdout")}
		}})
	}
	if osTbl, ok := st.globals.RawGet("os").(*Table); ok {
		osTbl.RawSet("exit", &GoFunction{Name: "exit", Fn: func(st *State, args []Value) []Value {
			panic(&LuaError{Value: "os.exit is disabled in embedded mode"})
		}})
	}
}

// TakeOutput returns and clears captured print/io.write output.
func (st *State) TakeOutput() string {
	st.embeddedMu.Lock()
	defer st.embeddedMu.Unlock()
	out := st.embeddedOut.String()
	st.embeddedOut.Reset()
	return out
}

// CloseCoroutines closes suspended coroutines.  Hosts should call this when
// destroying a state (Unity OnDestroy / OnApplicationQuit).
func (st *State) CloseCoroutines() {
	st.corosMu.Lock()
	list := make([]*Coroutine, 0, len(st.coros))
	for co := range st.coros {
		list = append(list, co)
	}
	st.corosMu.Unlock()

	for _, co := range list {
		if co == nil || co == st.mainCo || co == st.currentCo {
			continue
		}
		ci := co.impl
		if ci == nil {
			st.unregisterCoroutine(co)
			continue
		}
		if ci.status == coDead || !ci.started {
			ci.status = coDead
			st.unregisterCoroutine(co)
			continue
		}
		if ci.status != coSuspended {
			continue
		}
		prevClosing := st.closingCo
		st.closingCo = co
		ci.in <- resumeMsg{close: true}
		<-ci.out
		st.closingCo = prevClosing
		ci.status = coDead
		st.unregisterCoroutine(co)
	}
}
