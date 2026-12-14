package main

import (
	"fmt"
	"os"
	"strings"

	"openlua/lua"

	// Backend-only standard library extension.  The Unity/native frontend
	// (cmd/libopenlua) deliberately does not import this package.
	_ "openlua/extensions/lua_io"
)

const versionBanner = "Lua 5.5.0  Copyright (C) 1994-2025 Lua.org, PUC-Rio"

func main() {
	args := os.Args[1:]
	st := lua.NewState()
	st.OpenLibs()

	var runChunks []string
	var script string
	var scriptArgs []string
	scriptIdx := -1
	i := 0
	for i < len(args) {
		a := args[i]
		switch {
		case a == "-v":
			fmt.Println(versionBanner)
			i++
			if i >= len(args) {
				return
			}
		case a == "-e":
			if i+1 >= len(args) {
				fatal("option '-e' needs argument")
			}
			runChunks = append(runChunks, args[i+1])
			i += 2
		case a == "-l":
			if i+1 >= len(args) {
				fatal("option '-l' needs argument")
			}
			runChunks = append(runChunks, "require("+lua.QuoteLua(args[i+1])+")")
			i += 2
		case a == "--":
			i++
			if i < len(args) {
				script = args[i]
				scriptIdx = i
				scriptArgs = args[i+1:]
			}
			i = len(args)
			break
		case strings.HasPrefix(a, "-") && a != "-":
			fatal("unrecognized option '%s'", a)
		default:
			script = a
			scriptIdx = i
			scriptArgs = args[i+1:]
			i = len(args)
		}
	}

	argt := lua.NewTable()
	if scriptIdx >= 0 {
		argt.RawSet(int64(0), script)
		for k, v := range scriptArgs {
			argt.RawSet(int64(k+1), v)
		}
		for k := 0; k < scriptIdx; k++ {
			argt.RawSet(int64(k-scriptIdx), args[k])
		}
	} else {
		for k, v := range args {
			argt.RawSet(int64(k+1), v)
		}
	}
	st.Globals().RawSet("arg", argt)

	for _, chunk := range runChunks {
		runString(st, "=(command line)", []byte(chunk))
	}
	if script != "" {
		runFile(st, script)
	}
	if script == "" && len(runChunks) == 0 && !hasFlag(args, "-v") {
		repl(st)
	}
}

func hasFlag(args []string, f string) bool {
	for _, a := range args {
		if a == f {
			return true
		}
	}
	return false
}

func fatal(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "lua: "+format+"\n", a...)
	os.Exit(1)
}

func reportError(st *lua.State, err any) {
	if le, ok := err.(*lua.LuaError); ok {
		fmt.Fprintf(os.Stderr, "lua: %s\n", le.Error())
		tb := le.Traceback
		if tb == "" {
			tb = st.Traceback()
		}
		if tb != "" {
			fmt.Fprintln(os.Stderr, tb)
		}
		return
	}
	fmt.Fprintf(os.Stderr, "lua: %v\n", err)
}

func runString(st *lua.State, name string, src []byte) {
	if err := st.DoString(name, src); err != nil {
		reportError(st, err)
		os.Exit(1)
	}
}

func runFile(st *lua.State, filename string) {
	src, err := os.ReadFile(filename)
	if err != nil {
		fatal("cannot open %s", filename)
	}
	if err := st.DoFile(filename, src); err != nil {
		reportError(st, err)
		os.Exit(1)
	}
}

func repl(st *lua.State) {
	fmt.Println(versionBanner)
	var buf strings.Builder
	for {
		if buf.Len() == 0 {
			fmt.Print("> ")
		} else {
			fmt.Print(">> ")
		}
		var line string
		if _, err := fmt.Scanln(&line); err != nil {
			return
		}
		buf.WriteString(line)
		buf.WriteByte('\n')
		err := st.DoString("=stdin", []byte(buf.String()))
		if err != nil {
			msg := err.Error()
			if strings.Contains(msg, "expected") && strings.Contains(msg, "<eof>") {
				continue
			}
			fmt.Println(msg)
			buf.Reset()
			continue
		}
		buf.Reset()
	}
}
