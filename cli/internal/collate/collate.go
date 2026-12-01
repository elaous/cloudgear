// Package collate approximates String.prototype.localeCompare for the text cloudgear sorts: ASCII only.
package collate

import "strings"

// order is the root collation's order of ASCII punctuation, which sorts before digits and letters.
const order = " _-,;:!?.'\"()[]{}@*/\\&#%`^+<=>|~$0123456789abcdefghijklmnopqrstuvwxyz"

func weights(s string) ([]int, bool) {
	out := make([]int, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		w := strings.IndexByte(order, c)
		if w < 0 {
			return nil, false
		}
		out = append(out, w)
	}
	return out, true
}

// Supported says Compare orders s like ICU does: it has only ASCII characters the port knows.
func Supported(s string) bool {
	_, ok := weights(s)
	return ok
}

// Compare is a.localeCompare(b) for supported text: letters ignoring case first, then lower case before upper case.
func Compare(a, b string) int {
	x, _ := weights(a)
	y, _ := weights(b)
	for i := 0; i < len(x) && i < len(y); i++ {
		if x[i] != y[i] {
			if x[i] < y[i] {
				return -1
			}
			return 1
		}
	}
	if len(x) != len(y) {
		if len(x) < len(y) {
			return -1
		}
		return 1
	}
	for i := 0; i < len(a); i++ {
		if a[i] != b[i] {
			if a[i] > b[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}
