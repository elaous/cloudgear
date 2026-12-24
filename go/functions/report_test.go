package functions

import (
	"bytes"
	"errors"
	"log"
	"os"
	"strings"
	"testing"
)

func TestLogFailureKeepsNoValue(t *testing.T) {
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	logFailure("CG-002", errors.New(`no row for maria@example.com with card "4111 1111"`))
	line := out.String()
	for _, leak := range []string{"maria", "4111"} {
		if strings.Contains(line, leak) {
			t.Errorf("%q is in %q", leak, line)
		}
	}
	for _, want := range []string{"CG-002 cloudgear: handler error", "<email>", "report_test.go:"} {
		if !strings.Contains(line, want) {
			t.Errorf("%q is not in %q", want, line)
		}
	}
}
