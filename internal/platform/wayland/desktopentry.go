//go:build linux

package wayland

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
)

// EnsureDesktopEntry makes sure the user's applications directory has appID.desktop launching
// this executable (the AppImage when run as one). The GlobalShortcuts portal only accepts an app
// id it can match to a desktop file, and an AppImage or a build run in place installs none. The
// file is written only when it is missing or differs; it reports whether it wrote it.
func EnsureDesktopEntry(appID, name string) (bool, error) {
	exe := os.Getenv("APPIMAGE")
	if exe == "" {
		var err error
		if exe, err = os.Executable(); err != nil {
			return false, err
		}
	}
	dir, err := applicationsDir()
	if err != nil {
		return false, err
	}
	return writeDesktopEntry(filepath.Join(dir, appID+".desktop"), desktopEntry(name, exe))
}

func applicationsDir() (string, error) {
	// XDG_DATA_HOME only counts when absolute (XDG base directory spec).
	if d := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "applications"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "applications"), nil
}

func desktopEntry(name, exe string) []byte {
	return []byte(strings.Join([]string{
		"[Desktop Entry]",
		"Type=Application",
		"Name=" + name,
		"Comment=Path of Exile 2 price checks",
		"Exec=" + quoteExec(exe),
		"Terminal=false",
		"Categories=Game;Utility;",
		"StartupWMClass=" + name,
		"",
	}, "\n"))
}

func quoteExec(path string) string {
	// Inside the Exec key's double quotes, ", `, $ and \ are escaped with a backslash, and each
	// backslash is escaped again because the key's value is a string.
	r := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`)
	return `"` + r.Replace(path) + `"`
}

func writeDesktopEntry(path string, content []byte) (bool, error) {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, content) {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return false, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".divvy-*.desktop")
	if err != nil {
		return false, err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		return false, err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return false, err
	}
	if err := tmp.Close(); err != nil {
		return false, err
	}
	return true, os.Rename(tmp.Name(), path)
}
