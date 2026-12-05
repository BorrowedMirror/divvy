package shell

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

type fakeClipboard struct {
	text   string
	ok     bool
	setOK  bool
	writes []string
}

func (f *fakeClipboard) Text() (string, bool) { return f.text, f.ok }

func (f *fakeClipboard) SetText(text string) bool {
	f.writes = append(f.writes, text)
	return f.setOK
}

func TestClipboardText(t *testing.T) {
	for _, tc := range []struct {
		name     string
		cb       fakeClipboard
		wantText string
		wantOK   bool
	}{
		{name: "text", cb: fakeClipboard{text: "Rarity: Rare", ok: true}, wantText: "Rarity: Rare", wantOK: true},
		{name: "no text", cb: fakeClipboard{}},
		{name: "empty text", cb: fakeClipboard{ok: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := Clipboard{cb: &tc.cb}
			text, ok, err := c.Text()
			require.NoError(t, err)
			assert.Equal(t, tc.wantText, text)
			assert.Equal(t, tc.wantOK, ok)
		})
	}
}

func TestClipboardSetTextAndClear(t *testing.T) {
	cb := &fakeClipboard{setOK: true}
	c := Clipboard{cb: cb}
	require.NoError(t, c.SetText("hello"))
	require.NoError(t, c.Clear())
	assert.Equal(t, []string{"hello", ""}, cb.writes)
	assert.False(t, c.HasNonText())

	cb.setOK = false
	err := c.SetText("hello")
	require.ErrorIs(t, err, platform.ErrBackend)
	assert.Contains(t, err.Error(), "could not set text")
	require.ErrorIs(t, c.Clear(), platform.ErrBackend)
}

func TestNewClipboardUsesTheApplicationClipboard(t *testing.T) {
	a := newTestApp()
	assert.Same(t, a.Clipboard, NewClipboard(a).cb)
}
