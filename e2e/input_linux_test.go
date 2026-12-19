//go:build e2e

package e2e

import (
	"context"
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
	out, err := shell(t, "xdotool getactivewindow getwindowname").CombinedOutput()
	require.NoError(t, err, "%s", out)
	return strings.TrimSpace(string(out)) == "Path of Exile 2"
}
