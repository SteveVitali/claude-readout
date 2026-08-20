//go:build !windows

package segment

import (
	"context"
	"os/exec"
	"syscall"
)

// shellCommand runs a command line the way a user expects their own config to
// be run: through `sh -c`, so that quoting, pipes and `$VAR` mean what they
// mean everywhere else.
//
// Setpgid puts the command in its own process group, which is what makes the
// timeout enforceable against anything it spawns.
func shellCommand(ctx context.Context, command string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", command)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

// killGroup kills the command's whole process group. A shell that backgrounded
// something must not outlive its deadline through its children.
func killGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
		// The group may already be gone, or we may not be its leader after
		// all; either way the direct child still has to die.
		return cmd.Process.Kill()
	}
	return nil
}
