package cdn

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type objectPathCase struct {
	In    string `json:"in"`
	Out   string `json:"out"`
	Error string `json:"error"`
}

func TestConformanceObjectPath(t *testing.T) {
	data, err := os.ReadFile("../../tests/conformance/cdn.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		ObjectPath []objectPathCase `json:"objectPath"`
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases.ObjectPath) == 0 {
		t.Fatal("fixture section objectPath is missing or empty")
	}
	for _, c := range cases.ObjectPath {
		t.Run(c.In, func(t *testing.T) {
			got, err := objectPath(c.In)
			if c.Error != "" {
				if err == nil || !strings.Contains(err.Error(), c.Error) {
					t.Fatalf("want error %q, got %q %v", c.Error, got, err)
				}
				return
			}
			if err != nil || got != c.Out {
				t.Fatalf("want %q, got %q %v", c.Out, got, err)
			}
		})
	}
}
