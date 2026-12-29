#!/bin/sh
# Runs Go tests for Windows from WSL. See test-windows in the Makefile.
# usage: test-windows.sh "PKG..." [RUN]
set -eu
tmp=$(wslpath "$(cd /mnt/c && /mnt/c/Windows/System32/cmd.exe /c 'echo %TEMP%' 2>/dev/null | tr -d '\r')")
case $tmp in
  /mnt/?*) ;;
  *) echo "test-windows: can't ask Windows for its folders; if other Windows programs fail too, WSL can't start them now" >&2; exit 1 ;;
esac
root=$(mktemp -d "$tmp/sessionhub-test-XXXXXX")
trap 'rm -rf "$root"' EXIT
mkdir "$root/profile" "$root/tmp"
profile=$(wslpath -w "$root/profile") wintmp=$(wslpath -w "$root/tmp")
fail=0
for p in $1; do
  top=$root/$(echo "$p" | tr / -)
  dir=$top/internal/$p # some tests read ../../testdata or docs
  mkdir -p "$dir"
  cp -r testdata "$top/"
  mkdir "$top/docs" && cp docs/*.md "$top/docs/"
  GOOS=windows go test -c -o "$dir/t.exe" "./internal/$p"
  [ ! -d "internal/$p/testdata" ] || cp -r "internal/$p/testdata" "$dir/"
  printf '@echo off\r\nset USERPROFILE=%s\r\nset HOME=\r\nset TEMP=%s\r\nset TMP=%s\r\ncd /d %s\r\n"%%CD%%\\t.exe" -test.v -test.timeout 300s -test.run "%s"\r\n' \
    "$profile" "$wintmp" "$wintmp" "$(wslpath -w "$dir")" "${2:-.}" >"$dir/run.cmd"
  if (cd "$dir" && /mnt/c/Windows/System32/cmd.exe /c run.cmd) >"$dir/out" 2>&1; then r=ok; else r=FAIL fail=1; fi
  echo "$r $p: $(grep -c '^--- PASS' "$dir/out" || :) passed, $(grep -c '^--- FAIL' "$dir/out" || :) failed, $(grep -c '^--- SKIP' "$dir/out" || :) skipped"
  [ $r = ok ] || grep -vE '^(=== |--- (PASS|SKIP)|    --- (PASS|SKIP)|PASS)' "$dir/out" | cut -c1-260 | head -${LINES_MAX:-60}
done
exit $fail
