package anchor

import "testing"

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Rules for `when` & x":                  "rules-for-when-x",
		"The **bold** [link](other.md#x) title": "the-bold-link-title",
		"What's new in 1.1.0":                   "whats-new-in-110",
		"  -Odd_  spacing- ":                    "odd_-spacing",
	} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}
