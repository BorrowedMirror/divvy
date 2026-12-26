//go:build e2e

package e2e

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/ebitengine/purego"
	"github.com/stretchr/testify/require"
)

const (
	kVKD, kVKOption, kVKControl = 0x02, 0x3A, 0x3B

	flagControl = 1 << 18
	flagOption  = 1 << 19

	hidEventTap = 0
	lineUnits   = 1
)

var cg struct {
	keyEvent    func(source uintptr, keycode uint16, down bool) uintptr
	scrollEvent func(source uintptr, units, wheels uint32, w1, w2, w3 int32) uintptr
	setFlags    func(event uintptr, flags uint64)
	post        func(tap uint32, event uintptr)
}

func loadCG() error {
	if cg.post != nil {
		return nil
	}
	lib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return fmt.Errorf("load CoreGraphics: %w", err)
	}
	purego.RegisterLibFunc(&cg.keyEvent, lib, "CGEventCreateKeyboardEvent")
	purego.RegisterLibFunc(&cg.scrollEvent, lib, "CGEventCreateScrollWheelEvent2")
	purego.RegisterLibFunc(&cg.setFlags, lib, "CGEventSetFlags")
	purego.RegisterLibFunc(&cg.post, lib, "CGEventPost")
	return nil
}

func postKey(keycode uint16, down bool, flags uint64) error {
	ev := cg.keyEvent(0, keycode, down)
	if ev == 0 {
		return errors.New("CGEventCreateKeyboardEvent failed")
	}
	cg.setFlags(ev, flags)
	cg.post(hidEventTap, ev)
	return nil
}

// pressHotkey presses the default item summary hotkey, Ctrl+D or (pinned) Ctrl+Alt+D.
func pressHotkey(pinned bool) error {
	if err := loadCG(); err != nil {
		return err
	}
	if pinned {
		return errors.Join(
			postKey(kVKControl, true, flagControl), postKey(kVKOption, true, flagControl|flagOption),
			postKey(kVKD, true, flagControl|flagOption), postKey(kVKD, false, flagControl|flagOption),
			postKey(kVKOption, false, flagControl), postKey(kVKControl, false, 0),
		)
	}
	return errors.Join(
		postKey(kVKControl, true, flagControl),
		postKey(kVKD, true, flagControl), postKey(kVKD, false, flagControl),
		postKey(kVKControl, false, 0),
	)
}

// ctrlWheel puts Ctrl down until the test ends and returns turn, which turns the wheel one notch.
func ctrlWheel(t *testing.T) (turn func(up bool)) {
	t.Helper()
	require.NoError(t, loadCG())
	t.Cleanup(func() { _ = postKey(kVKControl, false, 0) })
	require.NoError(t, postKey(kVKControl, true, flagControl))
	return func(up bool) {
		lines := int32(1)
		if !up {
			lines = -1
		}
		ev := cg.scrollEvent(0, lineUnits, 1, lines, 0, 0)
		require.NotZero(t, ev)
		cg.setFlags(ev, flagControl)
		cg.post(hidEventTap, ev)
	}
}

func gameIsFrontApp(t *testing.T, _ *appProcess, game *gameProcess) bool {
	// Not the app's own view: its tracker ignores windows above the normal layer, such as its own.
	t.Helper()
	front, err := exec.CommandContext(t.Context(), "lsappinfo", "front").Output()
	require.NoError(t, err)
	out, err := exec.CommandContext(t.Context(), "lsappinfo", "info", "-only", "pid", strings.TrimSpace(string(front))).Output()
	require.NoError(t, err)
	return strings.HasSuffix(strings.TrimSpace(string(out)), fmt.Sprintf("=%d", game.cmd.Process.Pid))
}
