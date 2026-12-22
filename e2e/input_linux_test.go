//go:build e2e

package e2e

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func pressHotkey(bool) error {
	return errors.New("DIVVY_E2E_TRIGGER=native needs Windows or macOS; use xdotool on X11")
}

// ctrlWheel puts Ctrl down until the test ends and returns turn, which turns the wheel one notch
// with the pointer over the game.
func ctrlWheel(t *testing.T) (turn func(up bool)) {
	t.Helper()
	if !isX11() {
		in := startWlInput(t)
		t.Cleanup(func() { in.do(t, "key 29 0") })
		in.do(t, "key 29 1") // KEY_LEFTCTRL
		// sway tiles the only window over the whole output: a quarter in from the left, three
		// quarters down, is on the game and clear of the ready notice.
		in.do(t, "move 1 3 4 4")
		return func(up bool) {
			notches := 1
			if up {
				notches = -1
			}
			in.do(t, fmt.Sprintf("wheel %d", notches))
		}
	}
	// Not run: the test's context is done by the time a cleanup runs.
	t.Cleanup(func() { _ = exec.CommandContext(context.Background(), "xdotool", "keyup", "ctrl").Run() })
	run(t, "xdotool keydown ctrl")
	return func(up bool) {
		button := "5"
		if up {
			button = "4"
		}
		run(t, "xdotool click "+button)
	}
}

type wlInput struct {
	in  io.WriteCloser
	out *bufio.Scanner
}

func startWlInput(t *testing.T) *wlInput {
	t.Helper()
	bin := binary(t, "DIVVY_E2E_WL_KEYBOARD", filepath.Join("target", "e2e", "wl-keyboard"),
		"build it with `go build -o target/e2e/wl-keyboard ./e2e/cmd/wl-keyboard`")
	// Not the test's context: its cleanups still release keys through it.
	cmd := exec.CommandContext(context.WithoutCancel(t.Context()), bin, "-input")
	cmd.WaitDelay = waitDelay
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	require.NoError(t, err)
	out, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	// Registered first, so it runs after the cleanups that send through it.
	t.Cleanup(func() {
		_ = in.Close()
		_ = cmd.Wait()
	})
	w := &wlInput{in: in, out: bufio.NewScanner(out)}
	require.True(t, w.out.Scan(), "wl-keyboard -input: %v", w.out.Err())
	require.Equal(t, "READY", w.out.Text())
	return w
}

func (w *wlInput) do(t *testing.T, command string) {
	t.Helper()
	_, err := fmt.Fprintln(w.in, command)
	require.NoError(t, err)
	require.True(t, w.out.Scan(), "wl-keyboard -input: %v", w.out.Err())
	require.Equal(t, "OK", w.out.Text(), command)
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
