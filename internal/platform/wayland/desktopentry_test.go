//go:build linux

package wayland

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDesktopEntryLaunchesTheAppImageOrTheExecutable(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dir)
	t.Setenv("APPIMAGE", "/home/player/Apps/Divvy x86_64.AppImage")
	path := filepath.Join(dir, "applications", "app.divvy.desktop")

	wrote, err := EnsureDesktopEntry("app.divvy", "Divvy")
	require.NoError(t, err)
	assert.True(t, wrote)
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(content), "[Desktop Entry]\nType=Application\nName=Divvy\n")
	assert.Contains(t, string(content), "\nExec=\"/home/player/Apps/Divvy x86_64.AppImage\"\n")
	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o644), info.Mode().Perm())

	wrote, err = EnsureDesktopEntry("app.divvy", "Divvy")
	require.NoError(t, err)
	assert.False(t, wrote, "already up to date")

	// Without an AppImage, the running executable; the entry follows it when it moves.
	t.Setenv("APPIMAGE", "")
	wrote, err = EnsureDesktopEntry("app.divvy", "Divvy")
	require.NoError(t, err)
	assert.True(t, wrote)
	exe, err := os.Executable()
	require.NoError(t, err)
	content, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(content), "\nExec="+quoteExec(exe)+"\n")
}

func TestQuoteExec(t *testing.T) {
	testCases := []struct {
		name     string
		have     string
		expected string
	}{
		{"Plain", "/usr/bin/divvy", `"/usr/bin/divvy"`},
		{"Space", "/opt/My Apps/divvy", `"/opt/My Apps/divvy"`},
		{"Reserved", "/a\"b`c$d\\e", "\"/a\\\\\"b\\\\`c\\\\$d\\\\\\\\e\""},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expected, quoteExec(tc.have))
		})
	}
}
