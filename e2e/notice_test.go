//go:build e2e

package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestReadyNotice checks the notice Divvy shows over the game window when it finds it: it
// appears without taking the game's focus, then goes away by itself.
func TestReadyNotice(t *testing.T) {
	session := newSession(t)
	app := session.Start(t)
	app.WaitOverlayLoaded(t)
	app.WaitDOM(t, "notice", `main[data-route="notice"]`, timeout(), func(d domReply) bool { return d.Exists })
	game := startGame(t, fixture("rare-ring.txt"))
	defer game.Stop()

	steps(t,
		step{
			"ShowsOverGameWhenGameWindowAppears",
			func(t *testing.T) {
				app.WaitState(t, "the ready notice", 10*time.Second, func(s appState) bool { return s.NoticeVisible })
				d := app.WaitDOM(t, "notice", `[data-testid="ready-notice"]`, 5*time.Second, func(d domReply) bool {
					return d.Visible && strings.Contains(d.Text, "Divvy")
				})
				assert.Contains(t, d.Text, "Ready and running in the background")
				r, err := app.command("painted notice", 5*time.Second)
				require.NoError(t, err)
				require.Equal(t, "ok", r, "the notice's web view drew no frame")
				app.Screenshot(t, "notice", "notice")
			},
		},
		step{
			"LeavesKeyboardFocusWithGame",
			func(t *testing.T) {
				assert.True(t, gameIsFrontApp(t, app, game))
			},
		},
		step{
			"HidesByItself",
			func(t *testing.T) {
				app.WaitState(t, "the ready notice hidden", 10*time.Second, func(s appState) bool { return !s.NoticeVisible })
			},
		},
	)
}
