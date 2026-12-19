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

func TestConfigTextRoundTripsEveryRunOfDollars(t *testing.T) {
	for _, in := range []string{"$$" + RefOpen + "N" + RefClose, "$$$" + RefOpen + "N" + RefClose + "$", "$${", "$$${x}", "a$" + RefOpen + "N" + RefClose + "${b}"} {
		text := ConfigText(in)
		if back := FromConfigText(text); back != in {
			t.Errorf("%q -> %q -> %q", in, text, back)
		}
	}
}
