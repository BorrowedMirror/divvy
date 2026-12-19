package autostart

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows/registry"
)

func TestSetTogglesTheRunKey(t *testing.T) {
	original := runKey
	runKey = `Software\divvy-autostart-test`
	t.Cleanup(func() {
		_ = registry.DeleteKey(registry.CURRENT_USER, runKey)
		runKey = original
	})
	exe, err := os.Executable()
	require.NoError(t, err)
	t.Setenv("APPIMAGE", "")

	require.NoError(t, Set(false), "no key yet")
	require.NoError(t, Set(true))
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	require.NoError(t, err)
	defer k.Close()
	got, _, err := k.GetStringValue("divvy")
	require.NoError(t, err)
	assert.Equal(t, `"`+exe+`"`, got, "quoted, as the path can hold spaces")

	for range 2 {
		require.NoError(t, Set(false))
	}
	_, _, err = k.GetStringValue("divvy")
	require.ErrorIs(t, err, registry.ErrNotExist)
}
