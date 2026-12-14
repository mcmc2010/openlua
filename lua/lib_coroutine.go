package lua

type coStatus int

const (
	coSuspended coStatus = iota
	coRunning
	coNormal
	coDead
)

type coMsg struct {
	vals  []Value
	err   Value
	yield bool
}

type resumeMsg struct {
	args  []Value
	close bool
}

type coroutineImpl struct {
	fn       Value
	in       chan resumeMsg
	out      chan coMsg
	status   coStatus
	started  bool
	lastErr  Value
	hook     Value
	hookMask string
	stack    []frame
	env      *Env
}

func newCoroutine(st *State, fn Value) *Coroutine {
	co := &Coroutine{
		impl: &coroutineImpl{fn: fn, in: make(chan resumeMsg), out: make(chan coMsg)},
	}
	st.registerCoroutine(co)
	return co
}

func (co *Coroutine) implOrNil() *coroutineImpl { return co.impl }

func (st *State) startCoroutine(co *Coroutine, args []Value) {
	ci := co.impl
	ci.status = coRunning
	ci.started = true
	go func() {
		defer func() {
			ci.stack = st.callStack
			if st.closingCo == co {
				st.closingCo = nil
			}
			if r := recover(); r != nil {
				if le, ok := r.(*LuaError); ok {
					ci.out <- coMsg{err: le.Value}
					return
				}
				if _, ok := r.(*ctrlClose); ok {
					ci.out <- coMsg{}
					return
				}
				ci.out <- coMsg{err: "coroutine error"}
			}
		}()
		st.pendingName, st.pendingWhat = "", ""
		st.pendingTransfer = nil
		st.pendingTail = false
		res := st.call(ci.fn, args)
		ci.stack = st.callStack
		ci.status = coDead
		ci.out <- coMsg{vals: res}
	}()
}

func coroutineResume(st *State, args []Value) []Value {
	co, ok := argN(args, 0).(*Coroutine)
	if !ok || co.impl == nil {
		st.rtError("bad argument #1 to 'resume' (coroutine expected)")
	}
	ci := co.impl
	if ci.status == coDead {
		return []Value{false, "cannot resume dead coroutine"}
	}
	if ci.status != coSuspended {
		return []Value{false, "cannot resume non-suspended coroutine"}
	}
	st.resumeNesting++
	defer func() { st.resumeNesting-- }()
	if st.resumeNesting > 200 {
		return []Value{false, "C stack overflow"}
	}
	prev := st.currentCo
	if prev != nil && prev.impl != nil {
		prev.impl.status = coNormal
	}
	st.currentCo = co
	prevStack := st.callStack
	st.callStack = ci.stack
	defer func() {
		st.callStack = prevStack
		if st.currentCo == co {
			st.currentCo = prev
		}
		if prev != nil && prev.impl != nil {
			prev.impl.status = coRunning
		}
	}()
	if !ci.started {
		st.startCoroutine(co, args[1:])
	} else {
		ci.status = coRunning
		ci.in <- resumeMsg{args: args[1:]}
	}
	msg := <-ci.out
	ci.stack = st.callStack
	st.callStack = prevStack
	if prev != nil && prev.impl != nil {
		prev.impl.status = coRunning
	}
	st.currentCo = prev
	if msg.err != nil {
		ci.status = coDead
		ci.lastErr = msg.err
		st.unregisterCoroutine(co)
		return []Value{false, msg.err}
	}
	if msg.yield {
		ci.status = coSuspended
		return append([]Value{true}, msg.vals...)
	}
	ci.status = coDead
	st.unregisterCoroutine(co)
	return append([]Value{true}, msg.vals...)
}

func coroutineYield(st *State, args []Value) []Value {
	co := st.currentCo
	if co == nil || co.impl == nil {
		st.rtError("attempt to yield from outside a coroutine")
	}
	if st.nonYield > 0 {
		st.rtError("attempt to yield across a C-call boundary")
	}
	ci := co.impl
	ci.status = coSuspended
	ci.stack = st.callStack
	ci.env = st.curEnv
	ci.out <- coMsg{vals: args, yield: true}
	res := <-ci.in
	if res.close {
		panic(&ctrlClose{})
	}
	ci.status = coRunning
	if n := len(st.callStack); n > 0 {
		st.callStack[n-1].forceLine = true
	}
	return res.args
}

func coroutineStatus(st *State, args []Value) []Value {
	co, ok := argN(args, 0).(*Coroutine)
	if !ok || co.impl == nil {
		st.rtError("bad argument #1 to 'status' (coroutine expected)")
	}
	switch co.impl.status {
	case coRunning:
		return []Value{"running"}
	case coSuspended:
		return []Value{"suspended"}
	case coDead:
		return []Value{"dead"}
	}
	return []Value{"normal"}
}

func coroutineWrap(st *State, args []Value) []Value {
	co := newCoroutine(st, argN(args, 0))
	return []Value{&GoFunction{Name: "wrap", Fn: func(st *State, args []Value) []Value {
		res := coroutineResume(st, append([]Value{co}, args...))
		if !truthy(res[0]) {
			panic(&LuaError{Value: res[1]})
		}
		return res[1:]
	}}}
}

func (st *State) openCoroutine() {
	t := NewTable()
	reg := func(name string, fn func(*State, []Value) []Value) {
		t.RawSet(name, &GoFunction{Name: name, Fn: fn})
	}
	reg("create", func(st *State, args []Value) []Value { return []Value{newCoroutine(st, argN(args, 0))} })
	reg("resume", coroutineResume)
	reg("yield", coroutineYield)
	reg("status", coroutineStatus)
	reg("wrap", coroutineWrap)
	reg("running", func(st *State, args []Value) []Value {
		if st.currentCo != nil {
			return []Value{st.currentCo, false}
		}
		return []Value{st.mainCo, true}
	})
	reg("isyieldable", func(st *State, args []Value) []Value {
		if v := argN(args, 0); v != nil {
			co, ok := v.(*Coroutine)
			if !ok || co == st.mainCo {
				return []Value{false}
			}
			return []Value{co.impl != nil && co.impl.status != coDead}
		}
		return []Value{st.currentCo != nil && st.nonYield == 0}
	})
	reg("close", func(st *State, args []Value) []Value {
		var co *Coroutine
		if v := argN(args, 0); v != nil {
			c, ok := v.(*Coroutine)
			if !ok || c.impl == nil {
				st.rtError("bad argument #1 to 'close' (coroutine expected)")
			}
			co = c
		} else {
			co = st.currentCo
			if co == nil {
				st.rtError("cannot close a main thread")
			}
		}
		if co == st.mainCo {
			if st.currentCo == nil {
				st.rtError("cannot close a main thread")
			}
			st.rtError("cannot close a normal coroutine")
		}
		ci := co.impl
		if ci.status == coDead {
			st.unregisterCoroutine(co)
			if ci.lastErr != nil {
				e := ci.lastErr
				ci.lastErr = nil
				return []Value{false, e}
			}
			return []Value{true}
		}
		if st.closingCo == co {
			return []Value{true}
		}
		if !ci.started {
			ci.status = coDead
			st.unregisterCoroutine(co)
			return []Value{true}
		}
		if st.currentCo == co {
			st.closingCo = co
			panic(&ctrlClose{})
		}
		if st.closeNesting >= 200 {
			st.rtError("C stack overflow")
		}
		st.closeNesting++
		defer func() { st.closeNesting-- }()
		st.closingCo = co
		prevStack := st.callStack
		st.callStack = ci.stack
		ci.in <- resumeMsg{close: true}
		msg := <-ci.out
		ci.stack = st.callStack
		st.callStack = prevStack
		st.closingCo = nil
		ci.status = coDead
		st.unregisterCoroutine(co)
		if msg.err != nil {
			return []Value{false, msg.err}
		}
		return []Value{true}
	})
	st.globals.RawSet("coroutine", t)
}
