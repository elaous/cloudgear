package site

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
)

// Build runs a site build command through the shell in dir, streaming its output to out.
func Build(command, dir string, out io.Writer) error {
	fmt.Fprintf(out, "cloudgear: building site: %s\n", command)
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/C", command)
	} else {
		cmd = exec.Command("sh", "-c", command)
	}
	cmd.Dir, cmd.Stdout, cmd.Stderr, cmd.Env = dir, out, out, os.Environ()
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &exit):
		if status := exit.ExitCode(); status >= 0 {
			return fmt.Errorf("site build failed (exit %d): %s", status, command)
		}
		return fmt.Errorf("site build failed (%s): %s", exit.ProcessState.String(), command)
	}
	return fmt.Errorf("site build could not start: %s: %w", command, err)
}
