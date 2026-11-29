package prototxt

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/configpb/cloudgear/config/v1"
	"google.golang.org/protobuf/encoding/prototext"
)

const oracleDir = "../../../tests/oracle"

// Every config the TypeScript generator wrote must survive parse and re-encode byte for byte,
// and must load into the generated message types.
func TestOracleConfigs(t *testing.T) {
	count := 0
	err := filepath.WalkDir(oracleDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".prototxt") {
			return err
		}
		count++
		t.Run(strings.TrimPrefix(path, oracleDir+"/"), func(t *testing.T) {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			text := string(raw)
			msg, err := Parse(text)
			if err != nil {
				t.Fatal(err)
			}
			var header []string
			for _, line := range strings.Split(text, "\n") {
				if !strings.HasPrefix(line, "# ") {
					break
				}
				header = append(header, strings.TrimPrefix(line, "# "))
			}
			if got := Encode(msg, header); got != text {
				t.Fatalf("re-encoded text differs from the golden")
			}
			var cfg configv1.Config
			if err := prototext.Unmarshal(raw, &cfg); err != nil {
				t.Fatalf("not a valid Config: %v", err)
			}
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if count == 0 {
		t.Fatal("no goldens found")
	}
}
