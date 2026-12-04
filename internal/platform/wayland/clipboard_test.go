//go:build linux

package wayland

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type call struct {
	name  string
	stdin string
	args  []string
}

func fakeClipboard(reply func(c call) ([]byte, error)) (*wlClipboard, *[]call) {
	var calls []call
	return &wlClipboard{paste: "wl-paste", copy: "wl-copy", run: func(name string, stdin []byte, args ...string) ([]byte, error) {
		c := call{name: name, stdin: string(stdin), args: args}
		calls = append(calls, c)
		return reply(c)
	}}, &calls
}

func TestWLClipboardReadsText(t *testing.T) {
	c, calls := fakeClipboard(func(call) ([]byte, error) { return []byte("Item Class: Rings\n"), nil })
	text, ok, err := c.Text()
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "Item Class: Rings\n", text)
	assert.Equal(t, []string{"--no-newline", "--type", "text"}, (*calls)[0].args)
}

func TestWLClipboardEmptyIsNotAnError(t *testing.T) {
	c, _ := fakeClipboard(func(call) ([]byte, error) { return nil, errors.New("Nothing is copied") })
	_, ok, err := c.Text()
	require.NoError(t, err)
	assert.False(t, ok)

	c, _ = fakeClipboard(func(call) ([]byte, error) { return nil, errors.New("compositor does not support data-control") })
	_, _, err = c.Text()
	assert.Error(t, err)
}

func TestWLClipboardWritesAndClears(t *testing.T) {
	c, calls := fakeClipboard(func(call) ([]byte, error) { return nil, nil })
	require.NoError(t, c.SetText("@player hi"))
	require.NoError(t, c.Clear())
	assert.Equal(t, call{name: "wl-copy", stdin: "@player hi", args: []string{"--type", "text/plain;charset=utf-8"}}, (*calls)[0])
	assert.Equal(t, []string{"--clear"}, (*calls)[1].args)
}

func TestWLClipboardDetectsNonText(t *testing.T) {
	testCases := []struct {
		name     string
		have     string
		expected bool
	}{
		{
			"ImageOnly",
			"image/png\n",
			true,
		},
		{
			"ImageAndText",
			"image/png\ntext/plain;charset=utf-8",
			false,
		},
		{
			"X11TextTargets",
			"UTF8_STRING\nTEXT\n",
			false,
		},
		{
			"NoTypes",
			"",
			false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := fakeClipboard(func(call) ([]byte, error) { return []byte(tc.have), nil })
			assert.Equal(t, tc.expected, c.HasNonText())
		})
	}
}

// A command that leaves a child holding its output open (as wl-copy does, to serve the
// clipboard) still returns once it exits.
func TestRunCmdReturnsWhenAChildKeepsTheOutputOpen(t *testing.T) {
	start := time.Now()
	_, err := runCmd("sh", nil, "-c", "sleep 30 & echo served")
	require.NoError(t, err)
	assert.Less(t, time.Since(start), 5*time.Second)
}

func TestWLClipboardWrapsCommandFailures(t *testing.T) {
	c, _ := fakeClipboard(func(call) ([]byte, error) { return nil, errors.New("no data-control") })
	require.EqualError(t, c.SetText("x"), "backend error: wl-copy: no data-control")
	require.EqualError(t, c.Clear(), "backend error: wl-copy --clear: no data-control")
	assert.False(t, c.HasNonText(), "an unreadable clipboard is not reported as an image")

	c, _ = fakeClipboard(func(call) ([]byte, error) { return nil, nil })
	text, ok, err := c.Text()
	require.NoError(t, err)
	assert.False(t, ok, "empty output is an empty clipboard")
	assert.Empty(t, text)
}

func TestDetectWLClipboardNeedsBothCommands(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	assert.Nil(t, detectWLClipboard())

	paste := filepath.Join(dir, "wl-paste")
	require.NoError(t, os.WriteFile(paste, []byte("#!/bin/sh\n"), 0o755))
	assert.Nil(t, detectWLClipboard(), "wl-copy missing")

	cp := filepath.Join(dir, "wl-copy")
	require.NoError(t, os.WriteFile(cp, []byte("#!/bin/sh\n"), 0o755))
	c := detectWLClipboard()
	require.NotNil(t, c)
	assert.Equal(t, paste, c.paste)
	assert.Equal(t, cp, c.copy)
	assert.NotNil(t, c.run)
}

func TestRunCmdPassesStdinAndReportsStderr(t *testing.T) {
	out, err := runCmd("sh", []byte("from stdin"), "-c", "cat")
	require.NoError(t, err)
	assert.Equal(t, "from stdin", string(out))

	_, err = runCmd("sh", nil, "-c", "echo '  Nothing is copied  ' >&2; exit 1")
	require.EqualError(t, err, "Nothing is copied")
	assert.True(t, isEmptyClipboard(err))

	_, err = runCmd("sh", nil, "-c", "exit 3")
	var exit *exec.ExitError
	require.ErrorAs(t, err, &exit, "without stderr, the exit status")
	assert.Equal(t, 3, exit.ExitCode())
}
