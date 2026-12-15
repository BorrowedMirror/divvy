package main

import (
	"context"
	"errors"

	"github.com/BorrowedMirror/divvy/internal/app"
	"github.com/BorrowedMirror/divvy/internal/platform"
	"github.com/BorrowedMirror/divvy/internal/platform/win"
)

func preInit(platform.BackendKind) error { return nil }

func newParts(_ platform.BackendKind, wheel bool) (platform.Parts, error) {
	// The low-level mouse hook is only installed when Ctrl + wheel stash tab switching is on: it
	// adds latency to every mouse move.
	return win.New(win.Options{HookMouse: wheel})
}

func permissionProbe(platform.BackendKind) app.PermissionProbe { return nil }

// globalHotkeys: Wails' global shortcuts always work here.
func globalHotkeys(context.Context, platform.BackendKind) (bool, []string) { return true, nil }

// watchGame: the game's mode decides nothing here.
func watchGame(context.Context, gameFollower) {}

func relaunchSelf() error { return errors.New("relaunch is Linux-only") }

func awaitRelaunch() {}
