//go:build windows

package move

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// commitCaseClash commits, in work, a tree with Makefile and makefile, which
// Windows can't check out, and returns its SHA. The work tree isn't changed.
func commitCaseClash(t *testing.T, work string) string {
	t.Helper()
	a := gitT(t, work, "rev-parse", "HEAD:a.txt")
	b := gitT(t, work, "rev-parse", "HEAD:sub/keep.txt")
	idx := filepath.Join(t.TempDir(), "index")
	t.Setenv("GIT_INDEX_FILE", idx)
	gitT(t, work, "update-index", "--add", "--cacheinfo", "100644,"+a+",Makefile")
	gitT(t, work, "-c", "core.ignorecase=false", "update-index", "--add", "--cacheinfo", "100644,"+b+",makefile")
	tree := gitT(t, work, "write-tree")
	os.Unsetenv("GIT_INDEX_FILE")
	return gitT(t, work, "commit-tree", "-p", "HEAD", "-m", "clash", tree)
}

// Two tracked names that differ only in case would overwrite each other, and
// the change would travel back: nothing is checked out.
func TestPrepareCloneRefusesCaseClash(t *testing.T) {
	_, work := newRepo(t)
	sha := commitCaseClash(t, work)
	gitT(t, work, "push", "-q", "origin", sha+":refs/heads/clash")
	_, err := PrepareClone(context.Background(), work, "clash", sha, nil)
	if err == nil || !strings.Contains(err.Error(), "only in case") {
		t.Errorf("PrepareClone: %v", err)
	}
	if b := gitT(t, work, "branch", "--show-current"); b != "main" {
		t.Errorf("the clone is on %q", b)
	}
	if s := gitT(t, work, "status", "--porcelain"); s != "" {
		t.Errorf("the clone changed: %s", s)
	}
}

// The same names on the source would send a change nobody made.
func TestReadRepoChecksOnWindows(t *testing.T) {
	_, work := newRepo(t)
	roots := []string{filepath.Dir(work)}
	if _, err := ReadRepo(context.Background(), work, roots); err != nil {
		t.Fatal(err)
	}
	gitT(t, work, "config", "core.autocrlf", "true")
	if _, err := ReadRepo(context.Background(), work, roots); err == nil || !strings.Contains(err.Error(), "line endings") {
		t.Errorf("autocrlf=true: %v", err)
	}
	gitT(t, work, "config", "core.autocrlf", "input")
	gitT(t, work, "update-ref", "HEAD", commitCaseClash(t, work))
	if _, err := ReadRepo(context.Background(), work, roots); err == nil || !strings.Contains(err.Error(), "only in case") {
		t.Errorf("case clash: %v", err)
	}
}

func TestCheckCloneOnWindows(t *testing.T) {
	_, work := newRepo(t)
	ctx := context.Background()
	if err := CheckClone(ctx, work, []string{"new.txt"}); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a:b", "aux.txt", "GIT~1/hooks/post-checkout"} {
		if err := CheckClone(ctx, work, []string{n}); err == nil {
			t.Errorf("%s accepted", n)
		}
	}
	gitT(t, work, "config", "core.autocrlf", "true")
	if err := CheckClone(ctx, work, nil); err == nil || !strings.Contains(err.Error(), "line endings") {
		t.Errorf("autocrlf=true: %v", err)
	}
}

func TestWriteSessionChecksNamesOnWindows(t *testing.T) {
	for _, b := range []*Bundle{
		{Manifest: Manifest{SessionID: testSessionID}, Sidecar: []File{{Name: "a:b"}}},
		{Manifest: Manifest{SessionID: testSessionID}, History: []File{{Name: "nul"}}},
	} {
		if _, err := WriteSession(t.TempDir(), t.TempDir(), b); err == nil || !strings.Contains(err.Error(), "can't store") {
			t.Errorf("%+v: %v", b, err)
		}
	}
}
