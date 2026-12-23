//go:build !windows

package workspace

import (
	"os/exec"
	"syscall"
)

// killTree makes a timeout stop the check and every process it started.
func killTree(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
