package config

import (
	"strings"
	"testing"
)

func lookupFrom(m map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) { v, ok := m[name]; return v, ok }
}

func TestExpandReplacesReferences(t *testing.T) {
	got, err := Expand(`name: "web.${DOMAIN}" zone: "${DOMAIN}"`, lookupFrom(map[string]string{"DOMAIN": "example.com"}))
	if err != nil || got != `name: "web.example.com" zone: "example.com"` {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestExpandKeepsEscapedReference(t *testing.T) {
	got, err := Expand(`path: "$${HOME}"`, lookupFrom(nil))
	if err != nil || got != `path: "${HOME}"` {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestExpandNamesEveryUnsetVariable(t *testing.T) {
	_, err := Expand(`a: "${B}" b: "${A}" c: "${B}" d: "${SET}"`, lookupFrom(map[string]string{"SET": "x", "A": ""}))
	if err == nil || !strings.Contains(err.Error(), "A, B ") {
		t.Fatalf("got %v", err)
	}
}

func TestExpandEscapesQuotesAndRejectsLineBreaks(t *testing.T) {
	got, err := Expand(`a: "${Q}"`, lookupFrom(map[string]string{"Q": `x"y\z`}))
	if err != nil || got != `a: "x\"y\\z"` {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := Expand(`a: "${Q}"`, lookupFrom(map[string]string{"Q": "x\ny"})); err == nil {
		t.Fatal("expected an error for a line break")
	}
}

func TestExpandTouchesOnlyQuotedStrings(t *testing.T) {
	in := "# ${A} in a comment\nname: ${A}\nvalue: 'it${A}s'\nother: \"${A}\"\n"
	got, err := Expand(in, lookupFrom(map[string]string{"A": "x'y"}))
	want := "# ${A} in a comment\nname: ${A}\nvalue: 'itx\\'ys'\nother: \"x'y\"\n"
	if err != nil || got != want {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestExpandReadsBackEveryEncodedLiteral(t *testing.T) {
	none := lookupFrom(nil)
	for in, want := range map[string]string{
		`"run $${HOME:-/x} now"`:   `"run ${HOME:-/x} now"`,
		`"arn/$${aws:username}/*"`: `"arn/${aws:username}/*"`,
		`"empty $${} and $${1}"`:   `"empty ${} and ${1}"`,
		`"price ${$}5 and $5"`:     `"price $5 and $5"`,
		`"literal $$${X}"`:         `"literal $${X}"`,
		`"${$}${PRICE}"`:           `"$9"`,
	} {
		got, err := Expand(in, lookupFrom(map[string]string{"PRICE": "9"}))
		if err != nil || got != want {
			t.Errorf("%s: got %q, %v want %q", in, got, err, want)
		}
	}
	_ = none
}

func TestExpandKeepsDollarRunsBeforeAReference(t *testing.T) {
	got, err := Expand(`"${$}${$}${N}"`, lookupFrom(map[string]string{"N": "nv"}))
	if err != nil || got != `"$$nv"` {
		t.Fatalf("got %q, %v", got, err)
	}
}
