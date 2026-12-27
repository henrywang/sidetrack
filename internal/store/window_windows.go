package store

import (
	"os/exec"
	"syscall"
)

// hideWindow keeps git from flashing a black window.
func hideWindow(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }
