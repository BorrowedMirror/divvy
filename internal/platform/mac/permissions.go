package mac

import "github.com/BorrowedMirror/divvy/internal/platform"

type permissionState struct {
	// accessibility is AXIsProcessTrusted: AX observers and synthetic keystrokes (CGEventPost).
	accessibility bool
	// screenRecording is CGPreflightScreenCaptureAccess: other apps' window titles.
	screenRecording bool
	// inputMonitoring is CGPreflightListenEventAccess: listen-only event tap (passive hook).
	inputMonitoring bool
}

func (p permissionState) missing() []string {
	// In the order the first-run guide asks for them.
	var missing []string
	for _, e := range []struct {
		granted bool
		perm    platform.Permission
	}{
		{p.accessibility, platform.PermissionAccessibility},
		{p.screenRecording, platform.PermissionScreenRecording},
		{p.inputMonitoring, platform.PermissionInputMonitoring},
	} {
		if !e.granted {
			missing = append(missing, string(e.perm))
		}
	}
	return missing
}

func (p permissionState) canListen() bool { return p.inputMonitoring || p.accessibility }
