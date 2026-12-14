//go:build windows

package luaio

import (
	"os"

	"openlua/lua"
)

func startPopen(command string, readMode bool) (*os.File, lua.ProcessHandle, error) {
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	cmd := lua.ShellCommand(command)
	cmd.Stderr = os.Stderr
	if readMode {
		cmd.Stdin = os.Stdin
		cmd.Stdout = pw
	} else {
		cmd.Stdout = os.Stdout
		cmd.Stdin = pr
	}
	if err := cmd.Start(); err != nil {
		pr.Close()
		pw.Close()
		return nil, nil, err
	}
	if readMode {
		pw.Close()
		return pr, cmd, nil
	}
	pr.Close()
	return pw, cmd, nil
}
