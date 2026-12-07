package debuglog

import (
	"bytes"
	"regexp"
	"testing"
)

func TestWriterGatedByEnv(t *testing.T) {
	for _, off := range []string{"", "0", "false", "no"} {
		t.Setenv("CG_DEBUG", off)
		if Writer(&bytes.Buffer{}) != nil {
			t.Fatalf("CG_DEBUG=%q enabled debugging", off)
		}
	}
	for _, on := range []string{"1", "true", "YES", "On"} {
		t.Setenv("CG_DEBUG", on)
		if Writer(&bytes.Buffer{}) == nil {
			t.Fatalf("CG_DEBUG=%q did not enable debugging", on)
		}
	}
}

func TestWriterLineFormat(t *testing.T) {
	t.Setenv("CG_DEBUG", "1")
	var buf bytes.Buffer
	Writer(&buf)("hello")
	if !regexp.MustCompile(`^\[cg:debug \d\d:\d\d:\d\d\.\d{3}\] cli: hello\n$`).MatchString(buf.String()) {
		t.Fatalf("line %q", buf.String())
	}
}
