//go:build linux && waylandtest

package wayland

import (
	"bufio"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

// Self-skipping without sway, vkcube or a layer built by layer/build.sh. vkcube stands in for
// the game: Escape quits it, unless the layer keeps the key from it.
func TestVulkanLayerTakesHotkeysFromTheFocusedGame(t *testing.T) {
	for _, tool := range []string{"sway", "vkcube"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not installed")
		}
	}
	layerDir, err := filepath.Abs("../../../target/layer")
	require.NoError(t, err)
	if _, err := os.Stat(filepath.Join(layerDir, "libdivvy_layer.so")); err != nil {
		t.Skip("layer not built: run layer/build.sh")
	}

	runtimeDir := t.TempDir()
	require.NoError(t, os.Chmod(runtimeDir, 0o700))
	ready := filepath.Join(runtimeDir, "ready")
	require.NoError(t, syscall.Mkfifo(ready, 0o600))
	config := filepath.Join(runtimeDir, "sway.conf")
	require.NoError(t, os.WriteFile(config,
		[]byte("xwayland disable\nfor_window [all] fullscreen enable\nexec sh -c 'echo $WAYLAND_DISPLAY > "+ready+"'\n"), 0o600))
	sway := exec.CommandContext(t.Context(), "sway", "-c", config)
	sway.Env = append(cleanEnv(), "WLR_BACKENDS=headless", "WLR_LIBINPUT_NO_DEVICES=1", "XDG_RUNTIME_DIR="+runtimeDir)
	require.NoError(t, sway.Start())
	swayDone := make(chan error, 1)
	go func() { swayDone <- sway.Wait() }()
	defer func() { _ = sway.Process.Kill(); <-swayDone }()
	displayName := make(chan string, 1)
	go func() {
		// Blocks until sway runs its exec, once its globals are up.
		b, _ := os.ReadFile(ready)
		displayName <- strings.TrimSpace(string(b))
	}()
	var display string
	select {
	case display = <-displayName:
	case err := <-swayDone:
		t.Skipf("headless sway did not start: %v", err)
	}

	name := "divvy-layer-test-" + strconv.Itoa(os.Getpid())
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", "@"+name)
	require.NoError(t, err)
	defer ln.Close()

	vkcube := exec.CommandContext(t.Context(), "vkcube", "--wsi", "wayland")
	vkcube.Env = append(cleanEnv(), "XDG_RUNTIME_DIR="+runtimeDir, "WAYLAND_DISPLAY="+display,
		"SteamGameId=2694490", "VK_ADD_IMPLICIT_LAYER_PATH="+layerDir, "DIVVY_LAYER_SOCKET="+name)
	vkcube.Stderr = os.Stderr
	require.NoError(t, vkcube.Start())
	defer func() { _ = vkcube.Process.Kill(); _ = vkcube.Wait() }()

	// Hang guards only: each wait ends on the layer's own report.
	hangGuard := time.Now().Add(30 * time.Second)
	require.NoError(t, ln.(*net.UnixListener).SetDeadline(hangGuard))
	conn, err := ln.Accept()
	require.NoError(t, err, "the layer in vkcube connects")
	defer conn.Close()
	require.NoError(t, conn.SetReadDeadline(hangGuard))
	lines := bufio.NewScanner(conn)
	covers := false
	// The layer reports the game's size whenever it changes: next takes those reports aside.
	next := func() string {
		t.Helper()
		for {
			require.True(t, lines.Scan(), "a line from the layer: %v", lines.Err())
			size, ok := strings.CutPrefix(lines.Text(), "window ")
			if !ok {
				return lines.Text()
			}
			covers = strings.HasSuffix(size, " 1")
		}
	}
	assert.Equal(t, "hello "+strconv.Itoa(vkcube.Process.Pid)+" wayland", next())
	_, err = conn.Write([]byte(layerBindLine([]keyBinding{
		{id: "price-check", chord: platform.NewChord("KeyD", platform.Ctrl)},
		{id: "chat-1", chord: platform.NewChord("F5")},
		{id: "quit", chord: platform.NewChord("Escape")},
	}) + "\n"))
	require.NoError(t, err)
	// The seat has a keyboard, so the layer can follow it, only once a virtual keyboard exists.
	vk := &virtualKeyboard{display: filepath.Join(runtimeDir, display)}
	require.NoError(t, vk.ensureReady())
	// vkcube makes its keyboard after its surface: the layer hooks it on a later frame.
	assert.ElementsMatch(t, []string{"focus 1", "hooked 1"}, []string{next(), next()})

	// Ctrl reaches the passive hook too, as Divvy's Ctrl+wheel needs it.
	require.NoError(t, vk.SendChord(platform.NewChord("KeyD", platform.Ctrl)))
	assert.Equal(t, "input key 29 1", next())
	assert.Equal(t, "pointer -", next(), "the seat has no pointer")
	assert.Equal(t, "press price-check", next())
	assert.Equal(t, "release price-check", next())
	assert.Equal(t, "input key 29 0", next())

	require.NoError(t, vk.SendChord(platform.NewChord("KeyD", platform.Ctrl, platform.Shift)))
	assert.Equal(t, "input key 29 1", next())
	assert.Equal(t, "input key 29 0", next())
	require.NoError(t, vk.SendChord(platform.NewChord("F5")))
	assert.Equal(t, "pointer -", next())
	assert.Equal(t, "press chat-1", next(), "Ctrl+Shift+D matched nothing")
	assert.Equal(t, "release chat-1", next())

	require.NoError(t, vk.SendChord(platform.NewChord("Escape")))
	assert.Equal(t, "input key 1 1", next())
	assert.Equal(t, "pointer -", next())
	assert.Equal(t, "press quit", next())
	assert.Equal(t, "input key 1 0", next())
	assert.Equal(t, "release quit", next())
	// The layer answers on vkcube's frames. Had vkcube seen Escape, it would draw at most one
	// more frame, so the second answer would never come.
	for range 2 {
		_, err = conn.Write([]byte("ping\n"))
		require.NoError(t, err)
		assert.Equal(t, "pong", next(), "vkcube still runs")
	}

	// sway makes vkcube fullscreen, so once vkcube has resized, it covers the output.
	for !covers {
		require.True(t, lines.Scan(), "the game's size: %v", lines.Err())
		size, ok := strings.CutPrefix(lines.Text(), "window ")
		covers = ok && strings.HasSuffix(size, " 1")
	}
}

// A game drawing through X11 only says so, so that Divvy can run in X11 mode for it: here vkcube
// on headless sway's XWayland.
func TestVulkanLayerReportsAGameDrawingThroughX11(t *testing.T) {
	for _, tool := range []string{"sway", "Xwayland", "vkcube"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not installed")
		}
	}
	layerDir, err := filepath.Abs("../../../target/layer")
	require.NoError(t, err)
	if _, err := os.Stat(filepath.Join(layerDir, "libdivvy_layer.so")); err != nil {
		t.Skip("layer not built: run layer/build.sh")
	}

	runtimeDir := t.TempDir()
	require.NoError(t, os.Chmod(runtimeDir, 0o700))
	ready := filepath.Join(runtimeDir, "ready")
	require.NoError(t, syscall.Mkfifo(ready, 0o600))
	config := filepath.Join(runtimeDir, "sway.conf")
	require.NoError(t, os.WriteFile(config, []byte("xwayland force\nexec sh -c 'echo $DISPLAY > "+ready+"'\n"), 0o600))
	sway := exec.CommandContext(t.Context(), "sway", "-c", config)
	sway.Env = append(cleanEnv(), "WLR_BACKENDS=headless", "WLR_LIBINPUT_NO_DEVICES=1", "XDG_RUNTIME_DIR="+runtimeDir)
	require.NoError(t, sway.Start())
	swayDone := make(chan error, 1)
	go func() { swayDone <- sway.Wait() }()
	defer func() { _ = sway.Process.Kill(); <-swayDone }()
	displayName := make(chan string, 1)
	go func() {
		// Blocks until sway runs its exec, once XWayland is up.
		b, _ := os.ReadFile(ready)
		displayName <- strings.TrimSpace(string(b))
	}()
	var display string
	select {
	case display = <-displayName:
	case err := <-swayDone:
		t.Skipf("headless sway did not start: %v", err)
	}

	name := "divvy-layer-x11-test-" + strconv.Itoa(os.Getpid())
	vkcube := exec.CommandContext(t.Context(), "vkcube", "--wsi", "xcb")
	vkcube.Env = append(cleanEnv(), "XDG_RUNTIME_DIR="+runtimeDir, "DISPLAY="+display,
		"SteamGameId=2694490", "VK_ADD_IMPLICIT_LAYER_PATH="+layerDir, "DIVVY_LAYER_SOCKET="+name)
	vkcube.Stderr = os.Stderr
	require.NoError(t, vkcube.Start())
	defer func() { _ = vkcube.Process.Kill(); _ = vkcube.Wait() }()

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", "@"+name)
	require.NoError(t, err)
	defer ln.Close()
	// Hang guards only: each wait ends on the layer's report.
	require.NoError(t, ln.(*net.UnixListener).SetDeadline(time.Now().Add(30*time.Second)))
	conn, err := ln.Accept()
	require.NoError(t, err, "the layer in vkcube connects")
	defer conn.Close()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(30*time.Second)))
	line, err := bufio.NewReader(conn).ReadString('\n')
	require.NoError(t, err)
	assert.Equal(t, "hello "+strconv.Itoa(vkcube.Process.Pid)+" x11\n", line)
}
