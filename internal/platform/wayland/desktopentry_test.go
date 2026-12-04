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

func TestApplicationsDirFallsBackToTheHomeDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "relative/ignored")
	dir, err := applicationsDir()
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(home, ".local", "share", "applications"), dir)

	t.Setenv("HOME", "")
	_, err = applicationsDir()
	require.Error(t, err)
	_, err = EnsureDesktopEntry("app.divvy", "Divvy")
	require.Error(t, err)
}

func TestWriteDesktopEntryReportsFilesystemErrors(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	_, err := writeDesktopEntry(filepath.Join(file, "applications", "app.divvy.desktop"), []byte("x"))
	require.Error(t, err, "the directory cannot be made under a file")

	// A directory where the entry should be cannot be replaced, and no temporary file is left.
	target := filepath.Join(dir, "applications", "app.divvy.desktop")
	require.NoError(t, os.MkdirAll(target, 0o750))
	_, err = writeDesktopEntry(target, []byte("x"))
	require.Error(t, err)
	entries, err := os.ReadDir(filepath.Dir(target))
	require.NoError(t, err)
	assert.Len(t, entries, 1)

	if os.Geteuid() != 0 {
		readOnly := filepath.Join(dir, "read-only")
		require.NoError(t, os.Mkdir(readOnly, 0o500))
		_, err = writeDesktopEntry(filepath.Join(readOnly, "app.divvy.desktop"), []byte("x"))
		require.ErrorIs(t, err, os.ErrPermission)
	}
}
