package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/BorrowedMirror/divvy/internal/config"
	"github.com/BorrowedMirror/divvy/internal/platform"
)

// gameModeFile, in the cache directory, holds the mode the game last ran in and that game's pid:
// `wayland 1234`.
const gameModeFile = "game-backend"

type gameMode struct {
	kind platform.BackendKind
	pid  int
}

func loadGameMode(paths *config.Paths) gameMode {
	if paths == nil {
		return gameMode{}
	}
	b, err := os.ReadFile(filepath.Join(paths.CacheDir, gameModeFile))
	if err != nil {
		return gameMode{}
	}
	fields := strings.Fields(string(b))
	if len(fields) != 2 {
		return gameMode{}
	}
	kind, ok := platform.ParseBackendKind(fields[0])
	pid, err := strconv.Atoi(fields[1])
	if !ok || err != nil || (kind != platform.BackendWayland && kind != platform.BackendX11) {
		return gameMode{}
	}
	return gameMode{kind: kind, pid: pid}
}

func saveGameMode(paths *config.Paths, m gameMode) error {
	if err := os.MkdirAll(paths.CacheDir, 0o700); err != nil {
		return err
	}
	line := string(m.kind) + " " + strconv.Itoa(m.pid) + "\n"
	return os.WriteFile(filepath.Join(paths.CacheDir, gameModeFile), []byte(line), 0o600)
}

// followGame decides what a game's report means for Divvy running in current: the mode to
// remember (nil to keep the saved one) and whether to restart in it. Only a backend Divvy chose
// itself follows the game, only into a mode the session supports, and a game that reports both
// modes does not make Divvy switch back and forth.
func followGame(current platform.BackendKind, auto bool, probe platform.EnvProbe, saved gameMode, pid int, wayland bool) (remember *gameMode, restart bool) {
	report := gameMode{kind: platform.BackendX11, pid: pid}
	if wayland {
		report.kind = platform.BackendWayland
	}
	if !auto || saved == report || (saved.pid == pid && saved.kind != report.kind) {
		return nil, false
	}
	if report.kind == current {
		return &report, false
	}
	if !probe.Supports(report.kind) {
		return nil, false
	}
	return &report, true
}

type gameReport struct {
	pid     int
	wayland bool
}

// gameFollower restarts Divvy in the mode the game runs in.
type gameFollower struct {
	paths *config.Paths
	probe platform.EnvProbe
	// override is the Settings → Platform choice now, empty for automatic.
	override func() platform.BackendKind
	kind     platform.BackendKind
	// whenIdle runs its function once Divvy shows neither a price panel nor its settings.
	whenIdle func(func())
	restart  func()
}

// follow remembers the mode of each game report until one calls for the other mode, then
// restarts Divvy once it is idle, unless it is shutting down by then.
func (g gameFollower) follow(ctx context.Context, reports <-chan gameReport) {
	for {
		select {
		case <-ctx.Done():
			return
		case r := <-reports:
			auto := platform.Auto(g.probe, g.override())
			remember, switchMode := followGame(g.kind, auto, g.probe, loadGameMode(g.paths), r.pid, r.wayland)
			if remember != nil {
				if err := saveGameMode(g.paths, *remember); err != nil {
					slog.Warn("remember the game's mode", "err", err)
				}
			}
			if switchMode {
				slog.Info("the game runs in the other mode: restarting Divvy in it", "from", g.kind, "to", remember.kind)
				g.whenIdle(func() {
					if ctx.Err() == nil {
						g.restart()
					}
				})
				return
			}
		}
	}
}
