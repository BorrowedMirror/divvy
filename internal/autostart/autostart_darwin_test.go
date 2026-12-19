package autostart

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSetTogglesTheLaunchAgent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("APPIMAGE", "")
	exe, err := os.Executable()
	require.NoError(t, err)

	require.NoError(t, Set(true))
	b, err := os.ReadFile(launchAgentPath(home))
	require.NoError(t, err)
	assert.Equal(t, launchAgent(exe), string(b))
	for range 2 {
		require.NoError(t, Set(false))
	}
	assert.NoFileExists(t, launchAgentPath(home))

	t.Setenv("HOME", "")
	require.Error(t, Set(true), "no home directory")
}
