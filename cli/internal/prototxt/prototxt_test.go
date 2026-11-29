package prototxt

import "testing"

func TestQuoteMatchesJSONStringify(t *testing.T) {
	cases := map[string]string{
		"plain":      `"plain"`,
		"a\"b\\c":    `"a\"b\\c"`,
		"l1\nl2\t\r": `"l1\nl2\t\r"`,
		"\x01\x1f":   `"\u0001\u001f"`,
		"é €":        `"é €"`,
		" ":          "\" \"",
		"\b\f":       `"\b\f"`,
	}
	for in, want := range cases {
		if got := Quote(in); got != want {
			t.Errorf("Quote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestRoundTrip(t *testing.T) {
	in := Message{
		{Name: "project", Value: String("p")},
		{Name: "function", Value: Message{{Name: "name", Value: String("a\nb")}, {Name: "memory_mb", Value: Number("256")}, {Name: "dry", Value: Bool(false)}}},
		{Name: "function", Value: Message{{Name: "path", Value: String("")}}},
	}
	text := Encode(in, []string{"hdr"})
	want := "# hdr\n\nproject: \"p\"\nfunction {\n  name: \"a\\nb\"\n  memory_mb: 256\n  dry: false\n}\nfunction {\n  path: \"\"\n}\n"
	if text != want {
		t.Fatalf("encode:\n%s\nwant:\n%s", text, want)
	}
	out, err := Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	if again := Encode(out, []string{"hdr"}); again != text {
		t.Fatalf("round trip differs:\n%s", again)
	}
}

func TestParseErrors(t *testing.T) {
	for _, bad := range []string{"a {", "a: \"x", "1: 2", "a: }"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("Parse(%q) succeeded", bad)
		}
	}
}

func TestUnquoteMatchesTypeScriptParser(t *testing.T) {
	cases := map[string]string{
		`"\x41\xe9"`:     "Aé",
		`"\351"`:         "é",
		`"\ud83d\ude00"`: "😀",
		`"a\nb\u00e9"`:   "a\nbé",
		`"'\""`:          "'\"",
	}
	for in, want := range cases {
		msg, err := Parse("a: " + in)
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if got := string(msg[0].Value.(String)); got != want {
			t.Errorf("%s = %q, want %q", in, got, want)
		}
	}
	if _, err := Parse("a: \"x\\\ny\""); err == nil {
		t.Error("backslash-newline accepted")
	}
}
