// Command divvy is the Divvy desktop app: a Path of Exile 2 price-check overlay.
package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"slices"
	"sync/atomic"
	"syscall"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/BorrowedMirror/divvy/internal/app"
	"github.com/BorrowedMirror/divvy/internal/autostart"
	"github.com/BorrowedMirror/divvy/internal/config"
	"github.com/BorrowedMirror/divvy/internal/data"
	"github.com/BorrowedMirror/divvy/internal/platform"
	"github.com/BorrowedMirror/divvy/internal/shell"
	"github.com/BorrowedMirror/divvy/web"
)

var (
	//go:embed icons/icon.png
	appIcon []byte
	//go:embed icons/tray.png
	trayIcon []byte
	//go:embed icons/tray-template.png
	trayTemplateIcon []byte
)

// cli is `divvy [--trigger [--pinned] | --settings]`. --trigger and --settings press the
// running instance's item summary and open settings hotkeys (a Wayland compositor key binding
// when global shortcuts are unavailable); the arguments reach it through single-instance
// handling.
type cli struct{ trigger, pinned, settings bool }

func parseArgs(args []string) cli {
	return cli{
		trigger:  slices.Contains(args, "--trigger"),
		pinned:   slices.Contains(args, "--pinned"),
		settings: slices.Contains(args, "--settings"),
	}
}

func (c cli) hotkey() (platform.HotkeyAction, bool) {
	switch {
	case c.trigger && c.pinned:
		return platform.Action(platform.ItemSummaryPinned), true
	case c.trigger:
		return platform.Action(platform.ItemSummary), true
	case c.settings:
		return platform.Action(platform.OpenSettings), true
	}
	return platform.HotkeyAction{}, false
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	stop()
	if errors.Is(err, errRelaunch) {
		err = relaunchSelf()
	}
	if err != nil {
		slog.Error("divvy exited", "err", err)
		os.Exit(1)
	}
}

// errRelaunch ends run so that main starts Divvy afresh, in the mode the game runs in.
var errRelaunch = errors.New("relaunch")

func run(ctx context.Context, argv []string) error {
	// Everything started in the background runs until ctx is done or the app shuts down.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// SIGUSR1/SIGUSR2 are taken first: unhandled, either would end the process, so a trigger
	// during startup must not reach the default action. They run once the app has started.
	triggers := platform.SignalTriggers(ctx)

	var logFile app.LogFile
	defer logFile.Close()
	logger := app.NewLogger(app.LogLevel(os.Getenv("DIVVY_LOG")), os.Stderr, &logFile)
	slog.SetDefault(logger)
	args := parseArgs(argv)

	// Problems before the state exists are recorded once it does (diagnostics).
	var startErrs []error
	var paths *config.Paths
	if p, err := config.Resolve(); err == nil {
		paths = &p
	} else {
		startErrs = append(startErrs, fmt.Errorf("no settings directory: %w", err))
	}
	settings, err := loadSettings(paths)
	if err != nil {
		startErrs = append(startErrs, err)
	}

	awaitRelaunch()
	override := backendOverride(settings)
	probe := platform.EnvProbeFromEnv()
	probe.GameBackend = loadGameMode(paths).kind
	kind := platform.Detect(probe, override)
	// Linux: GTK must use the X11 backend for X11/XWayland before Wails initialises it.
	if err := preInit(kind); err != nil {
		startErrs = append(startErrs, err)
	}
	parts, partsErr := newParts(kind, settings.Stash.CtrlScrollTabs)
	if partsErr != nil {
		startErrs = append(startErrs, fmt.Errorf("platform backend %s unavailable: %w", kind, partsErr))
	}

	// A second launch can arrive (on a Wails goroutine) before the flow exists.
	var flow atomic.Pointer[app.Flow]
	icons := shell.Icons{App: appIcon, Tray: trayIcon, TrayTemplate: trayTemplateIcon}
	s := shell.New(shell.Options{
		Assets: web.Dist(),
		Icons:  icons,
		Logger: logger,
		// A test-hook run is never single-instance, so it can start next to an installed Divvy.
		SingleInstance: os.Getenv("DIVVY_TEST_HOOK") == "",
		OnSecondInstance: func(argv []string) {
			f := flow.Load()
			if f == nil {
				return
			}
			if action, ok := parseArgs(argv).hotkey(); ok {
				f.PressHotkey(action)
			} else {
				f.ShowSettings("settings")
			}
		},
		OnPanic: func(d *application.PanicDetails) {
			slog.Error("panic", "err", d.Error, "stack", d.StackTrace)
		},
	})
	if _, ok := args.hotkey(); ok {
		// Reaching this point means no instance was running to hand --trigger or --settings to.
		return errors.New("no running instance to trigger")
	}
	var logPath string
	if paths != nil {
		if logPath, err = logFile.Attach(paths.LogDir); err != nil {
			startErrs = append(startErrs, fmt.Errorf("log file: %w", err))
		}
	}
	slog.Info("divvy starting", "version", app.Version, "log", logPath)

	plat := platformFrom(ctx, kind, parts, partsErr == nil, s)
	st, err := app.NewState(app.StateOptions{
		Paths: paths, Settings: settings, Platform: plat, Backend: kind, GameData: data.Bundled, LogPath: logPath,
	})
	if err != nil {
		return fmt.Errorf("initialise: %w", err)
	}
	for _, e := range startErrs {
		st.RecordError("startup", e)
	}
	st.DecodeData()

	desktop := shell.NewDesktop(s, parts)
	f := app.NewFlow(ctx, st, desktop)
	a := app.NewApp(f, app.PermissionsForBackend(kind, st.Capabilities(), platform.EnvProbeFromEnv().IsGNOME(), permissionProbe(kind)))
	s.App.RegisterService(application.NewService(app.NewService(a)))
	flow.Store(f)
	desktop.Relabel = func(lang string) { s.SetTrayLabels(app.LoadTrayLabels(lang)) }

	s.BuildTray(icons, app.LoadTrayLabels(settings.UI.Language), shell.TrayActions{
		ItemSummary: func() { f.Trigger(true) },
		Settings:    func() { f.ShowSettings("settings") },
		Diagnostics: func() { f.ShowSettings("diagnostics") },
	})

	// Hotkeys follow focus: grabbed while the game or a Divvy window is focused. The game's focus
	// comes from the tracker; Divvy's own windows report theirs here. Wails emits the common focus
	// events on Windows and macOS only; on Linux it sends its own FocusIn/FocusOut and never maps
	// them, so both kinds are listened to. Off the UI thread: syncing can wait on the settings lock.
	focusEvents := []events.WindowEventType{
		events.Common.WindowFocus, events.Common.WindowLostFocus,
		events.Linux.WindowFocusIn, events.Linux.WindowFocusOut,
	}
	for _, w := range []*application.WebviewWindow{s.Overlay, s.Settings} {
		for _, ev := range focusEvents {
			w.OnWindowEvent(ev, func(*application.WindowEvent) { go f.SyncHotkeysToFocus() })
		}
	}

	// The borderless settings window's rounded corners follow its size when the window
	// manager resizes it. Wails emits the common event on Windows and macOS, its own on Linux.
	for _, ev := range []events.WindowEventType{events.Common.WindowDidResize, events.Linux.WindowDidResize} {
		s.Settings.OnWindowEvent(ev, func(*application.WindowEvent) { go f.SettingsResized() })
	}

	// Quitting (tray, test hook, signal) stops the background work before the windows go.
	s.App.OnShutdown(cancel)
	if plat != nil {
		if c, ok := plat.Hotkeys.(io.Closer); ok {
			// Stops taking hotkeys from the game.
			s.App.OnShutdown(func() { _ = c.Close() })
		}
	}
	var relaunch atomic.Bool
	s.App.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		start(ctx, s, desktop, a, triggers, plat != nil && plat.Capabilities.GlobalHotkeys)
		watchGame(ctx, gameFollower{
			paths:    paths,
			probe:    probe,
			override: func() platform.BackendKind { return backendOverride(st.Settings()) },
			kind:     kind,
			whenIdle: f.WhenIdle,
			restart: func() {
				relaunch.Store(true)
				s.App.Quit()
			},
		})
	})
	if err := s.App.Run(); err != nil {
		return err
	}
	if relaunch.Load() {
		return errRelaunch
	}
	return nil
}

func start(ctx context.Context, s *shell.Shell, desktop *shell.Desktop, a *app.App, triggers <-chan platform.HotkeyEvent, hotkeysOK bool) {
	// This runs once the event loop is up.
	st := a.State()
	if styler, err := desktop.Styler(s.Overlay); err == nil {
		if err := styler.Prepare(); err != nil {
			st.RecordError("overlay styling failed", err)
		}
	}
	// Wayland-native, the settings are a layer surface too, so they can cover the output with
	// the backdrop as they cover the game elsewhere.
	if styler, err := desktop.Styler(s.Settings); err == nil {
		if c, ok := styler.(platform.OutputCoverer); ok && c.CanCoverOutput() {
			if err := styler.Prepare(); err != nil {
				st.RecordError("settings styling failed", err)
			}
		}
	}
	if err := desktop.PrepareNotice(); err != nil && !errors.Is(err, platform.ErrUnsupported) {
		st.RecordError("notice styling failed", err)
	}
	go func() {
		err := a.RegisterSettingsHotkeys()
		if err != nil {
			st.RecordError("hotkeys", err)
		}
		// No tray or no hotkey: the settings window is the only way in.
		if app.MustShowSettings(s.Tray != nil, hotkeysOK && err == nil) {
			a.ShowSettings("settings")
		}
	}()
	if up := shell.StartUpdater(ctx, s.App, st, desktop.Emit); up != nil {
		a.SetUpdater(up)
	}
	a.RunHotkeyLoop(ctx)
	a.RunInputLoop(ctx)
	a.RunGameFollower(ctx)
	a.RunPobWatcher()
	settings := st.Settings()
	a.ApplyPanelScale(settings.Overlay.Scale)
	// Keep the login entry pointing at this executable (an AppImage can be moved).
	if settings.UI.Autostart {
		if err := autostart.Set(true); err != nil {
			st.RecordError("start at login", err)
		}
	}
	startSignalTriggers(a.Flow, triggers)
	startTestHook(ctx, s, a.Flow)
	if !settings.UI.StartMinimised {
		a.ShowSettings("settings")
	}
	// First run or required OS permissions missing: open `#/onboarding` instead.
	if app.NeedsOnboarding(settings.UI.OnboardingDone, a.Permissions().Current()) {
		a.ShowSettings("onboarding")
	}
	go func() {
		if _, err := a.ListLeagues(ctx); err != nil && ctx.Err() == nil {
			st.RecordError("league auto-detect failed", err)
		}
	}()
}

func backendOverride(settings config.Settings) platform.BackendKind {
	if o := settings.Platform.BackendOverride; o != nil {
		return *o
	}
	return ""
}

func loadSettings(paths *config.Paths) (config.Settings, error) {
	// The settings are always usable: the defaults without a settings directory or when the file
	// cannot be loaded, with err saying what went wrong.
	if paths == nil {
		return config.DefaultSettings(), nil
	}
	var adoptErr error
	if _, set := os.LookupEnv(config.ConfigDirEnv); !set {
		if legacy, ok := config.LegacySettingsFile(); ok {
			copied, err := config.AdoptLegacySettings(*paths, legacy)
			switch {
			case err != nil:
				adoptErr = fmt.Errorf("could not copy previous kalandra settings: %w", err)
			case copied:
				slog.Info("copied settings from the previous kalandra install")
			}
		}
	}
	s, err := config.Load(*paths)
	if err != nil {
		return config.DefaultSettings(), errors.Join(adoptErr, fmt.Errorf("settings could not be loaded, using defaults: %w", err))
	}
	return s, adoptErr
}

func platformFrom(ctx context.Context, kind platform.BackendKind, parts platform.Parts, ok bool, s *shell.Shell) *platform.Platform {
	if !ok {
		return nil
	}
	// Wails provides global hotkeys and the clipboard on every OS.
	hotkeys, notes := globalHotkeys(ctx, kind)
	parts.Capabilities.GlobalHotkeys = hotkeys
	parts.Capabilities.Notes = append(parts.Capabilities.Notes, notes...)
	parts.Capabilities.Clipboard = true
	// The backend's own clipboard when it has one (Wayland-native), else Wails'.
	if parts.Clipboard == nil {
		parts.Clipboard = shell.NewClipboard(s.App)
	}
	var host platform.HotkeyHost = shell.NewHotkeys(s.App, kind == platform.BackendX11)
	if parts.HotkeyHost != nil {
		host = parts.HotkeyHost
	}
	return &platform.Platform{Parts: parts, Hotkeys: host}
}
