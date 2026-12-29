#!/bin/sh
# Copies bin/sessionhub.exe to ~/.local/bin on the Windows side of WSL.
set -eu
home=$(wslpath "$(cd /mnt/c && /mnt/c/Windows/System32/cmd.exe /c 'echo %USERPROFILE%' 2>/dev/null | tr -d '\r')")
case $home in
  /mnt/?*) ;;
  *) echo "install-windows: can't ask Windows for its folders; if other Windows programs fail too, WSL can't start them now" >&2; exit 1 ;;
esac
bin=$home/.local/bin
mkdir -p "$bin"
cp bin/sessionhub.exe "$bin/sessionhub.exe.new"
if [ -e "$bin/sessionhub.exe" ]; then
  mv "$bin/sessionhub.exe" "$bin/sessionhub.exe.prev-$(date +%Y%m%dT%H%M%S)"
fi
mv "$bin/sessionhub.exe.new" "$bin/sessionhub.exe"
echo "installed $bin/sessionhub.exe; now run on Windows: sessionhub.exe install-watcher"
