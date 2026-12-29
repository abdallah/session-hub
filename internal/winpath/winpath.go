// Package winpath reads Windows paths on any system: the Linux server checks
// the directories that a Windows machine reports.
package winpath

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

func drive(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// IsAbs reports whether p is C:\x or C:/x.
func IsAbs(p string) bool {
	return len(p) > 2 && drive(p[0]) && p[1] == ':' && (p[2] == '\\' || p[2] == '/')
}

// Native is p as Windows writes it: Git Bash's /c/x, C:/x, and c:\x all
// become C:\x. Any other path is unchanged.
func Native(p string) string {
	if len(p) >= 2 && p[0] == '/' && drive(p[1]) && (len(p) == 2 || p[2] == '/') {
		p = p[1:2] + ":/" + strings.TrimPrefix(p[2:], "/")
	}
	if !IsAbs(p) {
		return p
	}
	return strings.ToUpper(p[:1]) + strings.ReplaceAll(p[1:], "/", `\`)
}

// reserved are device names: Windows opens the device, whatever the
// extension.
var reserved = map[string]bool{"con": true, "prn": true, "aux": true, "nul": true, "conin$": true, "conout$": true}

func init() {
	for _, d := range "123456789¹²³" {
		reserved["com"+string(d)], reserved["lpt"+string(d)] = true, true
	}
}

// gitShort matches the short names that NTFS can give .git, as Git's own
// check does: a file under one would land in the repository's hooks.
var gitShort = regexp.MustCompile(`(?i)^git~[0-9]+$`)

// CheckNames fails on a slash-separated file name that Windows can't store as
// it is, and on two names that would be one file there. NTFS stores a:b as a
// hidden stream of a, without an error.
func CheckNames(names []string) error {
	seen := map[string]string{}
	for _, n := range names {
		for _, part := range strings.Split(n, "/") {
			base, _, _ := strings.Cut(strings.ToLower(part), ".")
			if strings.ContainsAny(part, `<>:"|?*\`) || strings.ContainsFunc(part, func(r rune) bool { return r < ' ' }) ||
				strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") || gitShort.MatchString(part) || reserved[strings.TrimRight(base, " ")] {
				return fmt.Errorf("Windows can't store a file named %q; rename it first", n)
			}
		}
		key := strings.ToLower(path.Clean(n))
		if o, ok := seen[key]; ok && o != n {
			return fmt.Errorf("%q and %q differ only in case, and Windows has one file for both; rename one first", o, n)
		}
		seen[key] = n
	}
	return nil
}
