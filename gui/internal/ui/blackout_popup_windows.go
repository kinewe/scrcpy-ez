//go:build windows

package ui

import (
	"context"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"scrcpy-ez/gui/internal/app"
	"scrcpy-ez/gui/internal/bridge"
)

var appearanceDark atomic.Bool

const (
	blackoutPopupClassName = "ScrcpyEzBlackoutNoticePopup"
	blackoutWarningLine    = "注意：改用直接「关闭屏幕」会关闭实体屏显示输出，可能导致主投屏明显降帧"

	bpTimerCheckOwner = 1
	bpTimerAutoClose  = 2

	bpHitNone   = 0
	bpHitClose  = 1
	bpHitOK     = 2
	bpHitSwitch = 3
)

var (
	bpUser32 = windows.NewLazySystemDLL("user32.dll")
	bpGdi32  = windows.NewLazySystemDLL("gdi32.dll")
	bpDwm    = windows.NewLazySystemDLL("dwmapi.dll")

	bpRegisterClassExW     = bpUser32.NewProc("RegisterClassExW")
	bpCreateWindowExW      = bpUser32.NewProc("CreateWindowExW")
	bpDestroyWindow        = bpUser32.NewProc("DestroyWindow")
	bpShowWindow           = bpUser32.NewProc("ShowWindow")
	bpUpdateWindow         = bpUser32.NewProc("UpdateWindow")
	bpSetWindowPos         = bpUser32.NewProc("SetWindowPos")
	bpGetWindowRect        = bpUser32.NewProc("GetWindowRect")
	bpGetClientRect        = bpUser32.NewProc("GetClientRect")
	bpInvalidateRect       = bpUser32.NewProc("InvalidateRect")
	bpBeginPaint           = bpUser32.NewProc("BeginPaint")
	bpEndPaint             = bpUser32.NewProc("EndPaint")
	bpGetMessageW          = bpUser32.NewProc("GetMessageW")
	bpTranslateMessage     = bpUser32.NewProc("TranslateMessage")
	bpDispatchMessageW     = bpUser32.NewProc("DispatchMessageW")
	bpPostQuitMessage      = bpUser32.NewProc("PostQuitMessage")
	bpPostMessageW         = bpUser32.NewProc("PostMessageW")
	bpDefWindowProcW       = bpUser32.NewProc("DefWindowProcW")
	bpLoadCursorW          = bpUser32.NewProc("LoadCursorW")
	bpSetCursor            = bpUser32.NewProc("SetCursor")
	bpGetDC                = bpUser32.NewProc("GetDC")
	bpReleaseDC            = bpUser32.NewProc("ReleaseDC")
	bpDrawTextW            = bpUser32.NewProc("DrawTextW")
	bpFillRect             = bpUser32.NewProc("FillRect")
	bpMonitorFromWindow    = bpUser32.NewProc("MonitorFromWindow")
	bpGetMonitorInfoW      = bpUser32.NewProc("GetMonitorInfoW")
	bpGetDpiForWindow      = bpUser32.NewProc("GetDpiForWindow")
	bpIsWindow             = bpUser32.NewProc("IsWindow")
	bpIsWindowVisible      = bpUser32.NewProc("IsWindowVisible")
	bpSetTimer             = bpUser32.NewProc("SetTimer")
	bpKillTimer            = bpUser32.NewProc("KillTimer")
	bpTrackMouseEvent      = bpUser32.NewProc("TrackMouseEvent")
	bpReleaseCapture       = bpUser32.NewProc("ReleaseCapture")
	bpSendMessageW         = bpUser32.NewProc("SendMessageW")

	bpCreateCompatibleDC     = bpGdi32.NewProc("CreateCompatibleDC")
	bpCreateCompatibleBitmap = bpGdi32.NewProc("CreateCompatibleBitmap")
	bpSelectObject           = bpGdi32.NewProc("SelectObject")
	bpDeleteObject           = bpGdi32.NewProc("DeleteObject")
	bpDeleteDC               = bpGdi32.NewProc("DeleteDC")
	bpBitBlt                 = bpGdi32.NewProc("BitBlt")
	bpCreateSolidBrush       = bpGdi32.NewProc("CreateSolidBrush")
	bpCreatePen              = bpGdi32.NewProc("CreatePen")
	bpRoundRect              = bpGdi32.NewProc("RoundRect")
	bpMoveToEx               = bpGdi32.NewProc("MoveToEx")
	bpLineTo                 = bpGdi32.NewProc("LineTo")
	bpSetBkMode              = bpGdi32.NewProc("SetBkMode")
	bpSetTextColor           = bpGdi32.NewProc("SetTextColor")
	bpCreateFontW            = bpGdi32.NewProc("CreateFontW")
	bpGetTextExtentPoint32W  = bpGdi32.NewProc("GetTextExtentPoint32W")

	bpDwmSetWindowAttribute = bpDwm.NewProc("DwmSetWindowAttribute")
)

type bpRect struct {
	Left, Top, Right, Bottom int32
}

type bpPoint struct {
	X, Y int32
}

type bpSize struct {
	CX, CY int32
}

type bpMonitorInfo struct {
	CbSize    uint32
	RcMonitor bpRect
	RcWork    bpRect
	DwFlags   uint32
}

type bpPaintStruct struct {
	HDC         uintptr
	FErase      int32
	RcPaint     bpRect
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

type bpMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      bpPoint
}

type bpWndClassEx struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type bpTrackMouse struct {
	CbSize      uint32
	DwFlags     uint32
	HwndTrack   uintptr
	DwHoverTime uint32
}

type blackoutPopupState struct {
	hwnd         uintptr
	castHwnd     uintptr
	dark         bool
	dpi          int32
	serial       string
	deviceLabel  string
	messageLines []string
	warningLine  string
	showSwitch   bool
	onSwitch     func(uintptr) error

	width  int32
	height int32

	closeRect   bpRect
	okRect      bpRect
	switchRect  bpRect
	warningRect bpRect
	hoverHit    int
	tracking    bool
	switchedMsg string
	errMsg      string
}

var (
	bpClassOnce   sync.Once
	bpWndProcPtr  = syscall.NewCallback(blackoutPopupWndProc)
	bpInstancesMu sync.Mutex
	bpInstances   = map[uintptr]*blackoutPopupState{}

	bpSerialMu     sync.Mutex
	bpActiveByKey  = map[string]uintptr{}
	bpQueueCh      = make(chan func(), 16)
	bpQueueStarter sync.Once
)

func blackoutNoticeLines(reason string) []string {
	switch reason {
	case "keyguard_locked":
		return []string{
			"设备当前处于锁屏状态，已跳过自动黑屏",
			"解锁后可按 Ctrl+H 手动黑屏",
		}
	case "display_asleep":
		return []string{
			"设备实体屏未处于亮屏状态，未进入「背光归零」黑屏",
			"亮屏后可按 Ctrl+H 切换，或在设置改用直接「关闭屏幕」",
		}
	default:
		return []string{
			"当前设备的系统或面板不支持「背光归零」黑屏路径",
			"可在设置改用直接「关闭屏幕」",
		}
	}
}

func rgbColor(r, g, b uint8) uint32 {
	return uint32(r) | (uint32(g) << 8) | (uint32(b) << 16)
}

func scaleDPI(v, dpi int32) int32 {
	if dpi <= 0 {
		dpi = 96
	}
	return (v*dpi + 48) / 96
}

func pointInRect(r bpRect, x, y int32) bool {
	return x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom
}

// ShowBlackoutNoticePopup 在主投屏窗口正上方居中弹出紧凑提示卡（未找到主投屏窗时回退至 EZ 主窗/主屏）。
func ShowBlackoutNoticePopup(ev app.BlackoutNoticeEvent, onSwitch func(uintptr) error) {
	bpQueueStarter.Do(func() {
		go func() {
			for job := range bpQueueCh {
				job()
			}
		}()
	})
	// 若同设备已有旧提示（如 keyguard_locked 升级为 unsupported_panel），先关闭旧窗。
	bpSerialMu.Lock()
	if old := bpActiveByKey[ev.Serial]; old != 0 {
		bpPostMessageW.Call(old, 0x0010 /* WM_CLOSE */, 0, 0)
	}
	bpSerialMu.Unlock()

	select {
	case bpQueueCh <- func() { runBlackoutPopupBlocking(ev, onSwitch) }:
	default:
	}
}

// CloseBlackoutPopups 在应用退出时关闭所有未关闭的黑屏提示窗。
func CloseBlackoutPopups() {
	bpSerialMu.Lock()
	defer bpSerialMu.Unlock()
	for _, hwnd := range bpActiveByKey {
		if hwnd != 0 {
			bpPostMessageW.Call(hwnd, 0x0010 /* WM_CLOSE */, 0, 0)
		}
	}
}

func runBlackoutPopupBlocking(ev app.BlackoutNoticeEvent, onSwitch func(uintptr) error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	castHwnd := bridge.FindMainCastWindowHWND(ctx, ev.Serials)
	cancel()

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	classNamePtr, _ := syscall.UTF16PtrFromString(blackoutPopupClassName)
	hInst := getModuleHandle()
	bpClassOnce.Do(func() {
		cursor, _, _ := bpLoadCursorW.Call(0, 32512 /* IDC_ARROW */)
		wc := bpWndClassEx{
			CbSize:        uint32(unsafe.Sizeof(bpWndClassEx{})),
			Style:         0x0002 | 0x0001, // CS_HREDRAW | CS_VREDRAW
			LpfnWndProc:   bpWndProcPtr,
			HInstance:     hInst,
			HCursor:       cursor,
			LpszClassName: classNamePtr,
		}
		bpRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	})

	devName := strings.TrimSpace(ev.DevName)
	if devName == "" {
		devName = strings.TrimSpace(ev.Serial)
	}
	if devName == "" {
		devName = "当前设备"
	}

	lockOnly := ev.Reason == "keyguard_locked"
	warningLine := blackoutWarningLine
	if lockOnly {
		warningLine = ""
	}
	st := &blackoutPopupState{
		castHwnd:     castHwnd,
		dark:         appearanceDark.Load(),
		dpi:          96,
		serial:       ev.Serial,
		deviceLabel:  devName + " · 主投屏",
		messageLines: blackoutNoticeLines(ev.Reason),
		warningLine:  warningLine,
		showSwitch:   !lockOnly && onSwitch != nil,
		onSwitch:     onSwitch,
	}

	// 取目标锚定窗口的 DPI 与工作区，用于精准测宽确保警示行单行不折行。
	anchor := castHwnd
	if anchor == 0 || !isWindowVisible(anchor) {
		if ez := uintptr(atomic.LoadPointer(&hwndOnce)); ez != 0 && isWindowVisible(ez) {
			anchor = ez
		}
	}
	if anchor != 0 && bpGetDpiForWindow.Find() == nil {
		if r, _, _ := bpGetDpiForWindow.Call(anchor); r > 0 {
			st.dpi = int32(r)
		}
	}

	var mi bpMonitorInfo
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	mon, _, _ := bpMonitorFromWindow.Call(anchor, 2 /* MONITOR_DEFAULTTONEAREST */)
	if mon == 0 || mustMonitorInfo(mon, &mi) == false {
		mi.RcWork = bpRect{Left: 0, Top: 0, Right: 1920, Bottom: 1080}
	}
	workW := mi.RcWork.Right - mi.RcWork.Left
	workH := mi.RcWork.Bottom - mi.RcWork.Top

	st.computeLayout(workW)

	// 优先在主投屏窗口正中弹出；无主投屏窗时在 EZ 主窗或主屏工作区居中。
	posX := mi.RcWork.Left + (workW-st.width)/2
	posY := mi.RcWork.Top + (workH-st.height)/2
	if anchor != 0 && isWindowVisible(anchor) {
		var ar bpRect
		if r, _, _ := bpGetWindowRect.Call(anchor, uintptr(unsafe.Pointer(&ar))); r != 0 && ar.Right > ar.Left && ar.Bottom > ar.Top {
			posX = ar.Left + ((ar.Right - ar.Left) - st.width)/2
			posY = ar.Top + ((ar.Bottom - ar.Top) - st.height)/2
		}
	}
	margin := scaleDPI(12, st.dpi)
	if posX < mi.RcWork.Left+margin {
		posX = mi.RcWork.Left + margin
	}
	if posX+st.width > mi.RcWork.Right-margin {
		posX = mi.RcWork.Right - margin - st.width
	}
	if posY < mi.RcWork.Top+margin {
		posY = mi.RcWork.Top + margin
	}
	if posY+st.height > mi.RcWork.Bottom-margin {
		posY = mi.RcWork.Bottom - margin - st.height
	}

	titlePtr, _ := syscall.UTF16PtrFromString("未进入背光归零黑屏")
	const (
		wsPopup       = 0x80000000
		wsExTopmost   = 0x00000008
		wsExToolWin   = 0x00000080
	)
	hwnd, _, _ := bpCreateWindowExW.Call(
		wsExTopmost|wsExToolWin,
		uintptr(unsafe.Pointer(classNamePtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		wsPopup,
		uintptr(posX), uintptr(posY), uintptr(st.width), uintptr(st.height),
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return
	}
	st.hwnd = hwnd
	bpInstancesMu.Lock()
	bpInstances[hwnd] = st
	bpInstancesMu.Unlock()

	bpSerialMu.Lock()
	bpActiveByKey[ev.Serial] = hwnd
	bpSerialMu.Unlock()

	defer func() {
		bpInstancesMu.Lock()
		delete(bpInstances, hwnd)
		bpInstancesMu.Unlock()
		bpSerialMu.Lock()
		if bpActiveByKey[ev.Serial] == hwnd {
			delete(bpActiveByKey, ev.Serial)
		}
		bpSerialMu.Unlock()
	}()

	// Win11 原生圆角 + 原生 DWM 阴影与细描边。
	applyBlackoutPopupFrame(hwnd, st.dark)

	const (
		hwndTopmost   = ^uintptr(0) // HWND_TOPMOST (-1)
		swpShowWindow = 0x0040
	)
	bpSetWindowPos.Call(hwnd, hwndTopmost, uintptr(posX), uintptr(posY), uintptr(st.width), uintptr(st.height), swpShowWindow)
	bpShowWindow.Call(hwnd, 5 /* SW_SHOW */)
	bpUpdateWindow.Call(hwnd)

	if castHwnd != 0 {
		bpSetTimer.Call(hwnd, bpTimerCheckOwner, 250, 0)
	}

	var msg bpMsg
	for {
		ret, _, _ := bpGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		bpTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		bpDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func (st *blackoutPopupState) computeLayout(maxWorkW int32) {
	s := func(v int32) int32 { return scaleDPI(v, st.dpi) }

	padX := s(18)
	pillPadX := s(14)
	var winW int32
	if st.warningLine != "" {
		warnW := measureTextWidth(st.warningLine, -s(12), false)
		if warnW <= 0 {
			warnW = s(400)
		}
		winW = warnW + pillPadX*2 + padX*2
		if minW := s(420); winW < minW {
			winW = minW
		}
	} else {
		var maxLineW int32
		for _, line := range st.messageLines {
			if lw := measureTextWidth(line, -s(12), false); lw > maxLineW {
				maxLineW = lw
			}
		}
		winW = maxLineW + padX*2 + s(16)
		if minW := s(300); winW < minW {
			winW = minW
		}
	}
	if limit := maxWorkW - s(24); limit > s(280) && winW > limit {
		winW = limit
	}
	st.width = winW

	// 顶部标题 + 设备名 + 两行描述 + （可选单行警示条） + 按钮区
	st.closeRect = bpRect{
		Left:   winW - s(34),
		Top:    s(10),
		Right:  winW - s(10),
		Bottom: s(34),
	}

	msgLines := int32(len(st.messageLines))
	if msgLines < 1 {
		msgLines = 1
	}
	msgTop := s(60)
	msgLineH := s(19)
	msgBottom := msgTop + msgLines*msgLineH
	var btnTop int32
	if st.warningLine != "" {
		warnTop := msgBottom + s(12)
		warnH := s(32)
		st.warningRect = bpRect{
			Left:   padX,
			Top:    warnTop,
			Right:  winW - padX,
			Bottom: warnTop + warnH,
		}
		btnTop = st.warningRect.Bottom + s(16)
	} else {
		st.warningRect = bpRect{}
		btnTop = msgBottom + s(16)
	}
	btnH := s(32)
	okW := s(84)
	if st.showSwitch {
		swW := s(128)
		gap := s(10)
		totalW := okW + gap + swW
		startX := (winW - totalW) / 2
		st.okRect = bpRect{Left: startX, Top: btnTop, Right: startX + okW, Bottom: btnTop + btnH}
		st.switchRect = bpRect{Left: startX + okW + gap, Top: btnTop, Right: startX + totalW, Bottom: btnTop + btnH}
	} else {
		okW = s(96)
		startX := (winW - okW) / 2
		st.okRect = bpRect{Left: startX, Top: btnTop, Right: startX + okW, Bottom: btnTop + btnH}
		st.switchRect = bpRect{}
	}
	st.height = btnTop + btnH + s(18)
}

func blackoutPopupWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	bpInstancesMu.Lock()
	st := bpInstances[hwnd]
	bpInstancesMu.Unlock()
	if st == nil {
		r, _, _ := bpDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return r
	}

	switch msg {
	case 0x0014: // WM_ERASEBKGND
		return 1

	case 0x000F: // WM_PAINT
		st.paint(hwnd)
		return 0

	case 0x0200: // WM_MOUSEMOVE
		x := int32(int16(lParam & 0xffff))
		y := int32(int16((lParam >> 16) & 0xffff))
		hit := st.hitTest(x, y)
		if hit != st.hoverHit {
			st.hoverHit = hit
			bpInvalidateRect.Call(hwnd, 0, 0)
		}
		if !st.tracking {
			tme := bpTrackMouse{
				CbSize:    uint32(unsafe.Sizeof(bpTrackMouse{})),
				DwFlags:   0x00000002, // TME_LEAVE
				HwndTrack: hwnd,
			}
			bpTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			st.tracking = true
		}
		return 0

	case 0x02A3: // WM_MOUSELEAVE
		st.tracking = false
		if st.hoverHit != bpHitNone {
			st.hoverHit = bpHitNone
			bpInvalidateRect.Call(hwnd, 0, 0)
		}
		return 0

	case 0x0020: // WM_SETCURSOR
		if st.hoverHit != bpHitNone {
			c, _, _ := bpLoadCursorW.Call(0, 32649 /* IDC_HAND */)
			bpSetCursor.Call(c)
			return 1
		}
		c, _, _ := bpLoadCursorW.Call(0, 32512 /* IDC_ARROW */)
		bpSetCursor.Call(c)
		return 1

	case 0x0201: // WM_LBUTTONDOWN
		x := int32(int16(lParam & 0xffff))
		y := int32(int16((lParam >> 16) & 0xffff))
		if st.hitTest(x, y) == bpHitNone {
			bpReleaseCapture.Call()
			bpSendMessageW.Call(hwnd, 0x00A1 /* WM_NCLBUTTONDOWN */, 2 /* HTCAPTION */, 0)
			return 0
		}
		return 0

	case 0x0202: // WM_LBUTTONUP
		x := int32(int16(lParam & 0xffff))
		y := int32(int16((lParam >> 16) & 0xffff))
		switch st.hitTest(x, y) {
		case bpHitClose, bpHitOK:
			bpDestroyWindow.Call(hwnd)
		case bpHitSwitch:
			if st.onSwitch != nil && st.switchedMsg == "" {
				if err := st.onSwitch(st.castHwnd); err != nil {
					st.errMsg = err.Error()
					bpInvalidateRect.Call(hwnd, 0, 0)
				} else {
					st.switchedMsg = "已对当前主投屏启用「关闭屏幕」"
					st.showSwitch = false
					st.switchRect = bpRect{}
					st.hoverHit = bpHitNone
					bpInvalidateRect.Call(hwnd, 0, 0)
					bpSetTimer.Call(hwnd, bpTimerAutoClose, 900, 0)
				}
			}
		}
		return 0

	case 0x0100: // WM_KEYDOWN
		if wParam == 0x1B /* VK_ESCAPE */ {
			bpDestroyWindow.Call(hwnd)
			return 0
		}

	case 0x0113: // WM_TIMER
		switch wParam {
		case bpTimerCheckOwner:
			if st.castHwnd != 0 {
				alive, _, _ := bpIsWindow.Call(st.castHwnd)
				if alive == 0 {
					bpDestroyWindow.Call(hwnd)
				}
			}
		case bpTimerAutoClose:
			bpKillTimer.Call(hwnd, bpTimerAutoClose)
			bpDestroyWindow.Call(hwnd)
		}
		return 0

	case 0x0010: // WM_CLOSE
		bpDestroyWindow.Call(hwnd)
		return 0

	case 0x0002: // WM_DESTROY
		bpKillTimer.Call(hwnd, bpTimerCheckOwner)
		bpKillTimer.Call(hwnd, bpTimerAutoClose)
		bpPostQuitMessage.Call(0)
		return 0
	}

	r, _, _ := bpDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func (st *blackoutPopupState) hitTest(x, y int32) int {
	if pointInRect(st.closeRect, x, y) {
		return bpHitClose
	}
	if st.switchedMsg == "" {
		if pointInRect(st.okRect, x, y) {
			return bpHitOK
		}
		if st.showSwitch && pointInRect(st.switchRect, x, y) {
			return bpHitSwitch
		}
	}
	return bpHitNone
}

func (st *blackoutPopupState) paint(hwnd uintptr) {
	var ps bpPaintStruct
	hdc, _, _ := bpBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	defer bpEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))

	var rc bpRect
	bpGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	w := rc.Right - rc.Left
	h := rc.Bottom - rc.Top
	if w <= 0 || h <= 0 {
		return
	}

	memDC, _, _ := bpCreateCompatibleDC.Call(hdc)
	bmp, _, _ := bpCreateCompatibleBitmap.Call(hdc, uintptr(w), uintptr(h))
	oldBmp, _, _ := bpSelectObject.Call(memDC, bmp)
	defer func() {
		bpSelectObject.Call(memDC, oldBmp)
		bpDeleteObject.Call(bmp)
		bpDeleteDC.Call(memDC)
	}()

	s := func(v int32) int32 { return scaleDPI(v, st.dpi) }

	// 主题配色
	bgColor := rgbColor(255, 255, 255)
	titleColor := rgbColor(26, 32, 29)
	subColor := rgbColor(115, 127, 121)
	bodyColor := rgbColor(58, 68, 63)
	warnBg := rgbColor(255, 247, 232)
	warnBorder := rgbColor(244, 224, 184)
	warnText := rgbColor(154, 101, 15)
	okBg := rgbColor(255, 255, 255)
	okHover := rgbColor(242, 246, 244)
	okBorder := rgbColor(212, 221, 216)
	okText := rgbColor(44, 53, 49)
	priBg := rgbColor(67, 168, 132)
	priHover := rgbColor(54, 145, 112)
	priText := rgbColor(255, 255, 255)
	closeColor := rgbColor(125, 138, 132)
	closeHoverBg := rgbColor(237, 242, 239)
	okMsgBg := rgbColor(232, 246, 240)
	okMsgText := rgbColor(34, 110, 83)

	if st.dark {
		bgColor = rgbColor(28, 31, 29)
		titleColor = rgbColor(236, 240, 233)
		subColor = rgbColor(156, 166, 160)
		bodyColor = rgbColor(208, 216, 211)
		warnBg = rgbColor(54, 42, 20)
		warnBorder = rgbColor(94, 72, 30)
		warnText = rgbColor(244, 198, 108)
		okBg = rgbColor(38, 43, 40)
		okHover = rgbColor(50, 56, 52)
		okBorder = rgbColor(66, 74, 69)
		okText = rgbColor(220, 227, 222)
		priBg = rgbColor(67, 168, 132)
		priHover = rgbColor(77, 184, 146)
		priText = rgbColor(255, 255, 255)
		closeColor = rgbColor(156, 166, 160)
		closeHoverBg = rgbColor(50, 56, 52)
		okMsgBg = rgbColor(28, 56, 45)
		okMsgText = rgbColor(131, 212, 180)
	}

	bgBrush, _, _ := bpCreateSolidBrush.Call(uintptr(bgColor))
	bpFillRect.Call(memDC, uintptr(unsafe.Pointer(&rc)), bgBrush)
	bpDeleteObject.Call(bgBrush)

	bpSetBkMode.Call(memDC, 1 /* TRANSPARENT */)

	// 右上角关闭按钮
	if st.hoverHit == bpHitClose {
		drawRoundedBox(memDC, st.closeRect, s(8), closeHoverBg, closeHoverBg)
	}
	drawCloseCross(memDC, st.closeRect, s(1), closeColor)

	// 标题（居中）
	titleFont := makeFont(-s(14), true)
	drawCenteredText(memDC, "未进入背光归零黑屏", bpRect{Left: s(36), Top: s(14), Right: w - s(36), Bottom: s(36)}, titleFont, titleColor)
	bpDeleteObject.Call(titleFont)

	// 设备副标题（居中）
	subFont := makeFont(-s(11), false)
	drawCenteredText(memDC, st.deviceLabel, bpRect{Left: s(20), Top: s(36), Right: w - s(20), Bottom: s(54)}, subFont, subColor)
	bpDeleteObject.Call(subFont)

	// 描述文案（小一点、精简、居中）
	bodyFont := makeFont(-s(12), false)
	lineH := s(19)
	for i, line := range st.messageLines {
		top := s(60) + int32(i)*lineH
		drawCenteredText(memDC, line, bpRect{Left: s(18), Top: top, Right: w - s(18), Bottom: top + lineH}, bodyFont, bodyColor)
	}
	bpDeleteObject.Call(bodyFont)

	// 警示条（单行居中，无句号；锁屏提示时不展示）
	if st.warningLine != "" {
		drawRoundedBox(memDC, st.warningRect, s(8), warnBg, warnBorder)
		warnFont := makeFont(-s(12), false)
		drawCenteredText(memDC, st.warningLine, st.warningRect, warnFont, warnText)
		bpDeleteObject.Call(warnFont)
	}

	// 底部操作区或已切换提示
	if st.switchedMsg != "" {
		pill := bpRect{Left: s(18), Top: st.okRect.Top, Right: w - s(18), Bottom: st.okRect.Bottom}
		drawRoundedBox(memDC, pill, s(8), okMsgBg, okMsgBg)
		f := makeFont(-s(12), true)
		drawCenteredText(memDC, st.switchedMsg, pill, f, okMsgText)
		bpDeleteObject.Call(f)
	} else {
		if st.errMsg != "" {
			errFont := makeFont(-s(11), false)
			errColor := rgbColor(180, 35, 24)
			if st.dark {
				errColor = rgbColor(248, 128, 120)
			}
			errTop := st.warningRect.Bottom + s(1)
			if st.warningLine == "" {
				errTop = st.okRect.Top - s(16)
			}
			drawCenteredText(memDC, st.errMsg, bpRect{Left: s(18), Top: errTop, Right: w - s(18), Bottom: st.okRect.Top - s(1)}, errFont, errColor)
			bpDeleteObject.Call(errFont)
		}
		btnFont := makeFont(-s(12), false)
		btnBold := makeFont(-s(12), true)

		if st.showSwitch {
			curOkBg := okBg
			if st.hoverHit == bpHitOK {
				curOkBg = okHover
			}
			drawRoundedBox(memDC, st.okRect, s(8), curOkBg, okBorder)
			drawCenteredText(memDC, "知道了", st.okRect, btnFont, okText)

			curPriBg := priBg
			if st.hoverHit == bpHitSwitch {
				curPriBg = priHover
			}
			drawRoundedBox(memDC, st.switchRect, s(8), curPriBg, curPriBg)
			drawCenteredText(memDC, "改用「关闭屏幕」", st.switchRect, btnBold, priText)
		} else {
			curPriBg := priBg
			if st.hoverHit == bpHitOK {
				curPriBg = priHover
			}
			drawRoundedBox(memDC, st.okRect, s(8), curPriBg, curPriBg)
			drawCenteredText(memDC, "知道了", st.okRect, btnBold, priText)
		}
		bpDeleteObject.Call(btnFont)
		bpDeleteObject.Call(btnBold)
	}

	bpBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), memDC, 0, 0, 0x00CC0020 /* SRCCOPY */)
}

func makeFont(height int32, bold bool) uintptr {
	weight := uintptr(400)
	if bold {
		weight = 600
	}
	face, _ := syscall.UTF16PtrFromString("Microsoft YaHei UI")
	f, _, _ := bpCreateFontW.Call(
		uintptr(height), 0, 0, 0, weight, 0, 0, 0,
		1 /* DEFAULT_CHARSET */, 0, 0, 5 /* CLEARTYPE_QUALITY */, 0,
		uintptr(unsafe.Pointer(face)),
	)
	return f
}

func measureTextWidth(text string, fontHeight int32, bold bool) int32 {
	hdc, _, _ := bpGetDC.Call(0)
	if hdc == 0 {
		return 0
	}
	defer bpReleaseDC.Call(0, hdc)
	f := makeFont(fontHeight, bold)
	if f == 0 {
		return 0
	}
	defer bpDeleteObject.Call(f)
	old, _, _ := bpSelectObject.Call(hdc, f)
	defer bpSelectObject.Call(hdc, old)
	u16, _ := syscall.UTF16FromString(text)
	if len(u16) <= 1 {
		return 0
	}
	var sz bpSize
	bpGetTextExtentPoint32W.Call(hdc, uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)-1), uintptr(unsafe.Pointer(&sz)))
	return sz.CX
}

func drawRoundedBox(dc uintptr, r bpRect, radius int32, fillColor, borderColor uint32) {
	br, _, _ := bpCreateSolidBrush.Call(uintptr(fillColor))
	pen, _, _ := bpCreatePen.Call(0 /* PS_SOLID */, 1, uintptr(borderColor))
	oldBr, _, _ := bpSelectObject.Call(dc, br)
	oldPen, _, _ := bpSelectObject.Call(dc, pen)
	bpRoundRect.Call(dc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom), uintptr(radius*2), uintptr(radius*2))
	bpSelectObject.Call(dc, oldBr)
	bpSelectObject.Call(dc, oldPen)
	bpDeleteObject.Call(br)
	bpDeleteObject.Call(pen)
}

func drawCloseCross(dc uintptr, r bpRect, stroke int32, color uint32) {
	if stroke < 1 {
		stroke = 1
	}
	pen, _, _ := bpCreatePen.Call(0 /* PS_SOLID */, uintptr(stroke), uintptr(color))
	old, _, _ := bpSelectObject.Call(dc, pen)
	cx := (r.Left + r.Right) / 2
	cy := (r.Top + r.Bottom) / 2
	d := (r.Right - r.Left) / 5
	if d < 4 {
		d = 4
	}
	bpMoveToEx.Call(dc, uintptr(cx-d), uintptr(cy-d), 0)
	bpLineTo.Call(dc, uintptr(cx+d+1), uintptr(cy+d+1))
	bpMoveToEx.Call(dc, uintptr(cx+d), uintptr(cy-d), 0)
	bpLineTo.Call(dc, uintptr(cx-d-1), uintptr(cy+d+1))
	bpSelectObject.Call(dc, old)
	bpDeleteObject.Call(pen)
}

func drawCenteredText(dc uintptr, text string, r bpRect, font uintptr, color uint32) {
	old, _, _ := bpSelectObject.Call(dc, font)
	defer bpSelectObject.Call(dc, old)
	bpSetTextColor.Call(dc, uintptr(color))
	u16, _ := syscall.UTF16FromString(text)
	if len(u16) <= 1 {
		return
	}
	const flags = 0x00000001 | 0x00000004 | 0x00000020 | 0x00000800 | 0x00008000 // DT_CENTER | DT_VCENTER | DT_SINGLELINE | DT_NOPREFIX | DT_END_ELLIPSIS
	bpDrawTextW.Call(dc, uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)-1), uintptr(unsafe.Pointer(&r)), flags)
}

func applyBlackoutPopupFrame(hwnd uintptr, dark bool) {
	if bpDwmSetWindowAttribute.Find() != nil {
		return
	}
	corner := uint32(2) // DWMWCP_ROUND
	bpDwmSetWindowAttribute.Call(hwnd, 33 /* DWMWA_WINDOW_CORNER_PREFERENCE */, uintptr(unsafe.Pointer(&corner)), 4)
	border := rgbColor(214, 222, 218)
	if dark {
		border = rgbColor(58, 66, 61)
	}
	bpDwmSetWindowAttribute.Call(hwnd, 34 /* DWMWA_BORDER_COLOR */, uintptr(unsafe.Pointer(&border)), 4)
}

func isWindowVisible(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	r, _, _ := bpIsWindowVisible.Call(hwnd)
	return r != 0
}

func mustMonitorInfo(mon uintptr, mi *bpMonitorInfo) bool {
	r, _, _ := bpGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(mi)))
	return r != 0
}

func getModuleHandle() uintptr {
	h, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	return h
}
