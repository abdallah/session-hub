package winpath

import (
	"strings"
	"testing"
)

func TestIsAbs(t *testing.T) {
	for p, want := range map[string]bool{`C:\a`: true, `C:/a`: true, `c:\`: true,
		`C:a`: false, `C:`: false, `\a`: false, `a`: false, `~/a`: false, `/a`: false, `1:\a`: false, ``: false} {
		if got := IsAbs(p); got != want {
			t.Errorf("IsAbs(%q) = %v", p, got)
		}
	}
}

func TestNative(t *testing.T) {
	for p, want := range map[string]string{
		`/c/Users/me/x`: `C:\Users\me\x`, `C:/Users/me/x`: `C:\Users\me\x`, `c:\Users\me\x`: `C:\Users\me\x`,
		`/c`: `C:\`, `/c/`: `C:\`, `C:\x`: `C:\x`,
		`/home/me`: `/home/me`, `/cd/x`: `/cd/x`, `rel/x`: `rel/x`, ``: ``} {
		if got := Native(p); got != want {
			t.Errorf("Native(%q) = %q, want %q", p, got, want)
		}
	}
}

func TestCheckNames(t *testing.T) {
	if err := CheckNames([]string{".env", "a b.txt", "ünï.md", "sub/x.go", "console.log", "com10.txt", "git~x", "a~1", "Makefile", "sub/Makefile"}); err != nil {
		t.Errorf("good names: %v", err)
	}
	for _, n := range []string{"a:b", "a?", "a*", `a\b`, `a"b`, "a|b", "<a", "aux", "AUX.txt", "sub/nul", "com1.log", "LPT9", "dir./x", "x ", "x.", "a\x01", "GIT~1/hooks/x", "sub/git~2"} {
		if err := CheckNames([]string{"ok.txt", n}); err == nil {
			t.Errorf("%q accepted", n)
		}
	}
	if err := CheckNames([]string{"Makefile", "x", "makefile"}); err == nil || !strings.Contains(err.Error(), "only in case") {
		t.Errorf("Makefile and makefile: %v", err)
	}
}
