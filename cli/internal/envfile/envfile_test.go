package envfile

import (
	"reflect"
	"testing"
)

func TestParseOrderedListsKeysInFirstSeenOrder(t *testing.T) {
	values, keys, err := ParseOrdered("Z=1\nA=2\nZ=3\nM=4\n", ".env")
	if err != nil || !reflect.DeepEqual(keys, []string{"Z", "A", "M"}) || values["Z"] != "3" {
		t.Fatalf("%v %v %v", values, keys, err)
	}
}

func TestParse(t *testing.T) {
	text := "\ufeff# comment\nA=1\nexport B = two words # note\nC=\"line\\none\"\nD='raw \\n'\nE=\"multi\nline\" # tail\nF=\n"
	got, err := Parse(text, ".env")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"A": "1", "B": "two words", "C": "line\none", "D": "raw \\n", "E": "multi\nline", "F": ""}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v", got)
	}
}

func TestParseErrorsNameTheLineAndNeverTheValue(t *testing.T) {
	for text, want := range map[string]string{
		"A=1\nnot a pair secret": ".env:2: expected KEY=value",
		"A=\"open":               ".env:1: the quoted value of A is never closed",
		"A=\"x\" trailing":       ".env:1: unexpected text after the quoted value of A",
		"A=1\r\nB=2\rC=3":        ".env:2: expected KEY=value",
		"1BAD=2":                 ".env:1: expected KEY=value",
	} {
		_, err := Parse(text, ".env")
		if err == nil || err.Error() != want {
			t.Errorf("%q: got %v, want %s", text, err, want)
		}
	}
}
