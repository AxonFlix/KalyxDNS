//go:build windows

package winnet

import (
	"os/exec"
	"syscall"
)

// configureHiddenCommand prevents console windows from flashing when the GUI
// build launches netsh, route, ipconfig, tasklist or PowerShell.
func configureHiddenCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000, // CREATE_NO_WINDOW
	}
}
