package main

import (
	"os"
	"testing"
)

func TestGeneratedClientsAreCurrent(t *testing.T) {
	files, err := generate()
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range files {
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Errorf("%s is stale; run scripts/gen-clients.sh", path)
		}
	}
}
