package app

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
)

// Files in the cache directory: losing one only loses a preference.
const (
	// The last dropped panel positions, `{"x":..,"y":..,"wayland":{"x":..,"y":..}}`.
	positionFile     = "panel-position.json"
	filterMemoryFile = "filter-memory.json"
)

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// A unique temporary file in the same directory, so a reader never sees a partial file and
	// concurrent writers never share a temporary file.
	f, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // after a successful rename there is nothing to remove
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// panelPositions are where the user last dropped the card: on X11, Windows and macOS on the
// screen (physical px), for `Position: Last`; Wayland-native inside the window covering the
// game's output (CSS px).
type panelPositions struct {
	screen  *point
	wayland *[2]float64
}

type savedPositions struct {
	// The screen position stays at the top level, where files written before the Wayland one
	// have it.
	X       *int32     `json:"x,omitzero"`
	Y       *int32     `json:"y,omitzero"`
	Wayland *savedSpot `json:"wayland,omitzero"`
}

type savedSpot struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

func loadPositions(path string) panelPositions {
	var p panelPositions
	b, err := os.ReadFile(path)
	if err != nil {
		return p
	}
	var saved savedPositions
	if json.Unmarshal(b, &saved) != nil {
		return p
	}
	if saved.X != nil && saved.Y != nil {
		p.screen = &point{*saved.X, *saved.Y}
	}
	if saved.Wayland != nil {
		p.wayland = &[2]float64{saved.Wayland.X, saved.Wayland.Y}
	}
	return p
}

func savePositions(path string, p panelPositions) error {
	var saved savedPositions
	if p.screen != nil {
		saved.X, saved.Y = &p.screen.X, &p.screen.Y
	}
	if p.wayland != nil {
		saved.Wayland = &savedSpot{X: p.wayland[0], Y: p.wayland[1]}
	}
	b, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, b)
}
