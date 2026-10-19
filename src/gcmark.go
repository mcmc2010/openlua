package main

// Logical reachability marking used to give weak tables deterministic Lua
// semantics independent of Go's garbage collector.  Only strong edges are
// followed; weak-key table values are marked only when their key is marked
// (ephemeron fixed point).

type gcMarker struct {
	seen       map[any]bool
	pending    []ephEdge
	progressed bool
}

type ephEdge struct {
	key Value
	val Value
}

func newGCMarker() *gcMarker {
	return &gcMarker{seen: make(map[any]bool)}
}

func collectableValue(v Value) bool {
	switch v.(type) {
	case *Table, *Closure, *GoFunction, *Userdata, *Coroutine:
		return true
	}
	return false
}

func (m *gcMarker) mark(v Value) {
	if v == nil {
		return
	}
	switch x := v.(type) {
	case *Table:
		if m.seen[x] {
			return
		}
		m.seen[x] = true
		if x.meta != nil {
			m.mark(x.meta)
		}
		for _, val := range x.arr {
			if val == nil {
				continue
			}
			if x.weakVals && collectableValue(val) {
				continue
			}
			m.mark(val)
		}
		for _, key := range x.keys {
			val, ok := x.hash[key]
			if !ok || val == nil {
				continue
			}
			if x.weakKeys && collectableValue(key) {
				m.pending = append(m.pending, ephEdge{key, val})
				continue
			}
			m.mark(key)
			if x.weakVals && collectableValue(val) {
				continue
			}
			m.mark(val)
		}
	case *Closure:
		if m.seen[x] {
			return
		}
		m.seen[x] = true
		m.markEnv(x.Env)
		for _, cell := range x.Upvals {
			if cell != nil {
				m.mark(*cell)
			}
		}
	case *GoFunction:
		if m.seen[x] {
			return
		}
		m.seen[x] = true
		for _, cell := range x.Upvals {
			if cell != nil {
				m.mark(*cell)
			}
		}
	case *Userdata:
		if m.seen[x] {
			return
		}
		m.seen[x] = true
		if x.Meta != nil {
			m.mark(x.Meta)
		}
		for _, val := range x.UserValues {
			m.mark(val)
		}
	case *Coroutine:
		if m.seen[x] {
			return
		}
		m.seen[x] = true
		if x.impl != nil {
			m.mark(x.impl.fn)
			m.markEnv(x.impl.env)
			for i := range x.impl.stack {
				fr := &x.impl.stack[i]
				if fr.cl != nil {
					m.mark(fr.cl)
				}
			}
		}
	}
}


func (m *gcMarker) markEnv(e *Env) {
	for env := e; env != nil; env = env.parent {
		if env.cell != nil {
			m.mark(*env.cell)
		}
	}
}

func (m *gcMarker) finish() {
	for {
		changed := false
		n := len(m.pending)
		for i := 0; i < n; i++ {
			e := m.pending[i]
			if !m.seen[e.key] {
				continue
			}
			beforeSeen, beforePend := len(m.seen), len(m.pending)
			m.mark(e.val)
			if len(m.seen) != beforeSeen || len(m.pending) != beforePend {
				changed = true
			}
		}
		if !changed && len(m.pending) == n {
			break
		}
	}
}

func (m *gcMarker) liveKey(k Value) bool {
	if !collectableValue(k) {
		return true
	}
	return m.seen[k]
}

func (m *gcMarker) liveVal(v Value) bool {
	if !collectableValue(v) {
		return true
	}
	return m.seen[v]
}

func (st *State) markRoots() *gcMarker {
	m := newGCMarker()
	m.mark(st.globals)
	m.markEnv(st.curEnv)
	for i := range st.callStack {
		if st.callStack[i].cl != nil {
			m.mark(st.callStack[i].cl)
		}
		m.markEnv(st.callStack[i].env)
	}
	if st.mainCo != nil {
		m.mark(st.mainCo)
	}
	if st.currentCo != nil {
		m.mark(st.currentCo)
	}
	m.finish()
	return m
}
