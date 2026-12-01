package collate

import "testing"

// The orders below are what String.prototype.localeCompare answers in Bun.
func TestCompareOrdersLikeICU(t *testing.T) {
	sorted := []string{" ", "_", "-", ",", ";", ":", "!", "?", ".", "'", "\"", "(", ")", "[", "]", "{", "}", "@", "*", "/", "\\", "&", "#", "%", "`", "^", "+", "<", "=", ">", "|", "~", "$", "0", "9", "a", "z"}
	for i := range sorted {
		for j := range sorted {
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got := Compare(sorted[i], sorted[j]); got != want {
				t.Errorf("Compare(%q, %q) = %d, want %d", sorted[i], sorted[j], got, want)
			}
		}
	}
	if Compare("a", "A") != -1 || Compare("A", "a") != 1 || Compare("B", "a") != 1 || Compare("a b", "ab") != -1 {
		t.Error("case and space order")
	}
}
