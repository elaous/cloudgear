package jsonx

import "testing"

func TestRoundTripKeepsLayout(t *testing.T) {
	in := "{\n  \"b\": [],\n  \"a\": {},\n  \"c\": [\n    1,\n    \"x\\n\",\n    null,\n    true,\n    {\n      \"d\": 2.5\n    }\n  ]\n}"
	v, err := Parse(in)
	if err != nil {
		t.Fatal(err)
	}
	if got := Marshal(v); got != in {
		t.Fatalf("got\n%s", got)
	}
}

func TestJavaScriptKeyOrder(t *testing.T) {
	v, _ := Parse(`{"b":1,"10":2,"a":3,"2":4,"b":5}`)
	want := "{\n  \"2\": 4,\n  \"10\": 2,\n  \"b\": 5,\n  \"a\": 3\n}"
	if got := Marshal(v); got != want {
		t.Fatalf("got\n%s", got)
	}
}

func TestParseErrors(t *testing.T) {
	for _, bad := range []string{`{`, `{"a":1} x`, `[1,]`, ``} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("Parse(%q) succeeded", bad)
		}
	}
}
