package lua

import (
	"os"
	"strconv"
	"strings"
	"time"
)

func (st *State) openOS() {
	t := NewTable()
	reg := func(name string, fn func(*State, []Value) []Value) {
		t.RawSet(name, &GoFunction{Name: name, Fn: fn})
	}
	reg("clock", func(st *State, args []Value) []Value {
		return []Value{cpuSeconds()}
	})
	reg("time", func(st *State, args []Value) []Value {
		if len(args) == 0 || args[0] == nil {
			return []Value{time.Now().Unix()}
		}
		tbl, ok := args[0].(*Table)
		if !ok {
			st.rtError("bad argument #1 to 'os.time' (table expected, got %s)", st.typeNameOf(args[0]))
		}
		get := func(name string, def int) int {
			v := tbl.RawGet(name)
			if v == nil {
				if def < 0 {
					st.rtError("field '%s' missing in date table", name)
				}
				return def
			}
			i, ok := numberToInteger(v)
			if !ok {
				st.rtError("field '%s' is not an integer", name)
			}
			return int(i)
		}
		year := get("year", -1)
		month := get("month", -1)
		day := get("day", -1)
		hour := get("hour", 12)
		min := get("min", 0)
		sec := get("sec", 0)
		tm := time.Date(year, time.Month(month), day, hour, min, sec, 0, time.Local)
		// Lua normalizes the table in place (mktime updates struct tm).
		tbl.RawSet("year", int64(tm.Year()))
		tbl.RawSet("month", int64(tm.Month()))
		tbl.RawSet("day", int64(tm.Day()))
		tbl.RawSet("hour", int64(tm.Hour()))
		tbl.RawSet("min", int64(tm.Minute()))
		tbl.RawSet("sec", int64(tm.Second()))
		tbl.RawSet("wday", int64(tm.Weekday())+1)
		tbl.RawSet("yday", int64(tm.YearDay()))
		tbl.RawSet("isdst", tm.IsDST())
		return []Value{tm.Unix()}
	})
	reg("date", func(st *State, args []Value) []Value {
		format := "%c"
		if v := argN(args, 0); v != nil {
			switch x := v.(type) {
			case string:
				format = x
			case int64:
				format = strconv.FormatInt(x, 10)
			case float64:
				format = floatToString(x)
			default:
				st.rtError("bad argument #1 to 'os.date' (string expected, got %s)", st.typeNameOf(v))
			}
		}
		var sec int64 = time.Now().Unix()
		if v := argN(args, 1); v != nil {
			n, ok := numberToInteger(v)
			if !ok {
				st.rtError("bad argument #2 to 'os.date' (number has no integer representation)")
			}
			sec = n
		}
		utc := strings.HasPrefix(format, "!")
		if utc {
			format = format[1:]
		}
		loc := time.Local
		if utc {
			loc = time.UTC
		}
		tm := time.Unix(sec, 0).In(loc)
		if format == "*t" {
			tt := NewTable()
			tt.RawSet("year", int64(tm.Year()))
			tt.RawSet("month", int64(tm.Month()))
			tt.RawSet("day", int64(tm.Day()))
			tt.RawSet("hour", int64(tm.Hour()))
			tt.RawSet("min", int64(tm.Minute()))
			tt.RawSet("sec", int64(tm.Second()))
			tt.RawSet("wday", int64(tm.Weekday())+1)
			tt.RawSet("yday", int64(tm.YearDay()))
			tt.RawSet("isdst", tm.IsDST())
			return []Value{tt}
		}
		out, bad, ok := formatTime(tm, format)
		if !ok {
			st.rtError("bad argument #1 to 'os.date' (invalid conversion specifier '%%%s')", bad)
		}
		return []Value{out}
	})
	reg("execute", func(st *State, args []Value) []Value {
		return st.osExecute(args)
	})
	reg("getenv", func(st *State, args []Value) []Value {
		name := strArg(st, args, 0)
		if v, ok := os.LookupEnv(name); ok {
			return []Value{v}
		}
		return []Value{nil}
	})
	reg("tmpname", func(st *State, args []Value) []Value {
		f, err := os.CreateTemp("", "lua_*")
		if err != nil {
			st.rtError("unable to generate a unique filename")
		}
		name := f.Name()
		f.Close()
		return []Value{name}
	})
	reg("remove", func(st *State, args []Value) []Value {
		name := strArg(st, args, 0)
		if err := os.Remove(name); err != nil {
			return []Value{nil, name + ": " + fileErrorMessage(err), fileErrno(err)}
		}
		return []Value{true}
	})
	reg("rename", func(st *State, args []Value) []Value {
		old := strArg(st, args, 0)
		new := strArg(st, args, 1)
		if err := os.Rename(old, new); err != nil {
			return []Value{nil, fileErrorMessage(err), fileErrno(err)}
		}
		return []Value{true}
	})
	reg("difftime", func(st *State, args []Value) []Value {
		a, ok := numberToInteger(argN(args, 0))
		if !ok {
			st.rtError("bad argument #1 to 'os.difftime' (number expected, got %s)", st.typeNameOf(argN(args, 0)))
		}
		b, ok := numberToInteger(argN(args, 1))
		if !ok {
			st.rtError("bad argument #2 to 'os.difftime' (number expected, got %s)", st.typeNameOf(argN(args, 1)))
		}
		return []Value{float64(a - b)}
	})
	reg("exit", func(st *State, args []Value) []Value {
		code := 0
		if v := argN(args, 0); v != nil {
			if b, ok := v.(bool); ok {
				if !b {
					code = 1
				}
			} else {
				i, ok := numberToInteger(v)
				if !ok {
					st.rtError("bad argument #1 to 'os.exit' (number expected, got %s)", st.typeNameOf(v))
				}
				code = int(i)
			}
		}
		os.Exit(code)
		return nil
	})
	reg("setlocale", func(st *State, args []Value) []Value {
		if argN(args, 0) == nil {
			return []Value{"C"}
		}
		name := strArg(st, args, 0)
		switch name {
		case "", "C", "POSIX", "en_US", "en_US.UTF-8":
			st.decComma = false
			return []Value{name}
		case "pt_BR":
			st.decComma = true
			return []Value{name}
		}
		return []Value{nil}
	})
	st.globals.RawSet("os", t)
}

// strftimeOptions is LUA_STRFTIMEOPTIONS from loslib.c.  Lua validates every
// conversion before handing it to the platform's strftime.
const strftimeOptions = "aAbBcCdDeFgGhHIjmMnprRStTuUVwWxXyYzZ%"

func validStrftimeOption(c byte) bool {
	return strings.IndexByte(strftimeOptions, c) >= 0
}

func validModifiedOption(mod, c byte) bool {
	if mod == 'E' {
		return strings.IndexByte("cCxXyY", c) >= 0
	}
	return strings.IndexByte("deHImMSuUVwWy", c) >= 0
}

// formatTime implements the C-locale subset of strftime used by os.date,
// including Lua's validation of conversion specifiers.  It returns the
// offending specifier when the format is invalid.
func formatTime(tm time.Time, format string) (string, string, bool) {
	var b strings.Builder
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			b.WriteByte(format[i])
			continue
		}
		i++
		if i >= len(format) {
			return "", "", false
		}
		start := i
		mod := byte(0)
		if format[i] == 'E' || format[i] == 'O' {
			mod = format[i]
			i++
			if i >= len(format) {
				return "", string(format[start:]), false
			}
		}
		c := format[i]
		if mod != 0 {
			if !validModifiedOption(mod, c) {
				return "", string(format[start : i+1]), false
			}
		} else if !validStrftimeOption(c) {
			return "", string(c), false
		}
		b.WriteString(formatOne(tm, c))
	}
	return b.String(), "", true
}

func formatOne(tm time.Time, c byte) string {
	switch c {
	case 'a':
		return tm.Weekday().String()[:3]
	case 'A':
		return tm.Weekday().String()
	case 'b', 'h':
		return tm.Month().String()[:3]
	case 'B':
		return tm.Month().String()
	case 'c':
		return tm.Format(time.ANSIC)
	case 'C':
		return pad2(tm.Year() / 100)
	case 'd':
		return pad2(tm.Day())
	case 'D':
		return pad2(int(tm.Month())) + "/" + pad2(tm.Day()) + "/" + pad2(tm.Year()%100)
	case 'e':
		return padSpace2(tm.Day())
	case 'F':
		return strconv.Itoa(tm.Year()) + "-" + pad2(int(tm.Month())) + "-" + pad2(tm.Day())
	case 'g':
		y, _ := tm.ISOWeek()
		return pad2(y % 100)
	case 'G':
		y, _ := tm.ISOWeek()
		return strconv.Itoa(y)
	case 'H':
		return pad2(tm.Hour())
	case 'I':
		h := tm.Hour() % 12
		if h == 0 {
			h = 12
		}
		return pad2(h)
	case 'j':
		return pad3(tm.YearDay())
	case 'm':
		return pad2(int(tm.Month()))
	case 'M':
		return pad2(tm.Minute())
	case 'n':
		return "\n"
	case 'p':
		if tm.Hour() < 12 {
			return "AM"
		}
		return "PM"
	case 'r':
		return formatOne(tm, 'I') + ":" + pad2(tm.Minute()) + ":" + pad2(tm.Second()) + " " + formatOne(tm, 'p')
	case 'R':
		return pad2(tm.Hour()) + ":" + pad2(tm.Minute())
	case 'S':
		return pad2(tm.Second())
	case 't':
		return "\t"
	case 'T':
		return formatOne(tm, 'H') + ":" + pad2(tm.Minute()) + ":" + pad2(tm.Second())
	case 'u':
		w := int(tm.Weekday())
		if w == 0 {
			w = 7
		}
		return strconv.Itoa(w)
	case 'U':
		return pad2(weekNumber(tm, false))
	case 'V':
		_, w := tm.ISOWeek()
		return pad2(w)
	case 'w':
		return strconv.Itoa(int(tm.Weekday()))
	case 'W':
		return pad2(weekNumber(tm, true))
	case 'x':
		return pad2(int(tm.Month())) + "/" + pad2(tm.Day()) + "/" + pad2(tm.Year()%100)
	case 'X':
		return formatOne(tm, 'H') + ":" + pad2(tm.Minute()) + ":" + pad2(tm.Second())
	case 'y':
		return pad2(tm.Year() % 100)
	case 'Y':
		return strconv.Itoa(tm.Year())
	case 'z':
		return tm.Format("-0700")
	case 'Z':
		return tm.Format("MST")
	case '%':
		return "%"
	}
	return ""
}

// weekNumber implements %U (Sunday first) and %W (Monday first).
func weekNumber(tm time.Time, mondayFirst bool) int {
	yday := tm.YearDay() - 1
	wday := int(tm.Weekday())
	if mondayFirst {
		wday = (wday + 6) % 7
	}
	return (yday + 7 - wday) / 7
}

func pad2(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

func padSpace2(n int) string {
	if n < 10 {
		return " " + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

func pad3(n int) string {
	s := strconv.Itoa(n)
	for len(s) < 3 {
		s = "0" + s
	}
	return s
}
