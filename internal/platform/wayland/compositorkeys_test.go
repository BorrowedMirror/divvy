//go:build linux

package wayland

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

func TestDetectCompositorKeysFollowsTheDesktopAndItsSocket(t *testing.T) {
	testCases := []struct {
		name     string
		desktop  string
		env      map[string]string
		expected compositorKeys
	}{
		{
			"Hyprland",
			"Hyprland",
			map[string]string{"HYPRLAND_INSTANCE_SIGNATURE": "abc", "XDG_RUNTIME_DIR": "/run/user/1000"},
			newHyprlandKeys(filepath.Join("/run/user/1000", "hypr", "abc"), "app.divvy"),
		},
		{
			"HyprlandWithoutItsInstance",
			"Hyprland",
			map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000"},
			nil,
		},
		{
			"Sway",
			"sway",
			map[string]string{"SWAYSOCK": "/run/user/1000/sway-ipc.sock"},
			newSwayKeys("/run/user/1000/sway-ipc.sock", "app.divvy"),
		},
		{
			"SwayWithoutItsSocket",
			"sway",
			nil,
			nil,
		},
		{
			"Wayfire",
			"wayfire",
			map[string]string{"WAYFIRE_SOCKET": "/tmp/wayfire-wayland-1.socket"},
			newWayfireKeys("/tmp/wayfire-wayland-1.socket"),
		},
		{
			"WayfireWithoutTheIPCPlugin",
			"wayfire",
			nil,
			nil,
		},
		{
			"KDE",
			"KDE",
			map[string]string{"SWAYSOCK": "/run/user/1000/sway-ipc.sock"},
			nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			for _, k := range []string{"HYPRLAND_INSTANCE_SIGNATURE", "XDG_RUNTIME_DIR", "SWAYSOCK", "WAYFIRE_SOCKET"} {
				t.Setenv(k, tc.env[k])
			}
			keys := detectCompositorKeys(platform.EnvProbe{OS: "linux", WaylandDisplay: "wayland-1", Desktop: tc.desktop}, "app.divvy")
			if wf, ok := tc.expected.(*wayfireKeys); ok {
				got, isWayfire := keys.(*wayfireKeys)
				if assert.True(t, isWayfire, "%T", keys) {
					assert.Equal(t, wf.socket, got.socket)
				}
				return
			}
			assert.Equal(t, tc.expected, keys)
		})
	}
}
