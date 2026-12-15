//go:build linux

package wayland

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/BorrowedMirror/divvy/layer/dist"
)

var layerFiles = []struct {
	name string
	mode fs.FileMode
}{
	// The library before the manifest that names it.
	{"libdivvy_layer.so", 0o755},
	{"divvy_layer.json", 0o644},
}

// layerDir is the user's implicit layer folder, where the Vulkan loader looks for layers that
// load without being asked for (also inside the Steam Runtime container).
func layerDir(getenv func(string) string) string {
	data := getenv("XDG_DATA_HOME")
	if data == "" {
		data = filepath.Join(getenv("HOME"), ".local", "share")
	}
	return filepath.Join(data, "vulkan", "implicit_layer.d")
}

// installLayer copies the embedded Vulkan layer into dir, replacing an older copy. A game that
// loaded the old library keeps it: each file is replaced by a rename. It reports false when
// this build embeds no layer.
func installLayer(dir string, files fs.FS) (bool, error) {
	for _, f := range layerFiles {
		want, err := fs.ReadFile(files, f.name)
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if err := replaceFile(filepath.Join(dir, f.name), want, f.mode); err != nil {
			return false, err
		}
	}
	return true, nil
}

func replaceFile(path string, data []byte, mode fs.FileMode) error {
	if have, err := os.ReadFile(path); err == nil && bytes.Equal(have, data) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func ensureLayer() {
	dir := layerDir(os.Getenv)
	if installed, err := installLayer(dir, dist.FS); err != nil {
		slog.Warn("vulkan layer: install", "dir", dir, "err", err)
	} else if !installed {
		slog.Warn("vulkan layer: this build has none (task layer builds it)")
	}
}
