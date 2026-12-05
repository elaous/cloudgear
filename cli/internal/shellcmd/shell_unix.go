//go:build !windows

// Package shellcmd runs a command line through the platform's shell, as Node's `shell: true` does.
package shellcmd

import "os/exec"

// Command is a command that runs line through `sh -c`.
func Command(line string) *exec.Cmd { return exec.Command("sh", "-c", line) }
