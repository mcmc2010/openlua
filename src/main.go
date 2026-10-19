package main

import (
	"fmt"
	"os"
	"strings"
)

const versionBanner = "Lua 5.5.0  Copyright (C) 1994-2025 Lua.org, PUC-Rio"

func main() {
	args := os.Args[1:]
	st := NewState()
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
				fatal(st, "option '-e' needs argument")
			}
			runChunks = append(runChunks, args[i+1])
			i += 2
		case a == "-l":
			if i+1 >= len(args) {
				fatal(st, "option '-l' needs argument")
			}
			runChunks = append(runChunks, "require("+quoteLua(args[i+1])+")")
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
			fatal(st, "unrecognized option '%s'", a)
		default:
			script = a
			scriptIdx = i
			scriptArgs = args[i+1:]
			i = len(args)
		}
	}

	// arg table
	argt := NewTable()
	if scriptIdx >= 0 {
		argt.RawSet(int64(0), script)
		for k, v := range scriptArgs {
			argt.RawSet(int64(k+1), v)
		}
		// negative indices: options/executable
		for k := 0; k < scriptIdx; k++ {
			argt.RawSet(int64(k-scriptIdx), args[k])
		}
	} else {
		for k, v := range args {
			argt.RawSet(int64(k+1), v)
		}
	}
	st.globals.RawSet("arg", argt)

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

func fatal(st *State, format string, a ...any) {
	fmt.Fprintf(os.Stderr, "lua: "+format+"\n", a...)
	os.Exit(1)
}

func reportError(st *State, err any) {
	if le, ok := err.(*LuaError); ok {
		msg := le.Error()
		fmt.Fprintf(os.Stderr, "lua: %s\n", msg)
		tb := le.Traceback
		if tb == "" {
			tb = st.traceback()
		}
		if tb != "" {
			fmt.Fprintln(os.Stderr, tb)
		}
		return
	}
	fmt.Fprintf(os.Stderr, "lua: %v\n", err)
}

func runString(st *State, name string, src []byte) {
	block, err := Parse(name, src)
	if err != nil {
		reportError(st, err)
		os.Exit(1)
	}
	cl := st.newClosure(&FuncProto{Body: block, IsVararg: true, Name: "main chunk", Chunk: name, UpvalNames: block.UpvalNames, LastLine: block.LastLine}, (&Env{}).bind("_ENV", st.globals))
	func() {
		defer func() {
			if r := recover(); r != nil {
				reportError(st, r)
				os.Exit(1)
			}
		}()
		st.callClosure(cl, nil)
	}()
}

func runFile(st *State, filename string) {
	src, err := os.ReadFile(filename)
	if err != nil {
		fatal(st, "cannot open %s", filename)
	}
	block, perr := Parse("@"+filename, src)
	if perr != nil {
		reportError(st, perr)
		os.Exit(1)
	}
	cl := st.newClosure(&FuncProto{Body: block, IsVararg: true, Name: "main chunk", Chunk: "@" + filename, UpvalNames: block.UpvalNames, LastLine: block.LastLine, Source: block.Source}, (&Env{}).bind("_ENV", st.globals))
	defer func() {
		if r := recover(); r != nil {
			reportError(st, r)
			os.Exit(1)
		}
	}()
	st.callClosure(cl, nil)
}

func repl(st *State) {
	fmt.Println(versionBanner)
	// Minimal line-based REPL (no readline): evaluate lines beginning with '='.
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
		block, err := Parse("=stdin", []byte(buf.String()))
		if err != nil {
			// try completing multi-line constructs
			msg := err.(*LuaError).Error()
			if strings.Contains(msg, "expected") && (strings.Contains(msg, "<eof>")) {
				continue
			}
			fmt.Println(msg)
			buf.Reset()
			continue
		}
		runBlockSafe(st, block)
		buf.Reset()
	}
}

func runBlockSafe(st *State, block *Block) {
	defer func() {
		if r := recover(); r != nil {
			reportError(st, r)
		}
	}()
	cl := st.newClosure(&FuncProto{Body: block, IsVararg: true, Name: "REPL", Chunk: "=stdin", UpvalNames: block.UpvalNames, LastLine: block.LastLine, Source: block.Source}, (&Env{}).bind("_ENV", st.globals))
	st.callClosure(cl, nil)
}
