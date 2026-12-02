// Package autostart starts Divvy at login: an XDG autostart entry on Linux, the
// `HKCU\...\Run` key on Windows and a LaunchAgent on macOS. Linux uses `$APPIMAGE` when set,
// because an AppImage's executable path is a temporary mount that changes on every launch.
//
// The OS-specific parts live in autostart_<os>.go; this file keeps the pure helpers so their
// tests run everywhere.
package autostart

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BorrowedMirror/divvy/internal/product"
)

const (
	// name is the entry name (desktop file stem / registry value).
	name = product.Binary
	// label is the macOS LaunchAgent label (and plist file stem).
	label = product.ID
)

// Set turns start-at-login on (refreshing the program path) or off.
func Set(enabled bool) error {
	path, err := launchPath()
	if err != nil {
		return err
	}
	return set(enabled, path)
}

func launchPath() (string, error) {
	if appimage := os.Getenv("APPIMAGE"); appimage != "" {
		return appimage, nil
	}
	return os.Executable()
}

func desktopExec(path string) string {
	// The desktop entry spec wants the `Exec` path in double quotes, escaping `"`, a backtick,
	// `$` and `\`.
	var b strings.Builder
	b.WriteByte('"')
	for _, c := range strings.ToValidUTF8(path, "\uFFFD") {
		switch c {
		case '"', '`', '$', '\\':
			b.WriteByte('\\')
		}
		b.WriteRune(c)
	}
	b.WriteByte('"')
	return b.String()
}

func desktopEntry(path string) string {
	return "[Desktop Entry]\nType=Application\nName=Divvy\nComment=Path of Exile 2 price-check overlay\nExec=" +
		desktopExec(path) + "\nTerminal=false\nX-GNOME-Autostart-enabled=true\n"
}

var xmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")

func launchAgent(path string) string {
	return "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n<plist version=\"1.0\">\n<dict>\n  <key>Label</key><string>" +
		label + "</string>\n  <key>ProgramArguments</key><array><string>" +
		xmlEscaper.Replace(strings.ToValidUTF8(path, "\uFFFD")) +
		"</string></array>\n  <key>RunAtLoad</key><true/>\n</dict>\n</plist>\n"
}

func launchAgentPath(home string) string {
	return filepath.Join(home, "Library", "LaunchAgents", label+".plist")
}

func desktopEntryPath(configDir string) string {
	return filepath.Join(configDir, "autostart", name+".desktop")
}

func writeFile(path, contents string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // ~/.config/autostart, shared with other autostart entries
		return err
	}
	return os.WriteFile(path, []byte(contents), 0o644) //nolint:gosec // desktop entries are world-readable by convention
}

func removeFile(path string) error {
	// A missing entry is already off.
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
