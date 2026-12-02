//go:build linux

package wayland

import (
	"errors"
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
