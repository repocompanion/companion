//go:build unix

package gitx

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

func configureCommand(cmd *exec.Cmd) {
	cmd.WaitDelay = gitWaitDelay
	// Interactive commands stay in the foreground process group so Git can
	// prompt through /dev/tty (SSH passphrases, credential helpers). The
	// terminal delivers Ctrl-C to that whole group already.
	if isTerminal(os.Stdin) && isTerminal(os.Stdout) {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		// Kill the whole group: git spawns ssh, git-remote-https and other
		// helpers that would otherwise outlive a cancelled command.
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
