//go:build js

package luaio

import (
	"errors"
	"os"

	"openlua/lua"
)

func startPopen(command string, readMode bool) (*os.File, lua.ProcessHandle, error) {
	return nil, nil, errors.New("io.popen is not supported in this environment")
}
