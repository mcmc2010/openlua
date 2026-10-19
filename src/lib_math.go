package main

import (
	"math"
	"strings"
	"time"
)

func (st *State) openMath() {
	t := NewTable()
	reg := func(name string, fn func(*State, []Value) []Value) {
		t.RawSet(name, &GoFunction{Name: name, Fn: fn})
	}
	num := func(st *State, args []Value, i int) float64 {
		v := argN(args, i)
		f, ok := mathToFloat(v)
		if !ok {
			name := ""
			if n := len(st.cStack); n > 0 {
				name = st.cStack[n-1]
			}
			if name != "" {
				st.rtError("bad argument #%d to '%s' (number expected, got %s)", i+1, name, st.typeNameOf(v))
			}
			st.rtError("bad argument #%d (number expected, got %s)", i+1, st.typeNameOf(v))
		}
		return f
	}
	reg("type", func(st *State, args []Value) []Value {
		switch argN(args, 0).(type) {
		case int64:
			return []Value{"integer"}
		case float64:
			return []Value{"float"}
		}
		return []Value{nil}
	})
	reg("floor", func(st *State, args []Value) []Value {
		if i, ok := argN(args, 0).(int64); ok {
			return []Value{i}
		}
		return []Value{floatToIntOrFloat(math.Floor(num(st, args, 0)))}
	})
	reg("ceil", func(st *State, args []Value) []Value {
		if i, ok := argN(args, 0).(int64); ok {
			return []Value{i}
		}
		return []Value{floatToIntOrFloat(math.Ceil(num(st, args, 0)))}
	})
	reg("abs", func(st *State, args []Value) []Value {
		v := argN(args, 0)
		if n, ok := st.toNumber(v); ok {
			v = n
		}
		switch x := v.(type) {
		case int64:
			if x < 0 {
				return []Value{-x}
			}
			return []Value{x}
		case float64:
			return []Value{math.Abs(x)}
		}
		st.rtError("bad argument #1 to 'abs' (number expected)")
		return nil
	})
	reg("max", mathMinMax(true))
	reg("min", mathMinMax(false))
	t.RawSet("huge", math.Inf(1))
	t.RawSet("pi", math.Pi)
	t.RawSet("maxinteger", int64(math.MaxInt64))
	t.RawSet("mininteger", int64(math.MinInt64))
	reg("sqrt", func(st *State, args []Value) []Value { return []Value{math.Sqrt(num(st, args, 0))} })
	reg("fmod", func(st *State, args []Value) []Value {
		a := argN(args, 0)
		b := argN(args, 1)
		if ai, ok := a.(int64); ok {
			if bi, ok := b.(int64); ok {
				if bi == 0 {
					st.rtError("bad argument #2 to 'fmod' (zero)")
				}
				return []Value{ai % bi}
			}
		}
		return []Value{math.Mod(num(st, args, 0), num(st, args, 1))}
	})
	reg("modf", func(st *State, args []Value) []Value {
		f := num(st, args, 0)
		ip, fp := math.Modf(f)
		if math.IsInf(f, 0) {
			return []Value{f, math.Copysign(0, f)}
		}
		if math.IsNaN(f) {
			return []Value{f, f}
		}
		if ip >= -9.2233720368547758e18 && ip <= 9.2233720368547758e18 && !math.IsInf(ip, 0) {
			return []Value{int64(ip), fp}
		}
		return []Value{ip, fp}
	})
	reg("tointeger", func(st *State, args []Value) []Value {
		v := argN(args, 0)
		if s, ok := v.(string); ok {
			if n, ok := parseNumber(strings.TrimSpace(s)); ok {
				v = n
			}
		}
		if i, ok := numberToInteger(v); ok {
			return []Value{i}
		}
		return []Value{nil}
	})
	reg("ult", func(st *State, args []Value) []Value {
		a, _ := numberToInteger(argN(args, 0))
		b, _ := numberToInteger(argN(args, 1))
		return []Value{uint64(a) < uint64(b)}
	})
	reg("random", func(st *State, args []Value) []Value {
		rv := st.nextRand()
		switch len(args) {
		case 0:
			return []Value{float64(rv>>11) * (0.5 / float64(uint64(1)<<52))}
		case 1:
			up, _ := numberToInteger(args[0])
			if up == 0 {
				return []Value{int64(rv)}
			}
			if 1 > up {
				st.rtError("bad argument #1 to 'random' (interval is empty)")
			}
			p := st.project(rv, uint64(up)-1)
			return []Value{int64(p + 1)}
		case 2:
			low, _ := numberToInteger(args[0])
			up, _ := numberToInteger(args[1])
			if low > up {
				st.rtError("bad argument #1 to 'random' (interval is empty)")
			}
			p := st.project(rv, uint64(up)-uint64(low))
			return []Value{int64(uint64(low) + p)}
		}
		st.rtError("wrong number of arguments")
		return nil
	})
	reg("randomseed", func(st *State, args []Value) []Value {
		var n1, n2 uint64
		if len(args) == 0 {
			n1 = uint64(time.Now().UnixNano())
		} else {
			a, _ := numberToInteger(args[0])
			n1 = uint64(a)
			if len(args) > 1 {
				b, _ := numberToInteger(args[1])
				n2 = uint64(b)
			}
		}
		st.seedRand(n1, n2)
		return []Value{int64(n1), int64(n2)}
	})
	st.seedRand(uint64(time.Now().UnixNano()), 0)
	reg("atan", func(st *State, args []Value) []Value {
		y := num(st, args, 0)
		if len(args) >= 2 {
			return []Value{math.Atan2(y, num(st, args, 1))}
		}
		return []Value{math.Atan(y)}
	})
	reg("frexp", func(st *State, args []Value) []Value {
		frac, exp := math.Frexp(num(st, args, 0))
		return []Value{frac, int64(exp)}
	})
	reg("ldexp", func(st *State, args []Value) []Value {
		m := num(st, args, 0)
		e, _ := numberToInteger(argN(args, 1))
		return []Value{math.Ldexp(m, int(e))}
	})
	reg("deg", func(st *State, args []Value) []Value { return []Value{num(st, args, 0) * 180 / math.Pi} })
	reg("rad", func(st *State, args []Value) []Value { return []Value{num(st, args, 0) * math.Pi / 180} })
	for _, name := range []string{"sin", "cos", "tan", "asin", "acos", "exp", "log", "log10"} {
		fn := name
		reg(fn, func(st *State, args []Value) []Value {
			x := num(st, args, 0)
			switch fn {
			case "sin":
				return []Value{math.Sin(x)}
			case "cos":
				return []Value{math.Cos(x)}
			case "tan":
				return []Value{math.Tan(x)}
			case "asin":
				return []Value{math.Asin(x)}
			case "acos":
				return []Value{math.Acos(x)}
			case "exp":
				return []Value{math.Exp(x)}
			case "log":
				if b := argN(args, 1); b != nil {
					base, _ := numberToFloat(b)
					if base == 2 {
						return []Value{math.Log2(x)}
					} else if base == 10 {
						return []Value{math.Log10(x)}
					}
					return []Value{math.Log(x) / math.Log(base)}
				}
				return []Value{math.Log(x)}
			case "log10":
				return []Value{math.Log10(x)}
			}
			return nil
		})
	}
	st.globals.RawSet("math", t)
}

func mathMinMax(isMax bool) func(*State, []Value) []Value {
	return func(st *State, args []Value) []Value {
		if len(args) == 0 {
			st.rtError("bad argument #1 (value expected)")
		}
		coerce := func(v Value) Value {
			if n, ok := st.toNumber(v); ok {
				return n
			}
			return v
		}
		best := coerce(argN(args, 0))
		for _, raw := range args[1:] {
			v := coerce(raw)
			var better bool
			if isMax {
				better = st.lessThan(best, v)
			} else {
				better = st.lessThan(v, best)
			}
			if better {
				best = v
			}
		}
		return []Value{best}
	}
}

func floatToIntOrFloat(f float64) Value {
	if i, ok := floatToIntExact(f); ok {
		return i
	}
	return f
}

func mathToFloat(v Value) (float64, bool) {
	if f, ok := numberToFloat(v); ok {
		return f, true
	}
	if s, ok := v.(string); ok {
		if n, ok := parseNumber(strings.TrimSpace(s)); ok {
			return numberToFloat(n)
		}
	}
	return 0, false
}

func rotl64(x uint64, n uint) uint64 {
	return (x << n) | (x >> (64 - n))
}

func (st *State) nextRand() uint64 {
	s0, s1, s2, s3 := st.rngState[0], st.rngState[1], st.rngState[2], st.rngState[3]
	s2 ^= s0
	s3 ^= s1
	res := rotl64(s1*5, 7) * 9
	st.rngState[0] = s0 ^ s3
	st.rngState[1] = s1 ^ s2
	st.rngState[2] = s2 ^ (s1 << 17)
	st.rngState[3] = rotl64(s3, 45)
	return res
}

func (st *State) seedRand(n1, n2 uint64) {
	st.rngState = [4]uint64{n1, 0xff, n2, 0}
	for i := 0; i < 16; i++ {
		st.nextRand()
	}
}

func (st *State) project(ran, n uint64) uint64 {
	lim := n
	for sh := uint(1); lim&(lim+1) != 0; sh *= 2 {
		lim |= lim >> sh
	}
	for {
		ran &= lim
		if ran <= n {
			return ran
		}
		ran = st.nextRand()
	}
}
