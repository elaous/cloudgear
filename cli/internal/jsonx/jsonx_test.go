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

func TestFormatNumberMatchesJavaScript(t *testing.T) {
	cases := map[string]string{
		"1.0": "1", "1e2": "100", "-0": "0", "12345678901234567890": "12345678901234567000", "1E21": "1e+21",
		"1e-7": "1e-7", "0.000001": "0.000001", "0.50": "0.5", "123.456": "123.456", "1e400": "Infinity",
		"1.5e300": "1.5e+300", "100": "100", "2.5": "2.5", "-12.5e-8": "-1.25e-7", "999999999999999900000": "999999999999999900000",
	}
	for in, want := range cases {
		if got := FormatNumber(in); got != want {
			t.Errorf("FormatNumber(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestSetKeepsJavaScriptOrder(t *testing.T) {
	var o Object
	o = o.Set("b", Null{}).Set("10", Null{}).Set("2", Null{})
	if o[0].Key != "2" || o[1].Key != "10" || o[2].Key != "b" {
		t.Fatalf("%v", o)
	}
}

func TestMarshalCompact(t *testing.T) {
	v, _ := Parse(`{"a": [1, {"b": "x"}], "c": {}, "d": []}`)
	if got := MarshalCompact(v); got != `{"a":[1,{"b":"x"}],"c":{},"d":[]}` {
		t.Fatal(got)
	}
}
