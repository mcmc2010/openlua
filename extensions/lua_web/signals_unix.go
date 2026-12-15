//go:build unix

package luaweb

import (
	"os"
	"syscall"
)

func processSignals() []os.Signal {
	return []os.Signal{os.Interrupt, syscall.SIGTERM}
}
