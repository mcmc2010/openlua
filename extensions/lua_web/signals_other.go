//go:build !unix

package luaweb

import "os"

func processSignals() []os.Signal {
	return []os.Signal{os.Interrupt}
}
