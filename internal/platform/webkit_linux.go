package platform

import "os"

// KeepWebKitCompositing swaps a disabled DMA-BUF renderer for one that shares frames through
// shared memory, unless the user set WEBKIT_DMABUF_RENDERER_FORCE_SHM. Wails disables the
// DMA-BUF renderer on NVIDIA, which leaves WebKitGTK without accelerated compositing, and its
// non-composited renderer (2.54) clears the whole frame but repaints only what changed: a
// translucent window then keeps stale copies of a card that moved or shrank. Shared memory keeps
// compositing without importing DMA-BUFs, which is what fails on NVIDIA. It must run before the
// first web view is created; WebKit reads both variables once.
func KeepWebKitCompositing() {
	if os.Getenv("WEBKIT_DISABLE_DMABUF_RENDERER") != "1" || os.Getenv("WEBKIT_DMABUF_RENDERER_FORCE_SHM") != "" {
		return
	}
	_ = os.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "0")
	_ = os.Setenv("WEBKIT_DMABUF_RENDERER_FORCE_SHM", "1")
}
