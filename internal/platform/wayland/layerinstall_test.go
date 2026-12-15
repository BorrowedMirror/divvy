//go:build linux

package wayland

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLayerDirFollowsXDGDataHome(t *testing.T) {
	env := map[string]string{"HOME": "/home/exile"}
	assert.Equal(t, "/home/exile/.local/share/vulkan/implicit_layer.d", layerDir(func(k string) string { return env[k] }))
	env["XDG_DATA_HOME"] = "/data"
	assert.Equal(t, "/data/vulkan/implicit_layer.d", layerDir(func(k string) string { return env[k] }))
}

func TestInstallLayerReplacesAnOlderCopy(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "implicit_layer.d")
	dist := fstest.MapFS{
		"libdivvy_layer.so": {Data: []byte("new library")},
		"divvy_layer.json":  {Data: []byte("{}")},
	}
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "libdivvy_layer.so"), []byte("old library"), 0o644))

	installed, err := installLayer(dir, dist)
	require.NoError(t, err)
	assert.True(t, installed)
	lib, err := os.ReadFile(filepath.Join(dir, "libdivvy_layer.so"))
	require.NoError(t, err)
	assert.Equal(t, "new library", string(lib))
	info, err := os.Stat(filepath.Join(dir, "libdivvy_layer.so"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o755), info.Mode().Perm())
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 2, "no temporary files left behind")
}

func TestInstallLayerWithoutAnEmbeddedLayerWritesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "implicit_layer.d")
	installed, err := installLayer(dir, fstest.MapFS{"embed.go": {}})
	require.NoError(t, err)
	assert.False(t, installed)
	assert.NoDirExists(t, dir)
}

func TestInstallLayerLeavesAnUpToDateCopyAlone(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "implicit_layer.d")
	dist := fstest.MapFS{"libdivvy_layer.so": {Data: []byte("library")}, "divvy_layer.json": {Data: []byte("{}")}}
	_, err := installLayer(dir, dist)
	require.NoError(t, err)
	before, err := os.Stat(filepath.Join(dir, "libdivvy_layer.so"))
	require.NoError(t, err)
	_, err = installLayer(dir, dist)
	require.NoError(t, err)
	after, err := os.Stat(filepath.Join(dir, "libdivvy_layer.so"))
	require.NoError(t, err)
	assert.True(t, os.SameFile(before, after), "not replaced, so a running game's copy stays the installed one")
}

func TestInstallLayerReportsWhyItCannot(t *testing.T) {
	dist := fstest.MapFS{"libdivvy_layer.so": {Data: []byte("library")}, "divvy_layer.json": {Data: []byte("{}")}}
	file := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	_, err := installLayer(filepath.Join(file, "implicit_layer.d"), dist)
	require.Error(t, err, "its folder cannot be made")

	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only folder")
	}
	readOnly := t.TempDir()
	require.NoError(t, os.Chmod(readOnly, 0o500))
	t.Cleanup(func() { _ = os.Chmod(readOnly, 0o700) })
	_, err = installLayer(readOnly, dist)
	require.ErrorIs(t, err, fs.ErrPermission)

	_, err = installLayer(t.TempDir(), fstest.MapFS{"libdivvy_layer.so": {Mode: fs.ModeDir}})
	require.Error(t, err, "an unreadable embedded file")
}
