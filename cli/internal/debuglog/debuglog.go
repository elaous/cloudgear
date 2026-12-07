// Package debuglog writes CG_DEBUG lines to stderr, matching pkg/debug.
package debuglog

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"time"
)

var truthy = regexp.MustCompile(`(?i)^(1|true|yes|on)$`)

// Enabled reads CG_DEBUG on every call.
func Enabled() bool { return truthy.MatchString(os.Getenv("CG_DEBUG")) }

// Writer returns a hook printing debug lines to w, or nil while CG_DEBUG is off.
func Writer(w io.Writer) func(string) {
	if !Enabled() {
		return nil
	}
	return func(message string) {
		fmt.Fprintf(w, "[cg:debug %s] cli: %s\n", time.Now().UTC().Format("15:04:05.000"), message)
	}
}

// Stderr is Writer bound to os.Stderr.
func Stderr() func(string) { return Writer(os.Stderr) }
