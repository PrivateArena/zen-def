package desktop

// IsID is the strict writing rule every producer asks; validateID is the same
// rule with an error word attached. The two must never answer differently, or
// the wizard and the writer part company (task 6's complaint).

import "testing"

func TestIsIDAndValidateIDAgree(t *testing.T) {
	cases := []struct {
		id   string
		want bool
	}{
		{"firefox.desktop", true},
		{"Foo.Bar.desktop", true},
		{"UPPER_v2.desktop", true},
		{"x-1_2.desktop", true},
		{"x.desktop.desktop", true},
		{"", false},
		{"firefox.txt", false},
		{"a/b.desktop", false},
		{"..\\a.desktop", false},
		{".desktop", false},   // dots only
		{"...desktop", false}, // dots only
		{"firefox .desktop", false},
		{"Foo#.desktop", false},
		{"firefox.Desktop", false}, // the suffix is case-sensitive
		{"sub/firefox.desktop", false},
		{"firefox.desktop/", false},
	}
	for _, c := range cases {
		if got := IsID(c.id); got != c.want {
			t.Errorf("IsID(%q) = %v, want %v", c.id, got, c.want)
		}
		if got := validateID(c.id) == nil; got != c.want {
			t.Errorf("validateID(%q) accepted = %v, want %v (IsID must be the same rule)", c.id, got, c.want)
		}
	}
	// SuggestIDIn only ever offers ids IsID accepts.
	taken := map[string]bool{}
	for i := 0; i < 5; i++ {
		id := SuggestIDIn("/opt/My App/app.bin", taken)
		if !IsID(id) {
			t.Fatalf("SuggestIDIn produced %q, which IsID refuses", id)
		}
		taken[id] = true
	}
}
