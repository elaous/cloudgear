package site

import (
	"errors"
	"fmt"
	"io"
	"os/exec"

	"github.com/elaous/cloudgear/cli/internal/shellcmd"
)

// Build runs a site build command through the shell in dir with env, streaming its output to out.
func Build(command, dir string, env []string, out io.Writer) error {
	fmt.Fprintf(out, "cloudgear: building site: %s\n", command)
	cmd := shellcmd.Command(command)
	cmd.Dir, cmd.Stdout, cmd.Stderr, cmd.Env = dir, out, out, env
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
