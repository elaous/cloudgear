package functions

import "testing"

func TestWithArtifactIsChecked(t *testing.T) {
	if _, err := New("aws", WithArtifact("build/app.zip", WithArchitecture("arm64"), WithFunctionName("api"))); err != nil {
		t.Fatal(err)
	}
	if _, err := New("gcp", WithArtifact("build/src.zip", WithRuntime("go127"), WithEntryPoint("api_handler"))); err != nil {
		t.Fatal(err)
	}
	for _, option := range []RouterOption{
		WithArtifact(""),
		WithArtifact("a.zip", WithArchitecture("riscv")),
		WithArtifact("a.zip", WithFunctionName("1bad")),
		WithArtifact("a.zip", WithRuntime("python313")),
		WithArtifact("a.zip", WithEntryPoint("not-an-identifier")),
	} {
		if _, err := New("aws", option); err == nil {
			t.Fatal("an invalid artifact was accepted")
		}
	}
}
