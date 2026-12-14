//go:build ios

package luaio

import (
	"errors"
	"os"

	"openlua/lua"
)

func startPopen(command string, readMode bool) (*os.File, lua.ProcessHandle, error) {
	return nil, nil, errors.New("io.popen is not supported on iOS")
}
