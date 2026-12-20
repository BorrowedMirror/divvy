//go:build e2e && windows

package e2e

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procGetWindowLongPtr = user32.NewProc("GetWindowLongPtrW")
	procGetWindowText    = user32.NewProc("GetWindowTextW")
	procGetWindowRect    = user32.NewProc("GetWindowRect")
)

// logDivvyWindows is temporary: it records each Divvy window's visibility, place and extended
// style beside a screenshot.
func logDivvyWindows(path string) {
	var b strings.Builder
	cb := syscall.NewCallback(func(h windows.HWND, _ uintptr) uintptr {
		buf := make([]uint16, 256)
		n, _, _ := procGetWindowText.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		title := windows.UTF16ToString(buf[:n])
		if strings.HasPrefix(title, "Divvy") {
			var r windows.Rect
			procGetWindowRect.Call(uintptr(h), uintptr(unsafe.Pointer(&r)))
			ex, _, _ := procGetWindowLongPtr.Call(uintptr(h), uintptr(^uintptr(20-1)))
			fmt.Fprintf(&b, "%s visible=%v rect=%d,%d,%d,%d ex=0x%x\n", title, windows.IsWindowVisible(h), r.Left, r.Top, r.Right, r.Bottom, ex)
		}
		return 1
	})
	_ = windows.EnumWindows(cb, unsafe.Pointer(nil))
	_ = os.WriteFile(path, []byte(b.String()), 0o644)
}
