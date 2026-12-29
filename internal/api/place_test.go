package api

import (
	"strings"
	"testing"
)

func TestParsePlace(t *testing.T) {
	for _, c := range []struct {
		in   string
		rex  bool
		name string
		ok   bool
	}{
		{"", false, "", true},
		{"rex", true, "", true},
		{"rex:quiet-valley", true, "quiet-valley", true},
		{"rex:session:01a2", true, "session:01a2", true},
		{"rex:", false, "", false},
		{"herdr", false, "", false},
		{"rex:a\nb", false, "", false},
		{"rex:" + strings.Repeat("x", 65), false, "", false},
	} {
		rex, name, err := ParsePlace(c.in)
		if rex != c.rex || name != c.name || (err == nil) != c.ok {
			t.Errorf("ParsePlace(%q) = %v, %q, %v", c.in, rex, name, err)
		}
	}
}
