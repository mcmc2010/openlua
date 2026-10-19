package main

import (
	"math"
	"strings"
)

func (st *State) evalMulti(env *Env, e Expr) []Value {
	switch x := e.(type) {
	case *VarargExpr:
		if cell, ok := env.lookup(hiddenVararg); ok {
			switch box := (*cell).(type) {
			case *varargBox:
				return box.vals
			case *varargTableBox:
				if box.tbl != nil {
					return st.varargList(box.tbl)
				}
				return box.args
			}
		}
		return nil
	case *CallExpr:
		return st.evalCall(env, x)
	case *MethodCallExpr:
		return st.evalCall(env, x)
	case *ParenExpr:
		return []Value{st.evalSingle(env, x.X)}
	}
	return []Value{st.evalSingle(env, e)}
}

func (st *State) evalSingle(env *Env, e Expr) Value {
	st.curLine = e.Line()
	switch x := e.(type) {
	case *LitExpr:
		return x.Val
	case *VarargExpr:
		vs := st.evalMulti(env, x)
		if len(vs) > 0 {
			return vs[0]
		}
		return nil
	case *NameExpr:
		if x.Global {
			return st.globalGet(env, x.Name)
		}
		if cell, ok := env.lookup(x.Name); ok {
			return *cell
		}
		return st.globalGet(env, x.Name)
	case *IndexExpr:
		obj := st.evalSingle(env, x.Obj)
		key := st.evalSingle(env, x.Key)
		if obj == nil {
			st.rtError("attempt to index a nil value%s", st.varInfo(env, x.Obj))
		}
		if !isTableValue(obj) && st.getMetafield(obj, "__index") == nil {
			st.rtError("attempt to index a %s value%s", st.typeNameOf(obj), st.varInfo(env, x.Obj))
		}
		return st.index(obj, key)
	case *CallExpr:
		vs := st.evalCall(env, x)
		if len(vs) > 0 {
			return vs[0]
		}
		return nil
	case *MethodCallExpr:
		vs := st.evalCall(env, x)
		if len(vs) > 0 {
			return vs[0]
		}
		return nil
	case *FuncExpr:
		return st.newClosure(x.Proto, env)
	case *TableExpr:
		return st.evalTable(env, x)
	case *ParenExpr:
		return st.evalSingle(env, x.X)
	case *UnExpr:
		return st.evalUnary(env, x)
	case *BinExpr:
		return st.evalBinary(env, x)
	}
	panic("unhandled expression")
}

func (st *State) nameGet(env *Env, name string) Value {
	if cell, ok := env.lookup(name); ok {
		return *cell
	}
	return st.globalGet(env, name)
}

func (st *State) nameSet(env *Env, name string, v Value) {
	if cell, ok := env.lookup(name); ok {
		*cell = v
		return
	}
	st.globalSet(env, name, v)
}

func (st *State) evalTable(env *Env, e *TableExpr) Value {
	t := NewTable()
	var idx int64
	for i, f := range e.Fields {
		if f.Key == nil {
			if i == len(e.Fields)-1 && isMultiExpr(f.Value) {
				for _, v := range st.evalMulti(env, f.Value) {
					idx++
					t.Set(idx, v)
				}
			} else {
				idx++
				t.Set(idx, st.evalSingle(env, f.Value))
			}
			continue
		}
		k := st.evalSingle(env, f.Key)
		v := st.evalSingle(env, f.Value)
		if k == nil {
			st.rtError("table index is nil")
		}
		if f, ok := k.(float64); ok && math.IsNaN(f) {
			st.rtError("table index is NaN")
		}
		t.Set(k, v)
	}
	return t
}

func isMultiExpr(e Expr) bool {
	switch e.(type) {
	case *CallExpr, *MethodCallExpr, *VarargExpr:
		return true
	}
	return false
}

func (st *State) prepareCall(env *Env, e Expr) (Value, []Value) {
	var fn Value
	var args []Value
	switch x := e.(type) {
	case *CallExpr:
		fn = st.evalSingle(env, x.Fn)
		args = st.evalList(env, x.Args)
	case *MethodCallExpr:
		obj := st.evalSingle(env, x.Obj)
		if obj == nil || (!isTableValue(obj) && st.getMetafield(obj, "__index") == nil) {
			st.rtError("attempt to index a %s value%s", st.typeNameOf(obj), st.varInfo(env, x.Obj))
		}
		fn = st.index(obj, x.Name)
		args = append([]Value{obj}, st.evalList(env, x.Args)...)
	default:
		panic("not a call")
	}
	st.curLine = e.Line()
	var ve Expr
	switch x := e.(type) {
	case *CallExpr:
		ve = x.Fn
	case *MethodCallExpr:
		ve = x.Obj
	}
	if fn == nil {
		if mc, ok := e.(*MethodCallExpr); ok {
			if ne, isName := mc.Obj.(*NameExpr); isName && !ne.Global {
				st.rtError("attempt to call a nil value (field '%s')", mc.Name)
			}
			st.rtError("attempt to call a nil value (method '%s')", mc.Name)
		}
		st.rtError("attempt to call a nil value%s", st.varInfo(env, ve))
	}
	if !isFunction(fn) && st.getMetafield(fn, "__call") == nil {
		if mc, ok := e.(*MethodCallExpr); ok {
			st.rtError("attempt to call a %s value (method '%s')", st.typeNameOf(fn), mc.Name)
		}
		st.rtError("attempt to call a %s value%s", st.typeNameOf(fn), st.varInfo(env, ve))
	}
	return fn, args
}

func (st *State) evalCall(env *Env, e Expr) []Value {
	fn, args := st.prepareCall(env, e)
	switch x := e.(type) {
	case *MethodCallExpr:
		st.inMethod++
		defer func() { st.inMethod-- }()
		st.pendingName, st.pendingWhat = x.Name, "method"
	case *CallExpr:
		switch f := x.Fn.(type) {
		case *NameExpr:
			st.pendingName = f.Name
			if f.Global {
				st.pendingWhat = "global"
			} else if f.Upval {
				st.pendingWhat = "upvalue"
			} else {
				st.pendingWhat = "local"
			}
		case *IndexExpr:
			if lit, ok := f.Key.(*LitExpr); ok {
				if nm, ok := lit.Val.(string); ok {
					st.pendingName, st.pendingWhat = nm, "field"
				}
			}
		}
	}
	st.pendingTransfer = args
	return st.call(fn, args)
}

func (st *State) varInfo(env *Env, e Expr) string {
	switch x := e.(type) {
	case *NameExpr:
		if x.Global {
			return " (global '" + x.Name + "')"
		}
		if x.Upval {
			return " (upvalue '" + x.Name + "')"
		}
		return " (local '" + x.Name + "')"
	case *MethodCallExpr:
		return " (method '" + x.Name + "')"
	case *IndexExpr:
		if lit, ok := x.Key.(*LitExpr); ok {
			if s, ok := lit.Val.(string); ok {
				return " (field '" + s + "')"
			}
		}
	}
	return ""
}

func (st *State) evalList(env *Env, exprs []Expr) []Value {
	var out []Value
	for i, e := range exprs {
		if i == len(exprs)-1 {
			out = append(out, st.evalMulti(env, e)...)
		} else {
			out = append(out, st.evalSingle(env, e))
		}
	}
	return out
}

// ------------------------------------------------------------------- indexing

func (st *State) index(obj, key Value) Value {
	if obj == nil {
		st.rtError("attempt to index a nil value")
	}
	if b, ok := obj.(*varargTableBox); ok {
		return b.get(key)
	}
	for loop := 0; loop < maxTagLoop; loop++ {
		if t, ok := obj.(*Table); ok {
			if v, found := t.Get(key); found {
				return v
			}
		}
		h := st.getMetafield(obj, "__index")
		if h == nil {
			if _, ok := obj.(*Table); ok {
				return nil
			}
			st.rtError("attempt to index a %s value", st.typeNameOf(obj))
		}
		if isFunction(h) {
			vs := st.callMM("__index", h, []Value{obj, key})
			if len(vs) > 0 {
				return vs[0]
			}
			return nil
		}
		obj = h
	}
	st.rtError("'__index' chain too long; possible loop")
	return nil
}

func (st *State) setIndex(obj, key, v Value) {
	if obj == nil {
		st.rtError("attempt to index a nil value")
	}
	if b, ok := obj.(*varargTableBox); ok {
		obj = b.materialize()
	}
	nk, ok := normKey(key)
	if !ok {
		if key == nil {
			st.rtError("table index is nil")
		}
		st.rtError("table index is NaN")
	}
	for loop := 0; loop < maxTagLoop; loop++ {
		if t, ok := obj.(*Table); ok {
			if _, found := t.Get(key); found {
				t.Set(nk, v)
				return
			}
		}
		h := st.getMetafield(obj, "__newindex")
		if h == nil {
			t, ok := obj.(*Table)
			if !ok {
				st.rtError("attempt to index a %s value", st.typeNameOf(obj))
			}
			t.Set(nk, v)
			return
		}
		if isFunction(h) {
			st.callMM("__newindex", h, []Value{obj, key, v})
			return
		}
		obj = h
	}
	st.rtError("'__newindex' chain too long; possible loop")
}

// ---------------------------------------------------------------- operations

func (st *State) toNumber(v Value) (Value, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case float64:
		return n, true
	case string:
		if v, ok := st.parseNum(n); ok {
			return v, true
		}
	}
	return nil, false
}

func (st *State) parseNum(s string) (Value, bool) {
	s = strings.TrimSpace(s)
	if v, ok := parseNumber(s); ok {
		return v, true
	}
	if st.decComma && strings.Count(s, ",") == 1 && !strings.Contains(s, ".") {
		return parseNumber(strings.Replace(s, ",", ".", 1))
	}
	return nil, false
}

func (st *State) arithMeta(op TokenKind, a, b Value) (Value, bool) {
	name := map[TokenKind]string{
		TKAdd: "__add", TKSub: "__sub", TKMul: "__mul", TKDiv: "__div",
		TKMod: "__mod", TKPow: "__pow", TKIDiv: "__idiv",
		TKBitAnd: "__band", TKBitOr: "__bor", TKBitXor: "__bxor",
		TKShl: "__shl", TKShr: "__shr",
	}[op]
	if h := st.getMetafield(a, name); h != nil {
		if !isFunction(h) {
			st.rtError("attempt to call a %s value (metamethod '%s')", typeName(h), strings.TrimPrefix(name, "__"))
		}
		return firstValue(st.callMM(name, h, []Value{a, b})), true
	}
	if h := st.getMetafield(b, name); h != nil {
		if !isFunction(h) {
			st.rtError("attempt to call a %s value (metamethod '%s')", typeName(h), strings.TrimPrefix(name, "__"))
		}
		return firstValue(st.callMM(name, h, []Value{a, b})), true
	}
	return nil, false
}

func isBitwiseOp(op TokenKind) bool {
	switch op {
	case TKBitAnd, TKBitOr, TKBitXor, TKShl, TKShr:
		return true
	}
	return false
}

func arithOpName(op TokenKind) string {
	switch op {
	case TKAdd:
		return "add"
	case TKSub:
		return "sub"
	case TKMul:
		return "mul"
	case TKDiv:
		return "div"
	case TKMod:
		return "mod"
	case TKPow:
		return "pow"
	case TKIDiv:
		return "idiv"
	case TKBitAnd:
		return "band"
	case TKBitOr:
		return "bor"
	case TKBitXor:
		return "bxor"
	case TKShl:
		return "shl"
	case TKShr:
		return "shr"
	}
	return "perform arithmetic on"
}

func (st *State) evalUnary(env *Env, e *UnExpr) Value {
	v := st.evalSingle(env, e.X)
	st.curLine = e.Line()
	switch e.Op {
	case TKNot:
		return !truthy(v)
	case TKSub:
		if n, ok := st.toNumber(v); ok {
			v = n
		}
		switch n := v.(type) {
		case int64:
			return -n
		case float64:
			return -n
		}
		if h := st.getMetafield(v, "__unm"); h != nil {
			vs := st.callMM("__unm", h, []Value{v, v})
			if len(vs) > 0 {
				return vs[0]
			}
			return nil
		}
		if _, ok := v.(string); ok {
			st.rtError("attempt to unm a '%s' with a '%s'", typeName(v), typeName(v))
		}
		st.rtError("attempt to perform arithmetic on a %s value%s", st.typeNameOf(v), st.varInfo(env, e.X))
	case TKLength:
		if h := st.getMetafield(v, "__len"); h != nil {
			vs := st.callMM("__len", h, []Value{v, v})
			if len(vs) > 0 {
				return vs[0]
			}
			return nil
		}
		switch x := v.(type) {
		case string:
			return int64(len(x))
		case *Table:
			return x.Len()
		case *varargTableBox:
			if x.tbl != nil {
				return x.tbl.Len()
			}
			return int64(len(x.args))
		}
		st.rtError("attempt to get length of a %s value%s", st.typeNameOf(v), st.varInfo(env, e.X))
	case TKBitXor:
		if n, ok := st.toNumber(v); ok {
			v = n
		}
		if i, ok := numberToInteger(v); ok {
			return ^i
		}
		switch v.(type) {
		case int64, float64:
			st.rtError("number%s has no integer representation", st.varInfo(env, e.X))
		}
		if h := st.getMetafield(v, "__bnot"); h != nil {
			vs := st.callMM("__bnot", h, []Value{v, v})
			if len(vs) > 0 {
				return vs[0]
			}
			return nil
		}
		if _, ok := v.(string); ok {
			st.rtError("attempt to bnot a '%s' with a '%s'", typeName(v), typeName(v))
		}
		st.rtError("attempt to perform bitwise operation on a %s value%s", st.typeNameOf(v), st.varInfo(env, e.X))
	}
	panic("unhandled unary")
}

func (st *State) evalBinary(env *Env, e *BinExpr) Value {
	switch e.Op {
	case TKAnd:
		l := st.evalSingle(env, e.X)
		if !truthy(l) {
			return l
		}
		return st.evalSingle(env, e.Y)
	case TKOr:
		l := st.evalSingle(env, e.X)
		if truthy(l) {
			return l
		}
		return st.evalSingle(env, e.Y)
	}
	a := st.evalSingle(env, e.X)
	frIdx := len(st.callStack) - 1
	if frIdx >= 0 {
		st.callStack[frIdx].temps = append(st.callStack[frIdx].temps, a)
	}
	if e.Y.Line() != e.Line() {
		st.fireLineEvent(e.Y.Line(), false)
	}
	b := st.evalSingle(env, e.Y)
	if frIdx >= 0 && len(st.callStack[frIdx].temps) > 0 {
		ts := st.callStack[frIdx].temps
		a = ts[len(ts)-1]
		st.callStack[frIdx].temps = ts[:len(ts)-1]
	}
	st.curLine = e.Line()
	st.fireLineEvent(e.Line(), false)
	switch e.Op {
	case TKConcat:
		return st.concat(a, b)
	case TKEq:
		return st.equal(a, b)
	case TKNe:
		return !st.equal(a, b)
	case TKLt:
		return st.lessThan(a, b)
	case TKLe:
		return st.lessEqual(a, b)
	case TKGt:
		return st.lessThan(b, a)
	case TKGe:
		return st.lessEqual(b, a)
	}
	return st.arithInfo(e.Op, a, b, st.varInfo(env, e.X), st.varInfo(env, e.Y))
}

func (st *State) arith(op TokenKind, a, b Value) Value {
	return st.arithInfo(op, a, b, "", "")
}

func (st *State) arithInfo(op TokenKind, a, b Value, infoA, infoB string) Value {
	na, aok := st.toNumber(a)
	nb, bok := st.toNumber(b)
	if aok && bok {
		switch op {
		case TKBitAnd, TKBitOr, TKBitXor, TKShl, TKShr:
			ai, ok1 := numberToInteger(na)
			bi, ok2 := numberToInteger(nb)
			if !ok1 {
				st.rtError("number%s has no integer representation", infoA)
			}
			if !ok2 {
				st.rtError("number%s has no integer representation", infoB)
			}
			switch op {
			case TKBitAnd:
				return ai & bi
			case TKBitOr:
				return ai | bi
			case TKBitXor:
				return ai ^ bi
			case TKShl:
				return luaShift(ai, bi)
			case TKShr:
				return luaShift(ai, -bi)
			}
		}
		if ai, ok := na.(int64); ok {
			if bi, ok := nb.(int64); ok {
				switch op {
				case TKAdd:
					return ai + bi
				case TKSub:
					return ai - bi
				case TKMul:
					return ai * bi
				case TKIDiv:
					if bi == 0 {
						st.rtError("attempt to divide by zero")
					}
					q := ai / bi
					if ai%bi != 0 && (ai < 0) != (bi < 0) {
						q--
					}
					return q
				case TKMod:
					if bi == 0 {
						st.rtError("attempt to perform 'n%%0'")
					}
					r := ai % bi
					if r != 0 && (r^bi) < 0 {
						r += bi
					}
					return r
				case TKDiv:
					return float64(ai) / float64(bi)
				case TKPow:
					return math.Pow(float64(ai), float64(bi))
				}
			}
		}
		fa, _ := numberToFloat(na)
		fb, _ := numberToFloat(nb)
		switch op {
		case TKAdd:
			return fa + fb
		case TKSub:
			return fa - fb
		case TKMul:
			return fa * fb
		case TKDiv:
			return fa / fb
		case TKPow:
			return math.Pow(fa, fb)
		case TKIDiv:
			if fb == 0 {
				return math.Floor(fa / fb)
			}
			return math.Floor(fa / fb)
		case TKMod:
			if fb == 0 {
				return math.NaN()
			}
			r := math.Mod(fa, fb)
			if r != 0 && (r < 0) != (fb < 0) {
				r += fb
			}
			return r
		}
	}
	if v, ok := st.arithMeta(op, a, b); ok {
		return v
	}
	if typeName(a) == "string" || typeName(b) == "string" {
		st.rtError("attempt to %s a '%s' with a '%s'", arithOpName(op), typeName(a), typeName(b))
	}
	if isBitwiseOp(op) {
		bad, info := a, infoA
		if _, ok := st.toNumber(a); ok {
			bad, info = b, infoB
		}
		st.rtError("attempt to perform bitwise operation on a %s value%s", st.typeNameOf(bad), info)
	}
	bad, info := a, infoA
	if _, ok := st.toNumber(a); ok {
		bad, info = b, infoB
	}
	st.rtError("attempt to perform arithmetic on a %s value%s", st.typeNameOf(bad), info)
	return nil
}

func luaShift(x, n int64) int64 {
	if n < 0 {
		if n <= -64 {
			return 0
		}
		return int64(uint64(x) >> uint(-n))
	}
	if n >= 64 {
		return 0
	}
	return int64(uint64(x) << uint(n))
}

func (st *State) concat(a, b Value) Value {
	as, aok := concatString(a)
	bs, bok := concatString(b)
	if aok && bok {
		return as + bs
	}
	if h := st.getMetafield(a, "__concat"); h != nil {
		vs := st.callMM("__concat", h, []Value{a, b})
		if len(vs) > 0 {
			return vs[0]
		}
		return nil
	}
	if h := st.getMetafield(b, "__concat"); h != nil {
		vs := st.callMM("__concat", h, []Value{a, b})
		if len(vs) > 0 {
			return vs[0]
		}
		return nil
	}
	bad := a
	if aok {
		bad = b
	}
	st.rtError("attempt to concatenate a %s value", st.typeNameOf(bad))
	return nil
}

func concatString(v Value) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case int64, float64:
		return numberToString(x), true
	}
	return "", false
}

func (st *State) equal(a, b Value) bool {
	switch x := a.(type) {
	case nil:
		return b == nil
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case int64:
		switch y := b.(type) {
		case int64:
			return x == y
		case float64:
			if i, ok := floatToIntExact(y); ok {
				return x == i
			}
			return false
		}
		return false
	case float64:
		switch y := b.(type) {
		case float64:
			return x == y
		case int64:
			if i, ok := floatToIntExact(x); ok {
				return i == y
			}
			return false
		}
		return false
	case string:
		y, ok := b.(string)
		return ok && x == y
	}
	if a == b { // pointer identity for tables/functions/threads/userdata
		return true
	}
	// __eq only for two tables or two userdata
	_, at := a.(*Table)
	_, bt := b.(*Table)
	_, au := a.(*Userdata)
	_, bu := b.(*Userdata)
	if (at && bt) || (au && bu) {
		h := st.getMetafield(a, "__eq")
		if h == nil {
			h = st.getMetafield(b, "__eq")
		}
		if h != nil {
			vs := st.callMM("__eq", h, []Value{a, b})
			return truthy(firstValue(vs))
		}
	}
	return false
}

func (st *State) typeNameOf(v Value) string {
	if mt := st.metaOf(v); mt != nil {
		if s, ok := mt.RawGet("__name").(string); ok {
			return s
		}
	}
	return typeName(v)
}

func isNaNValue(v Value) bool {
	f, ok := v.(float64)
	return ok && math.IsNaN(f)
}

func (st *State) lessThan(a, b Value) bool {
	if isNaNValue(a) || isNaNValue(b) {
		return false
	}
	if ai, ok := a.(int64); ok {
		switch y := b.(type) {
		case int64:
			return ai < y
		case float64:
			return compareIntFloat(ai, y) < 0
		}
	}
	if af, ok := a.(float64); ok {
		switch y := b.(type) {
		case float64:
			return af < y
		case int64:
			return compareFloatInt(af, y) < 0
		}
	}
	if as, ok := a.(string); ok {
		if bs, ok := b.(string); ok {
			return as < bs
		}
	}
	if h := st.getMetafield(a, "__lt"); h != nil {
		if !isFunction(h) {
			st.rtError("attempt to call a %s value (metamethod 'lt')", typeName(h))
		}
		return truthy(firstValue(st.callMM("__lt", h, []Value{a, b})))
	}
	if h := st.getMetafield(b, "__lt"); h != nil {
		if !isFunction(h) {
			st.rtError("attempt to call a %s value (metamethod 'lt')", typeName(h))
		}
		return truthy(firstValue(st.callMM("__lt", h, []Value{a, b})))
	}
	st.orderError(a, b)
	return false
}

func (st *State) lessEqual(a, b Value) bool {
	if isNaNValue(a) || isNaNValue(b) {
		return false
	}
	if ai, ok := a.(int64); ok {
		switch y := b.(type) {
		case int64:
			return ai <= y
		case float64:
			return compareIntFloat(ai, y) <= 0
		}
	}
	if af, ok := a.(float64); ok {
		switch y := b.(type) {
		case float64:
			return af <= y
		case int64:
			return compareFloatInt(af, y) <= 0
		}
	}
	if as, ok := a.(string); ok {
		if bs, ok := b.(string); ok {
			return as <= bs
		}
	}
	if h := st.getMetafield(a, "__le"); h != nil {
		return truthy(firstValue(st.callMM("__le", h, []Value{a, b})))
	}
	if h := st.getMetafield(b, "__le"); h != nil {
		return truthy(firstValue(st.callMM("__le", h, []Value{a, b})))
	}
	// fall back to not (b < a) via __lt
	if h := st.getMetafield(a, "__lt"); h != nil {
		return !truthy(firstValue(st.call(h, []Value{b, a})))
	}
	st.orderError(a, b)
	return false
}

func (st *State) orderError(a, b Value) {
	t1, t2 := st.typeNameOf(a), st.typeNameOf(b)
	if t1 == t2 {
		st.rtError("attempt to compare two %s values", t1)
	}
	st.rtError("attempt to compare %s with %s", t1, t2)
}

func compareIntFloat(i int64, f float64) int {
	if math.IsNaN(f) {
		return 1 // arbitrary; comparisons with NaN are false anyway
	}
	if f >= 9223372036854775808.0 {
		return -1
	}
	if f < -9223372036854775808.0 {
		return 1
	}
	fi := int64(f)
	if i < fi || (i == fi && f > float64(fi)) {
		return -1
	}
	if i > fi || (i == fi && f < float64(fi)) {
		return 1
	}
	return 0
}

func compareFloatInt(f float64, i int64) int { return -compareIntFloat(i, f) }

func firstValue(vs []Value) Value {
	if len(vs) > 0 {
		return vs[0]
	}
	return nil
}

func (st *State) varargList(t *Table) []Value {
	nv := t.RawGet("n")
	n, ok := nv.(int64)
	if !ok || n < 0 || n > 1000000 {
		st.rtError("no proper 'n'")
	}
	out := make([]Value, 0, n)
	for i := int64(1); i <= n; i++ {
		out = append(out, t.RawGet(i))
	}
	return out
}
