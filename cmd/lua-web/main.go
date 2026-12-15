package main

import (
	"fmt"
	"os"

	"openlua/lua"

	_ "openlua/extensions/lua_io"
	_ "openlua/extensions/lua_web"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: lua-web script.lua")
		os.Exit(1)
	}
	script := os.Args[1]
	src, err := os.ReadFile(script)
	if err != nil {
		fmt.Fprintf(os.Stderr, "lua-web: cannot open %s\n", script)
		os.Exit(1)
	}
	st := lua.NewState()
	st.OpenLibs()
	if err := st.DoFile(script, src); err != nil {
		if le, ok := err.(*lua.LuaError); ok {
			fmt.Fprintf(os.Stderr, "lua-web: %s\n", le.Error())
			tb := le.Traceback
			if tb == "" {
				tb = st.Traceback()
			}
			if tb != "" {
				fmt.Fprintln(os.Stderr, tb)
			}
		} else {
			fmt.Fprintf(os.Stderr, "lua-web: %v\n", err)
		}
		os.Exit(1)
	}
}
