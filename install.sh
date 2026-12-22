#!/usr/bin/env bash
# Installs Orbit for the current user. No root, nothing outside your home.
#   ./install.sh             build if needed, install, start, and start at login
#   ./install.sh --uninstall remove the program, keep your data
set -euo pipefail
cd "$(dirname "$0")"

bin="$HOME/.local/bin"
units="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
data="${XDG_DATA_HOME:-$HOME/.local/share}"

refresh_kde() {
  # Makes Plasma notice the shortcut without logging out.
  if command -v kbuildsycoca6 >/dev/null; then kbuildsycoca6 >/dev/null 2>&1 || true; fi
}

if [[ "${1:-}" == "--uninstall" ]]; then
  systemctl --user disable --now orbit.service 2>/dev/null || true
  rm -f "$bin/orbit" "$units/orbit.service" "$data/applications/orbit.desktop" \
    "$data/applications/orbit-capture.desktop" "$data/icons/hicolor/scalable/apps/orbit.svg"
  systemctl --user daemon-reload || true
  refresh_kde
  echo "Orbit is removed. Your data is still in $data/orbit"
  echo "To delete that too: rm -r \"$data/orbit\""
  exit 0
fi

if [[ $EUID -eq 0 ]]; then
  echo "Run this as yourself, not as root." >&2
  exit 1
fi

if [[ ! -x bin/orbit || ! -f internal/webui/dist/index.html || -n "${REBUILD:-}" ]]; then
  for tool in go node npm make git; do
    command -v "$tool" >/dev/null || { echo "Missing: $tool. On CachyOS: sudo pacman -S --needed go nodejs npm make git" >&2; exit 1; }
  done
  make build
fi

# Replace the file rather than write into it, so a running Orbit isn't disturbed.
install -Dm755 bin/orbit "$bin/orbit.new"
mv -f "$bin/orbit.new" "$bin/orbit"
install -Dm644 packaging/orbit.service "$units/orbit.service"
install -Dm644 web/app/icon.svg "$data/icons/hicolor/scalable/apps/orbit.svg"
install -Dm644 packaging/orbit.desktop "$data/applications/orbit.desktop"
mkdir -p "$data/applications"
sed "s|@BIN@|$bin/orbit|" packaging/orbit-capture.desktop >"$data/applications/orbit-capture.desktop"

systemctl --user daemon-reload
systemctl --user enable orbit.service
systemctl --user restart orbit.service
refresh_kde

for _ in $(seq 50); do
  if "$bin/orbit" status >/dev/null 2>&1; then break; fi
  sleep 0.1
done
echo
"$bin/orbit" status
echo
echo "Open http://127.0.0.1:4747"
command -v kdialog >/dev/null || echo "For the quick capture window: sudo pacman -S --needed kdialog"
case ":$PATH:" in *":$bin:"*) ;; *) echo "Add $bin to your PATH to use the orbit command." ;; esac
