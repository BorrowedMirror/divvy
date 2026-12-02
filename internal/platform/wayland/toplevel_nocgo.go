//go:build linux && !cgo

package wayland

import (
	"time"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

type toplevels struct{}

func openToplevels(string, string) (*toplevels, error) {
	return nil, platform.Backend("foreign toplevels: built without cgo")
}

func (*toplevels) step(time.Duration) error   { return nil }
func (*toplevels) game() *platform.WindowInfo { return nil }
func (*toplevels) close()                     {}
