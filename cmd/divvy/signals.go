package main

import (
	"github.com/BorrowedMirror/divvy/internal/app"
	"github.com/BorrowedMirror/divvy/internal/platform"
)

func startSignalTriggers(flow *app.Flow, triggers <-chan platform.HotkeyEvent) {
	// SIGUSR2 shows the item summary and SIGUSR1 a pinned one, for compositor key bindings
	// (`pkill -USR2 divvy`) on every unix backend. One listener for both: a second would deliver
	// each signal twice. Triggers that arrived during startup run now. Without POSIX signals the
	// stream never fires; `divvy --trigger` works on every OS.
	go func() {
		for ev := range triggers {
			flow.Trigger(ev.Action.Kind == platform.ItemSummaryPinned)
		}
	}()
}
