package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCollectGroupsStepsByPlatform(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{
		"e2e-screenshots-macos/TestPriceCheck/RendersPriceInOverlay-overlay.png",
		"e2e-screenshots-linux-x11/TestPriceCheck/RendersPriceInOverlay-overlay.png",
		"e2e-screenshots-linux-x11/TestReadyNotice/ShowsOverGameWhenGameWindowAppears-notice.png",
		"e2e-screenshots-linux-x11/TestTray/Menu/OpensSettings-settings.png",
		"e2e-screenshots-freebsd/odd.png",
	} {
		p := filepath.Join(dir, f)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte("png"), 0o644))
	}

	g, err := collect(dir)
	require.NoError(t, err)

	assert.Equal(t, 5, g.Count)
	assert.Equal(t, [][2]string{{"linux-x11", "Linux X11"}, {"macos", "macOS"}, {"freebsd", "freebsd"}}, g.Plats)
	require.Len(t, g.Rows, 4)
	price := g.Rows[0]
	assert.Equal(t, "PriceCheck", price.Area)
	assert.Equal(t, "Renders price in overlay", price.Test)
	assert.Equal(t, "overlay", price.Shot)
	assert.Equal(t, "TestPriceCheck/RendersPriceInOverlay", price.Name)
	assert.Equal(t, "data:image/png;base64,cG5n", price.Img["macos"])
	assert.Len(t, price.Img, 2)
	assert.Equal(t, "Shows over game when game window appears", g.Rows[1].Test)
	assert.Equal(t, "Menu / Opens settings", g.Rows[2].Test)
	assert.Equal(t, "TestTray/Menu/OpensSettings", g.Rows[2].Name)
	assert.Equal(t, row{Test: "odd", Name: "odd", Img: map[string]string{"freebsd": "data:image/png;base64,cG5n"}}, g.Rows[3])

	var buf bytes.Buffer
	require.NoError(t, render(&buf, g, "E2E <screenshots>", "https://example.com/run"))
	assert.Contains(t, buf.String(), "<h1>E2E &lt;screenshots&gt;</h1>")
	assert.Contains(t, buf.String(), `href="https://example.com/run"`)
}
