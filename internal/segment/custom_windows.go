//go:build windows

package segment

import (
	"context"
	"os/exec"
)

// shellCommand runs a command line through cmd.exe, which is what a Windows
// user's config will be written for.
func shellCommand(ctx context.Context, command string) *exec.Cmd {
	return exec.CommandContext(ctx, "cmd", "/c", command)
}

// killGroup kills the command. Windows has no process groups in the POSIX
// sense that os/exec exposes, so a spawned grandchild can outlive its parent;
// the deadline is still enforced for the renderer, because Wait returns after
// WaitDelay regardless of who is still holding the pipe.
func killGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return cmd.Process.Kill()
}
