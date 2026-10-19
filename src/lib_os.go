package main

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
	reg("time", func(st *State, args []Value) []Value {
		if len(args) == 0 || args[0] == nil {
			return []Value{time.Now().Unix()}
		}
		tbl, ok := args[0].(*Table)
		if !ok {
			st.rtError("bad argument #1 to 'time' (table expected)")
		}
		get := func(name string) int {
			if v, ok := numberToInteger(tbl.RawGet(name)); ok {
				return int(v)
			}
			return 0
		}
		tm := time.Date(get("year"), time.Month(get("month")), get("day"),
			get("hour"), get("min"), get("sec"), 0, time.Local)
		return []Value{tm.Unix()}
	})
	reg("date", func(st *State, args []Value) []Value {
		format := "%c"
		if s, ok := argN(args, 0).(string); ok {
			format = s
		}
		var sec int64 = time.Now().Unix()
		if v := argN(args, 1); v != nil {
			sec, _ = numberToInteger(v)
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
			tt.RawSet("isdst", false)
			return []Value{tt}
		}
		return []Value{strftime(tm, format)}
	})
	reg("clock", func(st *State, args []Value) []Value {
		return []Value{float64(time.Now().UnixNano()) / 1e9}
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
			return []Value{nil, err.Error()}
		}
		return []Value{true}
	})
	reg("rename", func(st *State, args []Value) []Value {
		old := strArg(st, args, 0)
		new := strArg(st, args, 1)
		if err := os.Rename(old, new); err != nil {
			return []Value{nil, err.Error()}
		}
		return []Value{true}
	})
	reg("difftime", func(st *State, args []Value) []Value {
		a, _ := numberToInteger(argN(args, 0))
		b, _ := numberToInteger(argN(args, 1))
		return []Value{float64(a - b)}
	})
	reg("exit", func(st *State, args []Value) []Value {
		code := 0
		if v := argN(args, 0); v != nil {
			i, _ := numberToInteger(v)
			code = int(i)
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
	t.RawSet("time", t.RawGet("time"))
	st.globals.RawSet("os", t)
}

func strftime(tm time.Time, format string) string {
	var b strings.Builder
	for i := 0; i < len(format); i++ {
		if format[i] != '%' || i+1 >= len(format) {
			b.WriteByte(format[i])
			continue
		}
		i++
		switch format[i] {
		case 'Y':
			b.WriteString(strconv.Itoa(tm.Year()))
		case 'y':
			b.WriteString(strconv.Itoa(tm.Year() % 100))
		case 'm':
			b.WriteString(pad2(int(tm.Month())))
		case 'd':
			b.WriteString(pad2(tm.Day()))
		case 'H':
			b.WriteString(pad2(tm.Hour()))
		case 'M':
			b.WriteString(pad2(tm.Minute()))
		case 'S':
			b.WriteString(pad2(tm.Second()))
		case 'j':
			b.WriteString(pad3(tm.YearDay()))
		case 'w':
			b.WriteString(strconv.Itoa(int(tm.Weekday())))
		case 'A':
			b.WriteString(tm.Weekday().String())
		case 'a':
			b.WriteString(tm.Weekday().String()[:3])
		case 'B':
			b.WriteString(tm.Month().String())
		case 'b', 'h':
			b.WriteString(tm.Month().String()[:3])
		case 'p':
			if tm.Hour() < 12 {
				b.WriteString("AM")
			} else {
				b.WriteString("PM")
			}
		case 'c':
			b.WriteString(tm.Format("Mon Jan  2 15:04:05 2006"))
		case 'x':
			b.WriteString(tm.Format("01/02/06"))
		case 'X':
			b.WriteString(tm.Format("15:04:05"))
		case 'Z':
			b.WriteString(tm.Format("MST"))
		case '%':
			b.WriteByte('%')
		default:
			b.WriteByte('%')
			b.WriteByte(format[i])
		}
	}
	return b.String()
}

func pad2(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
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
