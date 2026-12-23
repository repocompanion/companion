//go:build windows

package gitx

import (
	"os/exec"
)

func configureCommand(cmd *exec.Cmd) {
	cmd.WaitDelay = gitWaitDelay
}
