//go:build windows

package app

import (
	"syscall"
	"unsafe"
)

var (
	modUser32WinPos     = syscall.NewLazyDLL("user32.dll")
	procMonitorFromRect = modUser32WinPos.NewProc("MonitorFromRect")
	procGetMonitorInfoW = modUser32WinPos.NewProc("GetMonitorInfoW")
)

const monitorDefaultToNull = 0

type winPosRect struct {
	Left, Top, Right, Bottom int32
}

type winMonitorInfo struct {
	Size    uint32
	Monitor winPosRect
	Work    winPosRect
	Flags   uint32
}

var windowPosVisible = defaultWindowPosVisible

// defaultWindowPosVisible checks whether the saved window's top bar intersects
// any currently connected monitor's work area. If a secondary monitor was
// disconnected, this returns false so SDL falls back to centered placement.
func defaultWindowPosVisible(x, y, w, h int) bool {
	if w <= 0 {
		w = 200
	}
	if h <= 0 {
		h = 200
	}
	barH := min(h, 60)
	if barH < 32 {
		barH = 32
	}
	rc := winPosRect{
		Left:   int32(x),
		Top:    int32(y),
		Right:  int32(x + w),
		Bottom: int32(y + barH),
	}
	hmon, _, _ := procMonitorFromRect.Call(uintptr(unsafe.Pointer(&rc)), monitorDefaultToNull)
	if hmon == 0 {
		return false
	}
	var mi winMonitorInfo
	mi.Size = uint32(unsafe.Sizeof(mi))
	ok, _, _ := procGetMonitorInfoW.Call(hmon, uintptr(unsafe.Pointer(&mi)))
	if ok == 0 {
		return true
	}
	overlapW := min(rc.Right, mi.Work.Right) - max(rc.Left, mi.Work.Left)
	overlapH := min(rc.Bottom, mi.Work.Bottom) - max(rc.Top, mi.Work.Top)
	return overlapW >= 40 && overlapH >= 16
}
