package adduser

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	chromeWrapperPath = "/usr/local/bin/chrome-desktop"
	fitWindowsPath    = "/usr/local/bin/containerws-vnc-fit-windows"
)

// TuneDesktop applies HiDPI font settings and pulls overflowing windows back
// onto the current VNC screen. Safe to call while the desktop is running.
func TuneDesktop(username string, dpi int, chromeScale float64) error {
	username = strings.TrimSpace(username)
	if username == "" {
		return fmt.Errorf("username is required")
	}
	if dpi < 72 {
		dpi = 72
	}
	if dpi > 288 {
		dpi = 288
	}
	if chromeScale < 1 {
		chromeScale = 1
	}
	if chromeScale > 2 {
		chromeScale = 2
	}

	u, err := user.Lookup(username)
	if err != nil {
		return fmt.Errorf("linux user %q not found: %w", username, err)
	}
	if err := EnsureDesktopDisplayHelpers(); err != nil {
		return err
	}
	if err := writeUserDisplayEnv(u, dpi, chromeScale); err != nil {
		return err
	}

	display := sessionDisplay(username)
	if display <= 0 {
		return nil
	}

	script := fmt.Sprintf(`
set -euo pipefail
export DISPLAY=:%d
export HOME=%s
export USER=%s
if command -v xfconf-query >/dev/null 2>&1; then
  xfconf-query -c xsettings -p /Xft/DPI -n -t int -s %d >/dev/null 2>&1 || true
  xfconf-query -c xsettings -p /Xft/Antialias -n -t int -s 1 >/dev/null 2>&1 || true
  xfconf-query -c xsettings -p /Xft/Hinting -n -t int -s 1 >/dev/null 2>&1 || true
  xfconf-query -c xsettings -p /Xft/HintStyle -n -t string -s hintslight >/dev/null 2>&1 || true
  xfconf-query -c xsettings -p /Xft/RGBA -n -t string -s rgb >/dev/null 2>&1 || true
fi
if [ -x %s ]; then
  %s || true
fi
`, display, shellQuote(u.HomeDir), shellQuote(username), dpi*1024, shellQuote(fitWindowsPath), shellQuote(fitWindowsPath))

	cmd := exec.Command("runuser", "-u", username, "--", "bash", "-lc", script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("tune desktop: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// EnsureDesktopDisplayHelpers installs the window-fit helper and a Chrome
// launcher that starts maximized and follows the current display scale.
func EnsureDesktopDisplayHelpers() error {
	if err := os.WriteFile(fitWindowsPath, []byte(fitWindowsScript), 0o755); err != nil {
		return err
	}
	return writeChromeWrapper()
}

func writeUserDisplayEnv(u *user.User, dpi int, chromeScale float64) error {
	dir := filepath.Join(u.HomeDir, ".config", "containerws")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if dpi <= 96 {
		chromeScale = 1
	}
	body := fmt.Sprintf("CWS_XFT_DPI=%d\nCWS_CHROME_SCALE=%s\n", dpi, strconv.FormatFloat(chromeScale, 'f', 2, 64))
	path := filepath.Join(dir, "display.env")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		return err
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	_ = os.Chown(dir, uid, gid)
	_ = os.Chown(path, uid, gid)

	xres := fmt.Sprintf("Xft.dpi: %d\nXft.antialias: 1\nXft.hinting: 1\nXft.hintstyle: hintslight\nXft.rgba: rgb\n", dpi)
	xresPath := filepath.Join(u.HomeDir, ".Xresources")
	_ = os.WriteFile(xresPath, []byte(xres), 0o644)
	_ = os.Chown(xresPath, uid, gid)
	return nil
}

func writeChromeWrapper() error {
	bin := chromeBinary()
	if bin == "" {
		return nil
	}
	body := fmt.Sprintf(`#!/bin/bash
set -e
export HOME="${HOME:-/root}"
if [ -r "$HOME/.config/containerws/display.env" ]; then
  # shellcheck disable=SC1091
  . "$HOME/.config/containerws/display.env"
fi
SCALE="${CWS_CHROME_SCALE:-1}"
exec %s \
  --no-sandbox \
  --disable-gpu-sandbox \
  --disable-dev-shm-usage \
  --user-data-dir="${HOME}/.config/cws-chrome" \
  --start-maximized \
  --window-position=0,0 \
  --high-dpi-support=1 \
  --force-device-scale-factor="${SCALE}" \
  "$@"
`, strconv.Quote(bin))
	if err := os.WriteFile(chromeWrapperPath, []byte(body), 0o755); err != nil {
		return err
	}
	_ = os.Symlink(chromeWrapperPath, "/usr/local/bin/chromium-desktop")
	_ = os.Symlink(chromeWrapperPath, "/usr/local/bin/google-chrome-desktop")
	return nil
}

func chromeBinary() string {
	for _, name := range []string{"google-chrome-stable", "google-chrome", "chromium", "chromium-browser"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

func sessionDisplay(username string) int {
	if d := loadDisplayFile(username); d > 0 {
		return d
	}
	rows, _ := LoadPortMap()
	for _, row := range rows {
		if row.Username == username && row.Display > 0 {
			return row.Display
		}
	}
	return 0
}

const fitWindowsScript = `#!/bin/bash
# Keep desktop windows inside the current VNC screen after a resize.
set -euo pipefail

screen_size() {
  if command -v xrandr >/dev/null 2>&1; then
    xrandr 2>/dev/null | awk '/\*/ { print $1; exit }'
    return
  fi
  echo "1920x1080"
}

size="$(screen_size)"
SW="${size%x*}"
SH="${size#*x}"
[[ "$SW" =~ ^[0-9]+$ ]] || SW=1920
[[ "$SH" =~ ^[0-9]+$ ]] || SH=1080

# XFCE keeps the previous panel/icon layout after a remote resize, which
# pushes the right edge of the panel and desktop icons off the screen.
if command -v xfconf-query >/dev/null 2>&1; then
  xfconf-query -c xfce4-panel -p /panels/panel-1/length -s 100 >/dev/null 2>&1 || true
  xfconf-query -c xfce4-panel -p /panels/panel-2/length -s 100 >/dev/null 2>&1 || true
fi
if command -v xfce4-panel >/dev/null 2>&1; then
  xfce4-panel -r >/dev/null 2>&1 || true
fi
if command -v xfdesktop >/dev/null 2>&1; then
  xfdesktop --reload >/dev/null 2>&1 || true
fi

if ! command -v wmctrl >/dev/null 2>&1; then
  exit 0
fi

# Leave a little room for the XFCE panel.
while IFS= read -r line; do
  id="$(awk '{print $1}' <<<"$line")"
  x="$(awk '{print $3}' <<<"$line")"
  y="$(awk '{print $4}' <<<"$line")"
  w="$(awk '{print $5}' <<<"$line")"
  h="$(awk '{print $6}' <<<"$line")"
  class="$(awk '{print $7}' <<<"$line")"
  title="$(cut -d' ' -f8- <<<"$line")"
  case "$class" in
    xfce4-panel|Xfce4-panel|xfdesktop|Xfdesktop) continue ;;
  esac
  case "$title" in
    Desktop|xfce4-panel) continue ;;
  esac
  [[ "$w" =~ ^[0-9]+$ && "$h" =~ ^[0-9]+$ ]] || continue
  overflow=0
  if (( x < 0 || y < 0 || x + w > SW || y + h > SH )); then
    overflow=1
  fi
  if (( overflow == 0 )); then
    continue
  fi
  if (( w >= SW - 8 || h >= SH - 40 )); then
    wmctrl -ir "$id" -b add,maximized_vert,maximized_horz >/dev/null 2>&1 || true
    continue
  fi
  nw="$w"
  nh="$h"
  (( nw > SW )) && nw="$SW"
  (( nh > SH - 28 )) && nh=$((SH - 28))
  nx="$x"
  ny="$y"
  (( nx < 0 )) && nx=0
  (( ny < 28 )) && ny=28
  (( nx + nw > SW )) && nx=$((SW - nw))
  (( ny + nh > SH )) && ny=$((SH - nh))
  (( nx < 0 )) && nx=0
  (( ny < 0 )) && ny=0
  wmctrl -ir "$id" -e "0,${nx},${ny},${nw},${nh}" >/dev/null 2>&1 || true
done < <(wmctrl -lxG 2>/dev/null || true)
`
