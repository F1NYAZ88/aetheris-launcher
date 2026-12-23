//go:build !windows

package launcher

import (
	"os"
	"syscall"
)

func requestStop(p *os.Process) { _ = p.Signal(syscall.SIGTERM) }
