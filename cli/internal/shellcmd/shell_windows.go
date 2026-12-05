//go:build windows

// Package shellcmd runs a command line through the platform's shell, as Node's `shell: true` does.
package shellcmd

import (
	"os/exec"
	"syscall"
)

// Command is a command that runs line through `cmd.exe /d /s /c "line"`. CmdLine is the whole command line, program name
// included, and the line is passed as it is, because Go's argument quoting is not the quoting cmd.exe reads.
func Command(line string) *exec.Cmd {
	cmd := exec.Command("cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /d /s /c "` + line + `"`}
	return cmd
}
