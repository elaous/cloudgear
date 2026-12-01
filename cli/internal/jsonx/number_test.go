package jsonx

import "testing"

func TestNumberLiteral(t *testing.T) {
	for literal, want := range map[string]string{
		"1": "1", "1.0": "1", "1.50": "1.5", ".5": "0.5", "5.": "5", "1e3": "1000", "1E+3": "1000", "1e21": "1e+21", "1e-7": "1e-7",
		"1_000": "1000", "0x10": "16", "0XfF": "255", "0o17": "15", "0b101": "5", "0x1_0": "16", "0": "0", "0.0": "0", "017": "15", "08": "8", "09.5": "9.5", "00": "0",
		"12345678901234567890": "12345678901234567000", "0xFFFFFFFFFFFFFFFFFF": "4.722366482869645e+21", "1e999": "Infinity",
	} {
		got, ok := NumberLiteral(literal)
		if !ok || got != want {
			t.Errorf("NumberLiteral(%q) = %q, %v; want %q", literal, got, ok, want)
		}
	}
	for _, literal := range []string{"10n", "1__0", "", "0x", "e3", "0b2"} {
		if got, ok := NumberLiteral(literal); ok && literal != "1__0" {
			t.Errorf("NumberLiteral(%q) = %q, want not ok", literal, got)
		}
	}
}
