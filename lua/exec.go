package lua

import "math"

type ctrlReturn struct{ vals []Value }
type ctrlBreak struct{}
type ctrlGoto struct{ label string }
type ctrlClose struct{}

type ctrlTail struct {
	fn   Value
	args []Value
}

type closer struct {
	val  Value
	name string
	idx  int
}

type blockCtx struct {
	closers []closer
}

// execBlock runs a block and returns the environment extended by its locals
// (needed by repeat-until, whose condition sees the body's locals).
func (st *State) execBlock(env *Env, b *Block) *Env {
	entryEnv := env
	ctx := &blockCtx{}
	type envPoint struct {
		idx int
		env *Env
	}
	var points []envPoint
	defer func() {
		r := recover()
		var errObj Value
		if le, ok := r.(*LuaError); ok {
			errObj = le.Value
		}
		nerr, changed := st.closeBlock(ctx, errObj)
		if changed {
			panic(&LuaError{Value: nerr})
		}
		if r != nil {
			panic(r)
		}
	}()
	labels := make(map[string]int)
	for i, s := range b.Stmts {
		if l, ok := s.(*LabelStmt); ok {
			labels[l.Name] = i
		}
	}
	envAt := func(idx int) *Env {
		res := entryEnv
		for _, p := range points {
			if p.idx < idx {
				res = p.env
			}
		}
		return res
	}
	for i := 0; i < len(b.Stmts); i++ {
		s := b.Stmts[i]
		st.stmtIdx = i
		st.curLine = s.Line()
		if n := len(st.callStack); n > 0 {
			st.callStack[n-1].line = s.Line()
		}
		st.stmtTicks++
		st.curEnv = env
		if n := len(st.callStack); n > 0 {
			st.callStack[n-1].env = env
		}
		st.pollFinalizers()
		st.tickHook()
		placeholder := false
		if ls, ok := s.(*LocalStmt); ok {
			for _, e := range ls.Exprs {
				if _, ok := e.(*FuncExpr); ok {
					if n := len(st.callStack); n > 0 {
						st.callStack[n-1].temps = append(st.callStack[n-1].temps, nil)
						placeholder = true
					}
					break
				}
			}
		}
		st.fireLineEvent(hookLineOf(s), false)
		var lbl string
		var jumped bool
		var newEnv *Env
		func() {
			defer func() {
				if r := recover(); r != nil {
					if g, ok := r.(*ctrlGoto); ok {
						lbl, jumped = g.label, true
						return
					}
					panic(r)
				}
			}()
			newEnv = st.execStmt(env, s, ctx)
		}()
		if jumped {
			if idx, ok := labels[lbl]; ok {
				ls := b.Stmts[idx].(*LabelStmt)
				if ls.End {
					st.closeFrom(ctx, 0)
					env = entryEnv
				} else {
					st.closeFrom(ctx, idx)
					env = envAt(idx)
				}
				i = idx
				continue
			}
			panic(&ctrlGoto{lbl})
		}
		if placeholder {
			if n := len(st.callStack); n > 0 && len(st.callStack[n-1].temps) > 0 {
				st.callStack[n-1].temps = st.callStack[n-1].temps[:len(st.callStack[n-1].temps)-1]
			}
		}
		if newEnv != env {
			points = append(points, envPoint{idx: i, env: newEnv})
		}
		env = newEnv
		st.curEnv = env
		if n := len(st.callStack); n > 0 {
			st.callStack[n-1].env = env
		}
	}
	return env
}

func (st *State) closeBlock(ctx *blockCtx, errObj Value) (Value, bool) {
	changed := false
	for i := len(ctx.closers) - 1; i >= 0; i-- {
		if nerr, failed := st.closeProtected(ctx.closers[i].val, errObj); failed {
			errObj = nerr
			changed = true
		}
	}
	return errObj, changed
}

func (st *State) closeProtected(v Value, errObj Value) (errVal Value, failed bool) {
	if errObj != nil {
		st.callStack = append(st.callStack, frame{name: "pcall", chunk: "=[C]"})
		defer func() {
			st.callStack = st.callStack[:len(st.callStack)-1]
		}()
	}
	defer func() {
		if r := recover(); r != nil {
			if le, ok := r.(*LuaError); ok {
				if s, ok := le.Value.(string); ok {
					errVal = s + "\n\t[C]: in metamethod 'close'"
				} else {
					errVal = le.Value
				}
				failed = true
				return
			}
			panic(r)
		}
	}()
	func() {
		blockYield := st.closingCo != nil
		if blockYield {
			st.nonYield++
		}
		st.closeDepth++
		defer func() {
			if blockYield {
				st.nonYield--
			}
			st.closeDepth--
		}()
		st.closeValue(v, errObj)
	}()
	return nil, false
}

func (st *State) closeValue(v Value, errObj Value) {
	h := st.getMetafield(v, "__close")
	if h == nil {
		st.rtError("attempt to call a nil value (metamethod 'close')")
	}
	{
		if errObj == nil {
			st.call(h, []Value{v})
		} else {
			st.call(h, []Value{v, errObj})
		}
	}
}

func hookLineOf(s Stmt) int {
	switch x := s.(type) {
	case *IfStmt:
		if len(x.Branches) > 0 {
			return x.Branches[0].Cond.Line()
		}
	case *WhileStmt:
		return x.Cond.Line()
	case *DoStmt:
		if len(x.Body.Stmts) > 0 {
			return x.Body.Stmts[0].Line()
		}
	case *RepeatStmt:
		if len(x.Body.Stmts) > 0 {
			return x.Body.Stmts[0].Line()
		}
		return x.Cond.Line()
	case *LocalStmt:
		for _, e := range x.Exprs {
			if f, ok := e.(*FuncExpr); ok && f.Proto.LastLine > 0 {
				return f.Proto.LastLine
			}
		}
	case *LocalFuncStmt:
		if x.Func.Proto.LastLine > 0 {
			return x.Func.Proto.LastLine
		}
	case *AssignStmt:
		if len(x.Rhs) == 1 {
			if b, ok := x.Rhs[0].(*BinExpr); ok {
				return b.Line()
			}
		}
	case *FuncStmt:
		if x.Func.Proto.LastLine > 0 {
			return x.Func.Proto.LastLine
		}
	}
	return s.Line()
}

func exprEndLine(e Expr) int {
	switch x := e.(type) {
	case *BinExpr:
		return exprEndLine(x.Y)
	case *ParenExpr:
		return exprEndLine(x.X)
	case *IndexExpr:
		return exprEndLine(x.Key)
	case nil:
		return 0
	}
	return e.Line()
}

func (st *State) execStmt(env *Env, s Stmt, ctx *blockCtx) *Env {
	switch x := s.(type) {
	case *LocalStmt:
		vals := st.evalList(env, x.Exprs)
		for i, d := range x.Decls {
			var v Value
			if i < len(vals) {
				v = vals[i]
			}
			env = env.bind(d.Name, v)
			if d.Attrib == "close" && v != nil && v != false {
				if st.getMetafield(v, "__close") == nil {
					st.rtError("variable '%s' got a non-closable value", d.Name)
				}
				ctx.closers = append(ctx.closers, closer{v, d.Name, st.stmtIdx})
			}
		}
		return env
	case *LocalFuncStmt:
		cell := env.bind(x.Name, nil)
		*cell.cell = st.newClosure(x.Func.Proto, cell)
		return cell
	case *GlobalDeclStmt:
		if x.Collective || len(x.Exprs) == 0 {
			return env
		}
		vals := st.evalList(env, x.Exprs)
		t := st.envTable(env)
		for i, n := range x.Names {
			var v Value
			if i < len(vals) {
				v = vals[i]
			}
			if st.index(t, n.Name) != nil {
				st.rtError("global '%s' already defined", n.Name)
			}
			st.setIndex(t, n.Name, v)
		}
		return env
	case *GlobalFuncStmt:
		t := st.envTable(env)
		if st.index(t, x.Name) != nil {
			st.rtError("global '%s' already defined", x.Name)
		}
		st.setIndex(t, x.Name, st.newClosure(x.Func.Proto, env))
		return env
	case *FuncStmt:
		st.assignTo(env, x.Target, st.newClosure(x.Func.Proto, env), ctx)
		return env
	case *AssignStmt:
		st.execAssign(env, x)
		return env
	case *CallStmt:
		if ce, ok := x.Call.(*CallExpr); ok {
			st.evalCall(env, ce)
		} else if me, ok := x.Call.(*MethodCallExpr); ok {
			st.evalCall(env, me)
		}
		return env
	case *DoStmt:
		st.execBlock(env, x.Body)
		return env
	case *IfStmt:
		for _, br := range x.Branches {
			if truthy(st.evalSingle(env, br.Cond)) {
				st.execBlock(env, br.Body)
				return env
			}
		}
		if x.Else != nil {
			st.execBlock(env, x.Else)
		}
		return env
	case *WhileStmt:
		for truthy(st.evalSingle(env, x.Cond)) {
			if st.runLoopBody(env, x.Body) {
				break
			}
			st.fireLineEvent(x.Line(), true)
		}
		return env
	case *RepeatStmt:
		for {
			env2, brk := st.execRepeatBody(env, x.Body)
			if brk {
				break
			}
			st.fireLineEvent(x.Cond.Line(), false)
			if truthy(st.evalSingle(env2, x.Cond)) {
				break
			}
		}
		return env
	case *NumForStmt:
		st.execNumFor(env, x)
		return env
	case *GenForStmt:
		st.execGenFor(env, x)
		return env
	case *ReturnStmt:
		if n := len(st.callStack); n > 0 {
			st.callStack[n-1].returned = true
		}
		if len(x.Exprs) == 1 && !x.NoTail && isCallExpr(x.Exprs[0]) {
			fn, args := st.prepareCall(env, x.Exprs[0])
			panic(&ctrlTail{fn: fn, args: args})
		}
		vals := st.evalList(env, x.Exprs)
		panic(&ctrlReturn{vals: vals})
	case *BreakStmt:
		panic(&ctrlBreak{})
	case *GotoStmt:
		panic(&ctrlGoto{label: x.Label})
	case *LabelStmt:
		return env
	}
	panic("unhandled statement")
}

func (st *State) execRepeatBody(env *Env, b *Block) (out *Env, brk bool) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(*ctrlBreak); ok {
				brk = true
				out = env
				return
			}
			panic(r)
		}
	}()
	out = st.execBlock(env, b)
	return out, false
}

func (st *State) runLoopBody(env *Env, b *Block) (brk bool) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(*ctrlBreak); ok {
				brk = true
				return
			}
			panic(r)
		}
	}()
	st.execBlock(env, b)
	return false
}

func (st *State) execAssign(env *Env, x *AssignStmt) {
	type target struct {
		isIndex bool
		cell    *Value
		name    string
		obj     Value
		key     Value
	}
	targets := make([]target, len(x.Lhs))
	for i, e := range x.Lhs {
		switch l := e.(type) {
		case *NameExpr:
			if l.Global {
				targets[i].name = l.Name
			} else if cell, ok := env.lookup(l.Name); ok {
				targets[i].cell = cell
			} else {
				targets[i].name = l.Name
			}
		case *IndexExpr:
			targets[i].isIndex = true
			obj := st.evalSingle(env, l.Obj)
			if obj == nil {
				st.rtError("attempt to index a nil value%s", st.varInfo(env, l.Obj))
			}
			targets[i].obj = obj
			targets[i].key = st.evalSingle(env, l.Key)
		}
	}
	vals := st.evalList(env, x.Rhs)
	if n := len(x.Rhs); n > 0 {
		if ln := exprEndLine(x.Rhs[n-1]); ln > 0 {
			st.fireLineEvent(ln, false)
		}
	}
	for i := range targets {
		if i < len(x.Lhs) && i < len(vals) {
			st.nameClosure(x.Lhs[i], vals[i])
		}
		var v Value
		if i < len(vals) {
			v = vals[i]
		}
		t := targets[i]
		switch {
		case t.isIndex:
			st.setIndex(t.obj, t.key, v)
		case t.cell != nil:
			*t.cell = v
		default:
			st.globalSet(env, t.name, v)
		}
	}
}

func (st *State) nameClosure(lhs Expr, v Value) {
	cl, ok := v.(*Closure)
	if !ok || cl.Name != "" {
		return
	}
	switch l := lhs.(type) {
	case *NameExpr:
		cl.Name = l.Name
	case *IndexExpr:
		if lit, ok := l.Key.(*LitExpr); ok {
			if s, ok := lit.Val.(string); ok {
				cl.Name = s
			}
		}
	}
}

func closureName(cl *Closure) string {
	if cl == nil {
		return ""
	}
	if cl.Name != "" {
		return cl.Name
	}
	if cl.Proto != nil {
		return cl.Proto.Name
	}
	return ""
}

func (st *State) assignTo(env *Env, lhs Expr, v Value, ctx *blockCtx) {
	switch l := lhs.(type) {
	case *NameExpr:
		if l.Global {
			st.globalSet(env, l.Name, v)
		} else {
			st.nameSet(env, l.Name, v)
		}
	case *IndexExpr:
		obj := st.evalSingle(env, l.Obj)
		if obj == nil {
			st.rtError("attempt to index a nil value%s", st.varInfo(env, l.Obj))
		}
		key := st.evalSingle(env, l.Key)
		st.setIndex(obj, key, v)
	}
}

func (st *State) execNumFor(env *Env, x *NumForStmt) {
	av := st.evalSingle(env, x.Start)
	bv := st.evalSingle(env, x.Limit)
	var cv Value = int64(1)
	if x.Step != nil {
		cv = st.evalSingle(env, x.Step)
	}
	a, aok := st.toNumber(av)
	b, bok := st.toNumber(bv)
	c, cok := st.toNumber(cv)
	if !aok {
		st.rtError("bad 'for' initial value (number expected, got %s)", st.typeNameOf(av))
	}
	if !bok {
		st.rtError("bad 'for' limit (number expected, got %s)", st.typeNameOf(bv))
	}
	if !cok {
		st.rtError("bad 'for' step (number expected, got %s)", st.typeNameOf(cv))
	}
	ai, aInt := a.(int64)
	bi, bInt := b.(int64)
	ci, cInt := c.(int64)
	if aInt && cInt {
		if ci == 0 {
			st.rtError("'for' step is zero")
		}
		if !bInt {
			bf, _ := numberToFloat(b)
			if ci > 0 {
				if bf >= 9223372036854775808.0 {
					bi = math.MaxInt64
				} else if bf < -9223372036854775808.0 {
					return
				} else {
					bi = int64(math.Floor(bf))
				}
			} else {
				if bf < -9223372036854775808.0 {
					bi = math.MinInt64
				} else if bf >= 9223372036854775808.0 {
					return
				} else {
					bi = int64(math.Ceil(bf))
				}
			}
		}
		if ci > 0 {
			st.tickHook()
			for i := ai; i <= bi; i += ci {
				if st.runLoopBody(env.bind(x.Name, i), x.Body) {
					return
				}
				st.tickHook()
				if i <= math.MaxInt64-ci && i+ci <= bi {
					st.fireLineEvent(x.Line(), true)
				}
				if i > math.MaxInt64-ci {
					break
				}
			}
		} else {
			st.tickHook()
			for i := ai; i >= bi; i += ci {
				if st.runLoopBody(env.bind(x.Name, i), x.Body) {
					return
				}
				st.tickHook()
				if i >= math.MinInt64-ci && i+ci >= bi {
					st.fireLineEvent(x.Line(), true)
				}
				if i < math.MinInt64-ci {
					break
				}
			}
		}
		st.fireLineEvent(x.Line(), false)
		return
	}
	af, ok1 := numberToFloat(a)
	bf, ok2 := numberToFloat(b)
	cf, ok3 := numberToFloat(c)
	if !ok1 {
		st.rtError("bad 'for' initial value (number expected, got %s)", st.typeNameOf(a))
	}
	if !ok2 {
		st.rtError("bad 'for' limit (number expected, got %s)", st.typeNameOf(b))
	}
	if !ok3 {
		st.rtError("bad 'for' step (number expected, got %s)", st.typeNameOf(c))
	}
	if cf == 0 {
		st.rtError("'for' step is zero")
	}
	if cf > 0 {
		st.tickHook()
		for i := af; i <= bf; i += cf {
			if st.runLoopBody(env.bind(x.Name, i), x.Body) {
				return
			}
			st.tickHook()
			if i+cf <= bf {
				st.fireLineEvent(x.Line(), true)
			}
		}
	} else {
		st.tickHook()
		for i := af; i >= bf; i += cf {
			if st.runLoopBody(env.bind(x.Name, i), x.Body) {
				return
			}
			st.tickHook()
			if i+cf >= bf {
				st.fireLineEvent(x.Line(), true)
			}
		}
	}
	st.fireLineEvent(x.Line(), false)
}

func (st *State) execGenFor(env *Env, x *GenForStmt) {
	vals := st.evalList(env, x.Exprs)
	for len(vals) < 3 {
		vals = append(vals, nil)
	}
	f, s, ctrl := vals[0], vals[1], vals[2]
	var tbc Value
	if len(vals) >= 4 {
		tbc = vals[3]
	}
	if tbc != nil {
		defer func() {
			r := recover()
			var errObj Value
			if le, ok := r.(*LuaError); ok {
				errObj = le.Value
			}
			st.closeValue(tbc, errObj)
			if r != nil {
				panic(r)
			}
		}()
	}
	for {
		st.pendingName, st.pendingWhat = "for iterator", "for iterator"
		res := st.call(f, []Value{s, ctrl})
		if len(res) == 0 || res[0] == nil {
			return
		}
		benv := env
		for i, name := range x.Names {
			var v Value
			if i < len(res) {
				v = res[i]
			}
			benv = benv.bind(name, v)
		}
		if st.runLoopBody(benv, x.Body) {
			return
		}
		st.fireLineEvent(x.Line(), true)
		ctrl = res[0]
	}
}

func (st *State) closeFrom(ctx *blockCtx, idx int) {
	keep := ctx.closers[:0]
	var toClose []closer
	for _, c := range ctx.closers {
		if c.idx >= idx {
			toClose = append(toClose, c)
		} else {
			keep = append(keep, c)
		}
	}
	ctx.closers = keep
	var errObj Value
	for i := len(toClose) - 1; i >= 0; i-- {
		if nerr, failed := st.closeProtected(toClose[i].val, errObj); failed {
			errObj = nerr
		}
	}
	if errObj != nil {
		panic(&LuaError{Value: errObj})
	}
}
