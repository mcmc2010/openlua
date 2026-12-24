package lua

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Runtime value types in addition to the primitives handled in errors.go.

type Userdata struct {
	Data       any
	Meta       *Table
	Light      bool
	UserValues []Value
}

type GoFunction struct {
	Name   string
	Fn     func(st *State, args []Value) []Value
	Upvals []*Value
}

type Closure struct {
	Proto   *FuncProto
	Env     *Env
	Upvals  []*Value
	UpNames []string
	Name    string
}

type Coroutine struct {
	impl *coroutineImpl
}

func typeName(v Value) string {
	switch v.(type) {
	case nil:
		return "nil"
	case bool:
		return "boolean"
	case int64, float64:
		return "number"
	case string:
		return "string"
	case *Table:
		return "table"
	case *Closure, *GoFunction:
		return "function"
	case *Userdata:
		return "userdata"
	case *Coroutine:
		return "thread"
	case *varargTableBox:
		return "table"
	}
	return "userdata"
}

// floatToIntExact converts f to an integer when it has an exact integer value
// that fits in int64 (luaV_flttointeger with F2Ieq).
func floatToIntExact(f float64) (int64, bool) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	// -2^63 is representable; 2^63 is not a valid int64 and rounding makes
	// float64(MaxInt64) == 2^63, so check the bounds before converting.
	if f < -9223372036854775808.0 || f >= 9223372036854775808.0 {
		return 0, false
	}
	i := int64(f)
	if float64(i) != f {
		return 0, false
	}
	return i, true
}

func numberToInteger(v Value) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case float64:
		return floatToIntExact(n)
	}
	return 0, false
}

func numberToFloat(v Value) (float64, bool) {
	switch n := v.(type) {
	case int64:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

// floatToString follows luaO_tostring: "%.14g" plus ".0" when the result
// would otherwise look like an integer.
func floatToString(f float64) string {
	if math.IsInf(f, 1) {
		return "inf"
	}
	if math.IsInf(f, -1) {
		return "-inf"
	}
	if math.IsNaN(f) {
		return "nan"
	}
	// Lua 5.5: try %.14g, read it back; if that changes the value, use
	// %.17g (luaO_tostringbuff).
	s := strconv.FormatFloat(f, 'g', 14, 64)
	if back, err := strconv.ParseFloat(s, 64); err != nil || back != f {
		s = strconv.FormatFloat(f, 'g', 17, 64)
	}
	if !strings.ContainsAny(s, ".eE") && !strings.ContainsAny(s, "in") {
		s += ".0"
	}
	return s
}

func numberToString(v Value) string {
	switch n := v.(type) {
	case int64:
		return strconv.FormatInt(n, 10)
	case float64:
		return floatToString(n)
	}
	return fmt.Sprintf("%v", v)
}
