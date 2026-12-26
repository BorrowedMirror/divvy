package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/config"
	"github.com/BorrowedMirror/divvy/internal/core"
	"github.com/BorrowedMirror/divvy/internal/ipc"
	"github.com/BorrowedMirror/divvy/internal/platform"
	"github.com/BorrowedMirror/divvy/internal/platform/platformtest"
)

// failingHotkeys is the fake hotkey host whose UnregisterAll fails from its failFrom-th call on
// (0: never).
type failingHotkeys struct {
	*platformtest.HotkeyHost

	mu       sync.Mutex
	calls    int
	failFrom int
}

func (h *failingHotkeys) failUnregisterFrom(call int) {
	h.mu.Lock()
	h.calls, h.failFrom = 0, call
	h.mu.Unlock()
}

func (h *failingHotkeys) UnregisterAll() error {
	h.mu.Lock()
	h.calls++
	fail := h.failFrom > 0 && h.calls >= h.failFrom
	h.mu.Unlock()
	if fail {
		return platform.Backend("ungrab failed")
	}
	return h.HotkeyHost.UnregisterAll()
}

// plainHotkeys hides the fake's [platform.HotkeySuspender].
type plainHotkeys struct{ platform.HotkeyHost }

type failingEvents struct{ platform.HotkeyHost }

func (failingEvents) Events() (<-chan platform.HotkeyEvent, error) {
	return nil, errors.New("no event stream")
}

func corePriceWithURL(u string) core.PriceSummary { return core.PriceSummary{TradeURL: &u} }

type closingEvents struct {
	platform.HotkeyHost
	ch chan platform.HotkeyEvent
}

func (h closingEvents) Events() (<-chan platform.HotkeyEvent, error) { return h.ch, nil }

func withSettings(st *State, change func(s *config.Settings)) {
	s := st.Settings()
	change(&s)
	st.setSettings(s)
}

func TestHotkeyBindingsSkipBlankCommands(t *testing.T) {
	s := config.DefaultSettings()
	s.Chat.Commands = []config.ChatCommand{{Text: "  ", Chord: platform.NewChord("F1")}, {Text: "/hideout", Chord: platform.NewChord("F2")}}
	s.Stash.Searches = []config.StashSearch{{Text: "", Chord: platform.NewChord("F3")}, {Text: "ring", Chord: platform.NewChord("F4")}}
	var actions []platform.HotkeyAction
	for _, b := range hotkeyBindings(&s) {
		actions = append(actions, b.Action)
	}
	assert.Contains(t, actions, platform.ChatAction(1))
	assert.Contains(t, actions, platform.StashSearchAction(1))
	assert.NotContains(t, actions, platform.ChatAction(0))
	assert.NotContains(t, actions, platform.StashSearchAction(0))
}

func TestRegisterHotkeysWithoutGlobalHotkeysDoesNothing(t *testing.T) {
	a, _, h := newTestApp(t, platformtest.Options{Caps: platform.Capabilities{Clipboard: true}})
	require.NoError(t, a.RegisterSettingsHotkeys())
	assert.Empty(t, h.Hotkeys.Registered())
	a.st.platform = nil
	require.NoError(t, a.RegisterSettingsHotkeys())
}

func TestRegisterHotkeysReportsUnregisterFailures(t *testing.T) {
	a, _, h := newTestApp(t, platformtest.Options{Window: game()})
	hk := &failingHotkeys{HotkeyHost: h.Hotkeys}
	a.st.platform.Hotkeys = hk
	hk.failUnregisterFrom(1)
	require.ErrorContains(t, a.RegisterSettingsHotkeys(), "ungrab failed")

	// Registered, then released again while the game is not focused: that release fails.
	a.st.followFocus.Store(true)
	h.WindowTracker.SetFocused(false)
	hk.failUnregisterFrom(2)
	require.ErrorContains(t, a.RegisterSettingsHotkeys(), "ungrab failed")
}

func TestSyncHotkeysToFocusRecordsFailures(t *testing.T) {
	a, _, h := newTestApp(t, platformtest.Options{Window: game()})
	hk := &failingHotkeys{HotkeyHost: h.Hotkeys}
	a.st.platform.Hotkeys = hk
	a.st.followFocus.Store(true)
	h.WindowTracker.SetFocused(false)
	hk.failUnregisterFrom(1)
	a.SyncHotkeysToFocus()
	errs := a.st.recentErrors()
	require.Len(t, errs, 1)
	assert.Contains(t, errs[0], "ungrab failed")
}

func TestHotkeyRecheckRecordsRegistrationFailures(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.st.followFocus.Store(true)
		h.WindowTracker.SetFocused(false)
		a.st.overlayVisible.Store(true)
		a.SyncHotkeysToFocus()
		h.Hotkeys.Block(a.st.Settings().Hotkeys.PriceCheck)
		d.overlay.Focus()
		wait(focusRecheck)
		errs := a.st.recentErrors()
		require.Len(t, errs, 1)
		assert.Contains(t, errs[0], "hotkeys")
	})
}

func TestHotkeyRecheckNeedsAWantedFocus(t *testing.T) {
	a, _, h := newTestApp(t, platformtest.Options{Window: game()})
	a.st.followFocus.Store(true)
	h.WindowTracker.SetFocused(false)
	a.recheckHotkeys()
	assert.Empty(t, h.Hotkeys.Registered(), "neither the game nor a Divvy window has focus")
	a.st.platform = nil
	a.recheckHotkeys()
}

func TestHotkeyLoopNeedsAnEventStream(t *testing.T) {
	a, _, h := newTestApp(t, platformtest.Options{})
	a.st.platform.Hotkeys = failingEvents{h.Hotkeys}
	a.RunHotkeyLoop(t.Context())
	errs := a.st.recentErrors()
	require.Len(t, errs, 1)
	assert.Contains(t, errs[0], "hotkey events unavailable")

	a.st.platform = nil
	a.RunHotkeyLoop(t.Context())
	assert.Len(t, a.st.recentErrors(), 1)
}

func TestHotkeyLoopStopsWithItsContext(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		ctx, cancel := context.WithCancel(t.Context())
		a.RunHotkeyLoop(ctx)
		cancel()
		synctest.Wait()
		h.Hotkeys.Fire(platform.Action(platform.OpenSettings))
		synctest.Wait()
		assert.False(t, d.settings.IsVisible(), "nobody listens any more")
	})
}

func TestHotkeyLoopEndsWithItsEventStream(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		events := closingEvents{HotkeyHost: h.Hotkeys, ch: make(chan platform.HotkeyEvent, 1)}
		a.st.platform.Hotkeys = events
		// Never cancelled: the bubble deadlocks unless the loop returns when the stream closes.
		a.RunHotkeyLoop(context.WithoutCancel(t.Context()))
		events.ch <- platform.HotkeyEvent{Action: platform.Action(platform.OpenSettings)}
		synctest.Wait()
		assert.True(t, d.settings.IsVisible())
		close(events.ch)
	})
}

func TestPriceCheckHotkeyCopiesTheItem(t *testing.T) {
	item := corpusText(t, "gloves/rare-stocky-mitts")
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game(), ItemText: item, AdvancedText: item})
		a.PressHotkey(platform.Action(platform.PriceCheckPinned))
		synctest.Wait()
		assert.True(t, d.overlay.IsVisible())
		assert.True(t, a.st.pinned.Load())
		assert.Len(t, d.named(ipc.EventItemCopied), 1)
	})
}

func TestCompositorKeysNeedASuspender(t *testing.T) {
	st := newTestState(t)
	st.backend = platform.BackendWayland
	a, _, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
	a.st.platform.Hotkeys = plainHotkeys{h.Hotkeys}
	h.WindowTracker.SetFocused(false)
	a.SyncHotkeysToFocus()
	assert.False(t, h.Hotkeys.Suspended(), "a host that cannot suspend keeps its keys")
}

func TestUnknownHotkeyActionsDoNothing(t *testing.T) {
	a, d, _ := newTestApp(t, platformtest.Options{Window: game()})
	a.PressHotkey(platform.HotkeyAction{Kind: platform.HotkeyKind("nope")})
	assert.False(t, d.settings.IsVisible())
	assert.False(t, d.overlay.IsVisible())
	assert.Empty(t, a.st.recentErrors())
}

func TestOpenTradeHotkeyOpensTheLastSearch(t *testing.T) {
	a, d, _ := newTestApp(t, platformtest.Options{Window: game()})
	a.PressHotkey(platform.Action(platform.OpenTrade))
	errs := a.st.recentErrors()
	require.Len(t, errs, 1)
	assert.Contains(t, errs[0], "no price check with a trade search yet")

	const u = "https://www.pathofexile.com/trade2/search/poe2/Standard/Q1"
	a.st.setLastPrice(corePriceWithURL(u))
	a.PressHotkey(platform.Action(platform.OpenTrade))
	assert.Equal(t, []string{u}, d.openedURLs())

	a.st.setLastPrice(corePriceWithURL("https://example.com/trade2/x"))
	a.PressHotkey(platform.Action(platform.OpenTrade))
	errs = a.st.recentErrors()
	require.Len(t, errs, 2)
	assert.Contains(t, errs[1], "open on trade site")
}

func TestStashSearchHotkeyPastesTheSearchAndRestoresTheClipboard(t *testing.T) {
	st := newTestState(t)
	withSettings(st, func(s *config.Settings) { s.Stash.Searches = []config.StashSearch{{Text: "ring"}} })
	synctest.Test(t, func(t *testing.T) {
		a, _, h := newTestAppOn(t, st, platformtest.Options{Window: game(), Clipboard: "mine"})
		a.PressHotkey(platform.StashSearchAction(0))
		wait(time.Second)
		assert.Equal(t, []platform.Chord{
			platform.NewChord("KeyF", platform.Ctrl), platform.NewChord("KeyA", platform.Ctrl),
			platform.NewChord("KeyV", platform.Ctrl), platform.NewChord("Enter"),
		}, h.InputSimulator.Sent())
		assert.Contains(t, h.Clipboard.History(), platformtest.ClipboardOp{Kind: platformtest.OpSet, Text: "ring"})
		text, _ := h.Clipboard.Peek()
		assert.Equal(t, "mine", text, "restored")

		a.PressHotkey(platform.StashSearchAction(3))
		wait(time.Second)
		assert.Len(t, h.InputSimulator.Sent(), 4, "no such search")
	})
}

func TestMacroSetsTheClipboardBeforeTheFirstKey(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, _, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.runMacro(func() ([]macroStep, error) { return chatSteps("/invite @last now", true, chatContext{}) })
		synctest.Wait()
		text, _ := h.Clipboard.Peek()
		assert.Equal(t, "/invite ", text)
		assert.Empty(t, h.InputSimulator.Sent())

		wait(time.Second)
		assert.Equal(t, []platform.Chord{
			platform.NewChord("Enter", platform.Ctrl), platform.NewChord("Home"), platform.NewChord("Delete"),
			platform.NewChord("KeyV", platform.Ctrl), platform.NewChord("End"),
			platform.NewChord("KeyV", platform.Ctrl), platform.NewChord("Enter"),
		}, h.InputSimulator.Sent())
		assert.Contains(t, h.Clipboard.History(), platformtest.ClipboardOp{Kind: platformtest.OpSet, Text: "now"})
	})
}

func TestChatHotkeyClearsAClipboardThatHeldNothing(t *testing.T) {
	st := newTestState(t)
	withSettings(st, func(s *config.Settings) {
		s.Chat.Commands = []config.ChatCommand{{Text: "/hideout", Send: true}}
	})
	synctest.Test(t, func(t *testing.T) {
		a, _, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.PressHotkey(platform.ChatAction(0))
		wait(time.Second)
		assert.Equal(t, []platform.Chord{
			platform.NewChord("Enter"), platform.NewChord("KeyA", platform.Ctrl),
			platform.NewChord("KeyV", platform.Ctrl), platform.NewChord("Enter"),
		}, h.InputSimulator.Sent())
		history := h.Clipboard.History()
		require.NotEmpty(t, history)
		assert.Equal(t, platformtest.ClipboardOp{Kind: platformtest.OpClear}, history[len(history)-1])

		a.PressHotkey(platform.ChatAction(9))
		wait(time.Second)
		assert.Len(t, h.InputSimulator.Sent(), 4, "no such command")
	})
}

func TestChatHotkeyFillsPlaceholdersFromTheGameLog(t *testing.T) {
	log := filepath.Join(t.TempDir(), "Client.txt")
	require.NoError(t, os.WriteFile(log, []byte(
		"2026/11/06 11:15:34 1 2 [INFO Client 348] [SCENE] Set Source [Felled Hideout]\n"+
			"2026/11/06 11:16:00 1 2 [INFO Client 348] @From Seller_One: hi\n"), 0o600))
	st := newTestState(t)
	withSettings(st, func(s *config.Settings) {
		s.Chat.GameLog = log
		s.Chat.Commands = []config.ChatCommand{{Text: "/invite @last in @area"}}
	})
	synctest.Test(t, func(t *testing.T) {
		a, _, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.PressHotkey(platform.ChatAction(0))
		wait(time.Second)
		assert.Contains(t, h.Clipboard.History(), platformtest.ClipboardOp{Kind: platformtest.OpSet, Text: "/invite Seller_One in Felled Hideout"})
		assert.Len(t, h.InputSimulator.Sent(), 3, "not sent")
	})
}

func TestChatHotkeyWithoutTheGameLogIsRecorded(t *testing.T) {
	st := newTestState(t)
	withSettings(st, func(s *config.Settings) {
		s.Chat.GameLog = filepath.Join(t.TempDir(), "missing.txt")
		s.Chat.Commands = []config.ChatCommand{{Text: "/global @area"}}
	})
	synctest.Test(t, func(t *testing.T) {
		a, _, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.PressHotkey(platform.ChatAction(0))
		wait(time.Second)
		assert.Empty(t, h.InputSimulator.Sent())
		errs := a.st.recentErrors()
		require.Len(t, errs, 1)
		assert.Contains(t, errs[0], errChatNoArea.Error())
	})
}

func TestChatMacroStillRunsWhenTheGameLogCannotBeRead(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("root, and Windows, read a file without permissions")
	}
	log := filepath.Join(t.TempDir(), "Client.txt")
	require.NoError(t, os.WriteFile(log, nil, 0o000))
	a, _, _ := newTestApp(t, platformtest.Options{})
	withSettings(a.st, func(s *config.Settings) { s.Chat.GameLog = log })
	steps, err := a.chatMacro("@last thanks", true)
	require.NoError(t, err, "one @last works without the log")
	assert.Equal(t, press("Enter", platform.Ctrl), steps[0])
}

func TestMacrosOnlyRunWhileTheGameIsFocused(t *testing.T) {
	st := newTestState(t)
	withSettings(st, func(s *config.Settings) { s.Stash.Searches = []config.StashSearch{{Text: "ring"}} })
	synctest.Test(t, func(t *testing.T) {
		a, _, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		h.WindowTracker.SetFocused(false)
		a.PressHotkey(platform.StashSearchAction(0))
		wait(time.Second)
		assert.Empty(t, h.InputSimulator.Sent())
	})
}

func TestMacroKeyFailuresAreRecorded(t *testing.T) {
	st := newTestState(t)
	withSettings(st, func(s *config.Settings) { s.Stash.Searches = []config.StashSearch{{Text: "ring"}} })
	synctest.Test(t, func(t *testing.T) {
		a, _, h := newTestAppOn(t, st, platformtest.Options{Window: game(), Clipboard: "mine"})
		h.InputSimulator.SetFailing(true)
		a.PressHotkey(platform.StashSearchAction(0))
		wait(time.Second)
		errs := a.st.recentErrors()
		require.Len(t, errs, 1)
		assert.Contains(t, errs[0], "chat command / stash search")
		text, _ := h.Clipboard.Peek()
		assert.Equal(t, "mine", text, "nothing was pasted")
	})
}

func TestMacroClipboardFailuresAreRecorded(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, _, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.runMacro(func() ([]macroStep, error) {
			// Read before the macro runs, the clipboard fails from the paste on.
			h.Clipboard.SetFailing(true)
			return []macroStep{pasteStep("ring")}, nil
		})
		wait(time.Second)
		errs := a.st.recentErrors()
		require.Len(t, errs, 2)
		assert.Contains(t, errs[0], "chat command / stash search")
		assert.Contains(t, errs[1], "restore clipboard")
	})
}

func TestMacroStopsWhenTheAppShutsDown(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		p, h := platformtest.New(platformtest.Options{Window: game()})
		st.platform = &p
		ctx, cancel := context.WithCancel(t.Context())
		f := NewFlow(ctx, st, &fakeDesktop{})
		f.runMacro(func() ([]macroStep, error) { return stashSteps("ring"), nil })
		synctest.Wait()
		cancel()
		synctest.Wait()
		assert.Empty(t, h.InputSimulator.Sent(), "no key goes out once the app is gone")
		assert.Empty(t, st.recentErrors())
	})
}

func TestATakenNewHotkeyDoesNotCostTheOthers(t *testing.T) {
	a, _, h := newTestApp(t, platformtest.Options{Window: game()})
	h.Hotkeys.Block(platform.NewChord("KeyP", platform.Ctrl))
	require.Error(t, a.RegisterSettingsHotkeys())
	bound := h.Hotkeys.Registered()
	for _, action := range []platform.HotkeyAction{
		platform.Action(platform.ItemSummary), platform.Action(platform.OpenSettings), platform.ChatAction(0),
	} {
		assert.Contains(t, bound, action)
	}
}

func TestHotkeysAreReleasedOutsideTheGameAfterAConflict(t *testing.T) {
	a, _, h := newTestApp(t, platformtest.Options{})
	a.st.followFocus.Store(true)
	h.Hotkeys.Block(platform.NewChord("KeyP", platform.Ctrl))
	require.Error(t, a.RegisterSettingsHotkeys())
	assert.Empty(t, h.Hotkeys.Registered())
}
