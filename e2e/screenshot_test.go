//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// Screenshot saves the whole screen once each of windows has drawn a frame (`painted` on the
// hook), so the picture shows them and not the moment before they appeared.
func (a *appProcess) Screenshot(t *testing.T, name string, windows ...string) {
	t.Helper()
	for _, w := range windows {
		if r, err := a.command("painted "+w, 15*time.Second); err != nil || r != "ok" {
			t.Logf("screenshot %s: the %s window did not draw (%v %s); taking it anyway", name, w, err, r)
		}
	}
	screenshot(t, t.Name()+"-"+name)
}

// screenshot saves the whole screen to artifacts/screenshots/<name>.png. It only logs a
// failure: a screenshot is for people reading the run, not something a test depends on.
func screenshot(t testing.TB, name string) {
	dir := filepath.Join(artifacts, "screenshots")
	path := filepath.Join(dir, safeName(name)+".png")
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 30*time.Second)
	defer cancel()
	err := os.MkdirAll(dir, 0o755)
	if err == nil {
		err = capture(ctx, path)
	}
	if err != nil {
		t.Logf("screenshot %s: %v", name, err)
		return
	}
	t.Logf("screenshot: %s", path)
}

func capture(ctx context.Context, path string) error {
	switch {
	case runtime.GOOS == "linux" && os.Getenv("WAYLAND_DISPLAY") != "":
		// Headless sway presents a web view's frame some time after the web view has drawn it,
		// so the screen is captured until it stops changing.
		return untilSettled(ctx, path, func() error { return command(ctx, "grim", path) })
	case runtime.GOOS == "linux" && os.Getenv("DISPLAY") != "":
		return captureX11(path)
	case runtime.GOOS == "darwin":
		return command(ctx, "screencapture", "-x", path)
	case runtime.GOOS == "windows":
		// The screen copy leaves out layered windows, such as the click-through ready notice
		// (copying them too, with CaptureBlt, turns the runner's whole screen white), so the
		// notice is drawn onto it from its own rendering.
		cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", `
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
Add-Type -ReferencedAssemblies System.Drawing -TypeDefinition @'
using System;
using System.Drawing;
using System.Drawing.Imaging;
using System.Runtime.InteropServices;
using System.Text;
public static class DivvyShot {
	delegate bool EnumProc(IntPtr h, IntPtr l);
	[DllImport("user32.dll")] static extern bool EnumWindows(EnumProc f, IntPtr l);
	[DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr h);
	[DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetWindowText(IntPtr h, StringBuilder s, int n);
	[DllImport("user32.dll")] static extern bool GetWindowRect(IntPtr h, out Rect r);
	[DllImport("user32.dll")] static extern bool PrintWindow(IntPtr h, IntPtr dc, uint flags);
	[DllImport("user32.dll")] static extern IntPtr GetWindowLongPtr(IntPtr h, int i);
	public static StringBuilder Log = new StringBuilder();
	struct Rect { public int Left, Top, Right, Bottom; }
	const uint RenderFullContent = 2;
	public static void Draw(Bitmap screen, int left, int top, string title) {
		EnumWindows((h, l) => {
			var s = new StringBuilder(256);
			GetWindowText(h, s, s.Capacity);
			Rect r;
			if (s.ToString().StartsWith("Divvy")) { Rect q; GetWindowRect(h, out q); Log.AppendFormat("{0} visible={1} rect={2},{3},{4},{5} ex=0x{6:x}\n", s, IsWindowVisible(h), q.Left, q.Top, q.Right, q.Bottom, GetWindowLongPtr(h, -20).ToInt64()); }
			if (s.ToString() != title || !IsWindowVisible(h) || !GetWindowRect(h, out r) || r.Right <= r.Left || r.Bottom <= r.Top) return true;
			using (var b = new Bitmap(r.Right - r.Left, r.Bottom - r.Top, PixelFormat.Format24bppRgb)) {
				bool ok;
				using (var g = Graphics.FromImage(b)) {
					var dc = g.GetHdc();
					ok = PrintWindow(h, dc, RenderFullContent);
					Log.AppendFormat("printwindow {0}\n", ok);
					g.ReleaseHdc(dc);
				}
				if (ok) using (var sg = Graphics.FromImage(screen)) sg.DrawImage(b, r.Left - left, r.Top - top);
			}
			return true;
		}, IntPtr.Zero);
	}
}
'@
$b = [System.Windows.Forms.SystemInformation]::VirtualScreen
$bmp = New-Object System.Drawing.Bitmap $b.Width, $b.Height
[System.Drawing.Graphics]::FromImage($bmp).CopyFromScreen($b.Left, $b.Top, 0, 0, $bmp.Size)
[DivvyShot]::Draw($bmp, $b.Left, $b.Top, 'Divvy notice')
[IO.File]::WriteAllText($env:DIVVY_E2E_SHOT + '.txt', [DivvyShot]::Log.ToString())
$bmp.Save($env:DIVVY_E2E_SHOT, [System.Drawing.Imaging.ImageFormat]::Png)`)
		cmd.Env = append(os.Environ(), "DIVVY_E2E_SHOT="+path)
		return runTool(cmd)
	}
	return errors.New("no display to capture")
}

func untilSettled(ctx context.Context, path string, grab func() error) error {
	var last []byte
	for deadline := time.Now().Add(5 * time.Second); ; {
		if err := grab(); err != nil {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil || bytes.Equal(b, last) || time.Now().After(deadline) {
			return err
		}
		last = b
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func command(ctx context.Context, name string, args ...string) error {
	return runTool(exec.CommandContext(ctx, name, args...))
}

func runTool(cmd *exec.Cmd) error {
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w: %s", cmd.Args[0], err, out)
	}
	return nil
}

// captureX11 reads the root window over the X protocol, so no screenshot tool is needed.
func captureX11(path string) error {
	conn, err := xgb.NewConnDisplay(os.Getenv("DISPLAY"))
	if err != nil {
		return err
	}
	defer conn.Close()
	setup := xproto.Setup(conn)
	screen := setup.DefaultScreen(conn)
	bpp := 0
	for _, f := range setup.PixmapFormats {
		if f.Depth == screen.RootDepth {
			bpp = int(f.BitsPerPixel)
		}
	}
	if bpp != 32 || setup.ImageByteOrder != xproto.ImageOrderLSBFirst {
		return fmt.Errorf("only 32-bit little-endian images are supported (depth %d at %d bpp)", screen.RootDepth, bpp)
	}
	w, h := int(screen.WidthInPixels), int(screen.HeightInPixels)
	reply, err := xproto.GetImage(conn, xproto.ImageFormatZPixmap, xproto.Drawable(screen.Root),
		0, 0, uint16(w), uint16(h), ^uint32(0)).Reply()
	if err != nil {
		return err
	}
	if len(reply.Data) < w*h*4 {
		return fmt.Errorf("short image: %d bytes for %dx%d", len(reply.Data), w, h)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range w * h {
		// A little-endian 32 bpp ZPixmap is BGRX.
		img.Pix[4*i], img.Pix[4*i+1], img.Pix[4*i+2], img.Pix[4*i+3] =
			reply.Data[4*i+2], reply.Data[4*i+1], reply.Data[4*i], 0xff
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
