package mac

// TCC permission checks. All calls are cheap, non-blocking preflights unless request is used.

import (
	"context"
	"log/slog"
	"os/exec"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

func accessibility() bool {
	// Never prompts.
	return loadSys() == nil && axIsProcessTrusted()
}

func preflight(check func() bool) bool {
	// A check the OS lacks (before 10.15) means the permission does not exist there, i.e. granted.
	return check == nil || check()
}

func currentPermissions() permissionState {
	// Never prompts.
	if loadSys() != nil {
		return permissionState{}
	}
	return permissionState{
		accessibility:   axIsProcessTrusted(),
		screenRecording: preflight(cgPreflightScreenCaptureAccess),
		inputMonitoring: preflight(cgPreflightListenEventAccess),
	}
}

func request(p platform.Permission) {
	// macOS shows the system prompt the first time and adds the app to the relevant System
	// Settings list; later calls show nothing.
	if loadSys() != nil {
		return
	}
	switch p {
	case platform.PermissionAccessibility:
		key, val := kAXTrustedCheckOptionPrompt, kCFBooleanTrue
		options := cfDictionaryCreate(0, &key, &val, 1, kCFTypeDictionaryKeyCallBacks, kCFTypeDictionaryValueCallBacks)
		if options == 0 {
			return
		}
		defer cfRelease(options)
		axIsProcessTrustedWithOptions(options)
	case platform.PermissionScreenRecording:
		preflight(cgRequestScreenCaptureAccess)
	case platform.PermissionInputMonitoring:
		preflight(cgRequestListenEventAccess)
	}
}

// TCCProbe is the live macOS permission source for the onboarding view. It has the method set
// of app.PermissionProbe.
type TCCProbe struct{}

// Missing re-queries TCC and returns the permissions still missing (`accessibility`,
// `screen_recording`, `input_monitoring`). Cheap; call when the settings/diagnostics page gains
// focus.
func (TCCProbe) Missing() []string {
	return currentPermissions().missing()
}

// OpenSettings registers the app for permission kind (shows the one-time system prompt where
// macOS has one) and opens the matching System Settings pane. Unknown kinds are logged and
// ignored.
func (TCCProbe) OpenSettings(kind string) {
	p := platform.Permission(kind)
	url, ok := p.SettingsURL()
	if !ok {
		slog.Warn("unknown permission kind", "kind", kind)
		return
	}
	request(p)
	// `open` returns as soon as System Settings is asked to show the pane; nothing to cancel.
	cmd := exec.CommandContext(context.Background(), "/usr/bin/open", url) //nolint:gosec // url is one of this package's System Settings panes
	if err := cmd.Start(); err != nil {
		slog.Warn("failed to open System Settings", "error", err, "url", url)
		return
	}
	// Reap the child off-thread so callers (UI) never block and no zombie is left.
	go func() { _ = cmd.Wait() }()
}
