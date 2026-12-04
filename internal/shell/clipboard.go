package shell

import (
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

// Clipboard implements platform.Clipboard with Wails' clipboard (it runs on the UI thread).
type Clipboard struct{ cb textClipboard }

// textClipboard is the part of Wails' clipboard manager Clipboard uses.
type textClipboard interface {
	Text() (string, bool)
	SetText(text string) bool
}

// NewClipboard returns a clipboard on app.
func NewClipboard(a *application.App) Clipboard { return Clipboard{cb: a.Clipboard} }

var _ platform.Clipboard = Clipboard{}

// Text returns the clipboard text; ok is false when it holds none.
func (c Clipboard) Text() (string, bool, error) {
	text, ok := c.cb.Text()
	if !ok || text == "" {
		return "", false, nil
	}
	return text, true, nil
}

// SetText replaces the clipboard with text.
func (c Clipboard) SetText(text string) error {
	if !c.cb.SetText(text) {
		return platform.Backend("clipboard: could not set text")
	}
	return nil
}

// Clear empties the clipboard.
func (c Clipboard) Clear() error { return c.SetText("") }

// HasNonText is false: Wails cannot tell whether the clipboard holds an image.
func (c Clipboard) HasNonText() bool { return false }
