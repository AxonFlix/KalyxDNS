//go:build !windows

package winnet

import "os/exec"

func configureHiddenCommand(cmd *exec.Cmd) {}
