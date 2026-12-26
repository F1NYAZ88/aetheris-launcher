//go:build !windows

package launcher

import (
	"os"
	"os/exec"
	"syscall"
)

func requestStop(p *os.Process) {
	if p != nil {
		_ = p.Signal(syscall.SIGTERM)
	}
}

func detachProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
