package workspace

import (
	"os/exec"
	"strconv"
)

// killTree makes a timeout stop the check and every process it started.
func killTree(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
		return cmd.Process.Kill()
	}
}
