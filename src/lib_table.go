package main

import (
	"math"
	"sort"
)

func (st *State) tableLen(v Value) int64 {
	if h := st.getMetafield(v, "__len"); h != nil {
		res := st.call(h, []Value{v})
		n, ok := numberToInteger(firstValue(res))
		if !ok {
			st.rtError("object length is not an integer")
		}
		return n
	}
	if t, ok := v.(*Table); ok {
		return t.Len()
	}
	st.rtError("table expected")
	return 0
}

func (st *State) openTable() {
	t := NewTable()
	reg := func(name string, fn func(*State, []Value) []Value) {
		t.RawSet(name, &GoFunction{Name: name, Fn: fn})
	}
	reg("concat", func(st *State, args []Value) []Value {
		tbl, ok := argN(args, 0).(*Table)
		if !ok {
			st.rtError("bad argument #1 to 'concat' (table expected)")
		}
		sep := ""
		if s := argN(args, 1); s != nil {
			sep = strArg(st, args, 1)
		}
		i := int64(1)
		if v := argN(args, 2); v != nil {
			i, _ = numberToInteger(v)
		}
		j, _ := numberToInteger(argN(args, 3))
		if argN(args, 3) == nil {
			j = st.tableLen(tbl)
		}
		if j < i {
			return []Value{""}
		}
		var b []string
		for k := i; ; k++ {
			v := st.index(tbl, k)
			s, ok := concatString(v)
			if !ok {
				st.rtError("invalid value (at index %d) in table for 'concat'", k)
			}
			b = append(b, s)
			if k == j {
				break
			}
		}
		out := b[0]
		for _, s := range b[1:] {
			out += sep + s
		}
		return []Value{out}
	})
	reg("insert", func(st *State, args []Value) []Value {
		tbl, ok := argN(args, 0).(*Table)
		if !ok {
			st.rtError("bad argument #1 to 'insert' (table expected)")
		}
		n := st.tableLen(tbl)
		if len(args) != 2 && len(args) != 3 {
			st.rtError("wrong number of arguments to 'insert'")
		}
		switch len(args) {
		case 2:
			st.setIndex(tbl, n+1, args[1])
		case 3:
			pos, _ := numberToInteger(args[1])
			if pos < 1 || pos > n+1 {
				st.rtError("bad argument #2 to 'insert' (position out of bounds)")
			}
			for k := n + 1; k > pos; k-- {
				st.setIndex(tbl, k, st.index(tbl, k-1))
			}
			st.setIndex(tbl, pos, args[2])
		}
		return []Value{tbl}
	})
	reg("remove", func(st *State, args []Value) []Value {
		tbl, ok := argN(args, 0).(*Table)
		if !ok {
			st.rtError("bad argument #1 to 'remove' (table expected)")
		}
		n := st.tableLen(tbl)
		pos := n
		if v := argN(args, 1); v != nil {
			pos, _ = numberToInteger(v)
			if pos != n && (pos < 1 || pos > n+1) {
				st.rtError("bad argument #2 to 'remove' (position out of bounds)")
			}
		}
		v := st.index(tbl, pos)
		p := pos
		for ; p < n; p++ {
			st.setIndex(tbl, p, st.index(tbl, p+1))
		}
		st.setIndex(tbl, p, nil)
		return []Value{v}
	})
	reg("create", func(st *State, args []Value) []Value {
		n := int64(0)
		if v := argN(args, 0); v != nil {
			n, _ = numberToInteger(v)
		}
		if n < 0 || n > (int64(1)<<31-1) {
			st.rtError("bad argument #1 to 'create' (out of range)")
		}
		if n > (int64(1) << 30) {
			st.rtError("table overflow")
		}
		t := NewTable()
		if n > 0 && n < 1<<28 {
			t.arr = make([]Value, 0, n*5)
			st.memKB += float64(n*16) / 1024
		}
		if hv := argN(args, 1); hv != nil {
			h, _ := numberToInteger(hv)
			if h < 0 || h > (int64(1)<<31-1) {
				st.rtError("bad argument #2 to 'create' (out of range)")
			}
			if h > (int64(1) << 30) {
				st.rtError("table overflow")
			}
			if h > 0 {
				t.hash = make(map[any]Value, int(h)*8)
				st.memKB += float64(h*32) / 1024
			}
		}
		return []Value{t}
	})
	reg("unpack", func(st *State, args []Value) []Value {
		tbl, ok := argN(args, 0).(*Table)
		if !ok {
			st.rtError("bad argument #1 to 'unpack' (table expected)")
		}
		i := int64(1)
		if v := argN(args, 1); v != nil {
			i, _ = numberToInteger(v)
		}
		j := st.tableLen(tbl)
		if v := argN(args, 2); v != nil {
			j, _ = numberToInteger(v)
		}
		if j >= i && uint64(j)-uint64(i) >= 500000 {
			st.rtError("too many results to unpack")
		}
		var out []Value
		for k := i; k <= j; k++ {
			out = append(out, st.index(tbl, k))
			if k == j {
				break
			}
		}
		return out
	})
	reg("pack", func(st *State, args []Value) []Value {
		t := NewTable()
		for i, v := range args {
			t.Set(int64(i+1), v)
		}
		t.Set("n", int64(len(args)))
		return []Value{t}
	})
	reg("move", func(st *State, args []Value) []Value {
		src, ok := argN(args, 0).(*Table)
		if !ok {
			st.rtError("bad argument #1 to 'move' (table expected)")
		}
		f, _ := numberToInteger(argN(args, 1))
		e, _ := numberToInteger(argN(args, 2))
		tpos, _ := numberToInteger(argN(args, 3))
		dst := src
		if v := argN(args, 4); v != nil {
			d, ok := v.(*Table)
			if !ok {
				st.rtError("bad argument #5 to 'move' (table expected)")
			}
			dst = d
		}
		if e < f {
			return []Value{dst}
		}
		if !(f > 0 || e < math.MaxInt64+f) {
			st.rtError("too many elements to move")
		}
		count := e - f + 1
		if tpos > math.MaxInt64-count+1 {
			st.rtError("destination wrap around")
		}
		if tpos > f && dst == src && tpos <= e {
			for k := count - 1; k >= 0; k-- {
				st.setIndex(dst, tpos+k, st.index(src, f+k))
			}
		} else {
			for k := int64(0); k < count; k++ {
				st.setIndex(dst, tpos+k, st.index(src, f+k))
			}
		}
		return []Value{dst}
	})
	reg("sort", func(st *State, args []Value) []Value {
		tbl, ok := argN(args, 0).(*Table)
		if !ok {
			st.rtError("bad argument #1 to 'table.sort' (table expected)")
		}
		nlen := st.tableLen(tbl)
		if nlen < 0 {
			return []Value{tbl}
		}
		if nlen > (1 << 30) {
			st.rtError("array too big")
		}
		n := int(nlen)
		cmp := argN(args, 1)
		vals := make([]Value, n)
		for i := 0; i < n; i++ {
			vals[i] = st.index(tbl, int64(i+1))
		}
		if cmp != nil {
			for i := 0; i < 3 && i < n; i++ {
				var bad bool
				func() {
					st.nonYield++
					defer func() { st.nonYield-- }()
					bad = truthy(firstValue(st.call(cmp, []Value{vals[i], vals[i]})))
				}()
				if bad {
					st.rtError("invalid order function for sorting")
				}
			}
		}
		sort.Slice(vals, func(i, j int) bool {
			if cmp != nil {
				var r bool
				func() {
					st.nonYield++
					defer func() { st.nonYield-- }()
					r = truthy(firstValue(st.call(cmp, []Value{vals[i], vals[j]})))
				}()
				return r
			}
			return st.lessThan(vals[i], vals[j])
		})
		for i := 0; i < n; i++ {
			st.setIndex(tbl, int64(i+1), vals[i])
		}
		return []Value{tbl}
	})
	st.globals.RawSet("table", t)
	// unpack in global scope was removed in 5.2 but keep for compatibility? No.
}
