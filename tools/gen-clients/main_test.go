package main

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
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

func TestGeneratesOnlyTheNamedLanguages(t *testing.T) {
	files, err := generate("go")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		filepath.Join(root, "go/blob/internal/cloudgearblobv1/blob.go"),
		filepath.Join(root, "go/cdn/internal/cloudgearcdnv1/cdn.go"),
		filepath.Join(root, "go/dns/internal/cloudgeardnsv1/dns.go"),
		filepath.Join(root, "go/internal/cloudgearawsv1/aws.go"),
		filepath.Join(root, "go/internal/cloudgeargandiv1/dns.go"),
		filepath.Join(root, "go/internal/cloudgeargcpv1/cdn.go"),
		filepath.Join(root, "go/mail/internal/cloudgearmailv1/mail.go"),
		filepath.Join(root, "go/secrets/internal/cloudgearsecretsv1/secrets.go"),
		filepath.Join(root, "go/table/internal/cloudgeartablev1/table.go"),
	}
	if got := slices.Sorted(maps.Keys(files)); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if _, err := generate("rust"); err == nil {
		t.Error("rust has no client")
	}
}
