package main

import (
	"context"

	"github.com/BorrowedMirror/divvy/internal/app"
	"github.com/BorrowedMirror/divvy/internal/platform"
	"github.com/BorrowedMirror/divvy/internal/platform/mac"
)

func preInit(platform.BackendKind) error { return nil }

func newParts(_ platform.BackendKind, wheel bool) (platform.Parts, error) {
	// The event tap also listens to the wheel only when Ctrl + wheel stash tab switching is on.
	return mac.New(mac.OptionsFromEnv(wheel))
}

func permissionProbe(platform.BackendKind) app.PermissionProbe { return mac.TCCProbe{} }

// globalHotkeys: Wails' global shortcuts always work here.
func globalHotkeys(context.Context, platform.BackendKind) (bool, []string) { return true, nil }
