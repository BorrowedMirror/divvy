package app

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/BorrowedMirror/divvy/internal/ipc"
	"github.com/BorrowedMirror/divvy/internal/pob"
)

func (a *App) pobClient() (*pob.Client, copiedItem, error) {
	settings := a.st.Settings()
	if !settings.Pob.Enabled {
		return nil, copiedItem{}, ipc.NewError(ipc.KindConfig, "comparing with PoB Redux is turned off")
	}
	last, ok := a.st.lastItem()
	if !ok {
		return nil, copiedItem{}, ipc.NewError(ipc.KindNoItem, "no item has been copied yet")
	}
	c, err := pob.NewClient(settings.Pob.Port)
	return c, last, err
}

func (a *App) compareBuild(ctx context.Context) (pob.Comparison, error) {
	c, last, err := a.pobClient()
	if err != nil {
		return pob.Comparison{}, err
	}
	out, err := c.Compare(ctx, last.item.Class, last.text)
	a.recordPobError(err)
	return out, err
}

func (a *App) equipInPob(ctx context.Context, slot string) error {
	c, last, err := a.pobClient()
	if err != nil {
		return err
	}
	err = c.Equip(ctx, last.text, slot)
	a.recordPobError(err)
	return err
}

func (a *App) recordPobError(err error) {
	// PoB Redux being closed, or refusing an item, is a normal outcome.
	_, refused := errors.AsType[*pob.ToolError](err)
	if err == nil || refused || errors.Is(err, pob.ErrUnavailable) || errors.Is(err, context.Canceled) {
		return
	}
	a.st.RecordError("compare with PoB Redux", err)
}

func pobBuilds(ctx context.Context, port uint16) (pob.Builds, error) {
	c, err := pob.NewClient(port)
	if err != nil {
		return pob.Builds{}, err
	}
	return c.Builds(ctx)
}

func openPobBuild(ctx context.Context, port uint16, path string, discard bool) (bool, error) {
	c, err := pob.NewClient(port)
	if err != nil {
		return false, err
	}
	return c.Open(ctx, path, discard)
}

const pobPoll = 3 * time.Second

// RunPobWatcher registers the compare hotkey only while PoB Redux's MCP server is there, until
// the flow stops.
func (f *Flow) RunPobWatcher() {
	f.goSafe("PoB Redux watcher", func() {
		for {
			f.checkPob()
			if !f.sleep(pobPoll) {
				return
			}
		}
	})
}

func (f *Flow) checkPob() {
	st := f.st
	settings := st.Settings()
	detected := settings.Pob.Enabled && pobDetected(f.ctx, settings.Pob.Port)
	if st.pobDetected.Swap(detected) == detected {
		return
	}
	slog.Debug("PoB Redux", "detected", detected)
	if err := f.RegisterSettingsHotkeys(); err != nil {
		st.RecordError("hotkeys", err)
	}
}

func pobDetected(ctx context.Context, port uint16) bool {
	c, err := pob.NewClient(port)
	return err == nil && c.Detected(ctx)
}
