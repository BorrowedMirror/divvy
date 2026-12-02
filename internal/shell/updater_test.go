package shell

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCanSelfUpdate(t *testing.T) {
	env := func(vars map[string]string) func(string) string {
		return func(k string) string { return vars[k] }
	}
	assert.True(t, canSelfUpdate("windows", env(nil)))
	assert.True(t, canSelfUpdate("darwin", env(nil)))
	assert.True(t, canSelfUpdate("linux", env(map[string]string{"APPIMAGE": "/home/u/divvy.AppImage"})))
	assert.False(t, canSelfUpdate("linux", env(nil)))
}
