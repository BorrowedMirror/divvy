//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func pressHotkey(bool) error {
	return errors.New("DIVVY_E2E_TRIGGER=native needs Windows or macOS; use xdotool on X11")
}

// ctrlWheelUp turns the wheel one step with Ctrl down, which stays down until the test ends.
func ctrlWheelUp(t *testing.T) {
	t.Helper()
	// Not run: the test's context is done by the time a cleanup runs.
	t.Cleanup(func() { _ = exec.CommandContext(context.Background(), "xdotool", "keyup", "ctrl").Run() })
	run(t, "xdotool keydown ctrl click 4")
}

func gameIsFrontApp(t *testing.T, _ *appProcess, _ *gameProcess) bool {
	t.Helper()
	if !isX11() {
		return swayFocused(t) == "Path of Exile 2"
	}
	out, err := shell(t, "xdotool getactivewindow getwindowname").CombinedOutput()
	require.NoError(t, err, "%s", out)
	return strings.TrimSpace(string(out)) == "Path of Exile 2"
}

type swayNode struct {
	Name          string     `json:"name"`
	Focused       bool       `json:"focused"`
	Nodes         []swayNode `json:"nodes"`
	FloatingNodes []swayNode `json:"floating_nodes"`
}

func swayFocused(t *testing.T) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "swaymsg", "-t", "get_tree", "-r").Output()
	require.NoError(t, err)
	var root swayNode
	require.NoError(t, json.Unmarshal(out, &root))
	var find func(n swayNode) (string, bool)
	find = func(n swayNode) (string, bool) {
		if n.Focused {
			return n.Name, true
		}
		for _, c := range append(n.Nodes, n.FloatingNodes...) {
			if name, ok := find(c); ok {
				return name, true
			}
		}
		return "", false
	}
	name, _ := find(root)
	return name
}
