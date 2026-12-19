package prototxt

import "testing"

func TestEncodeEscapesLiteralDollarBracesAndKeepsReferences(t *testing.T) {
	m := Message{
		{Name: "literal", Value: String("run ${HOME} and $${X} and $5")},
		{Name: "ref", Value: String("web." + RefOpen + "DOMAIN" + RefClose)},
	}
	want := "literal: \"run $${HOME} and $$${X} and $5\"\nref: \"web.${DOMAIN}\"\n"
	if got := Encode(m, nil); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}
