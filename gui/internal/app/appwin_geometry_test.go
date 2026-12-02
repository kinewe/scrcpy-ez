package app

import (
	"testing"
	"time"

	"scrcpy-ez/gui/internal/adb"
)

func withWindowPosVisible(t *testing.T, fn func(x, y, w, h int) bool) {
	t.Helper()
	prev := windowPosVisible
	windowPosVisible = fn
	t.Cleanup(func() { windowPosVisible = prev })
}

func TestAppWinGeometryWriteBackPerDeviceAppAndTransport(t *testing.T) {
	withWindowPosVisible(t, func(x, y, w, h int) bool { return true })

	e := newAppWinParamsEnv(t)
	if err := saveLegacyFixture(e.a.profiles, "PAD", DefaultProfile()); err != nil {
		t.Fatal(err)
	}
	e.a.physMu.Lock()
	e.a.physCache["device:PAD"] = devPhys{longSide: 3200, dpi: 440, at: time.Now()}
	e.a.physMu.Unlock()

	idK80 := e.a.profiles.ResolveKey("K80")
	setDevices(e.a, []adb.Device{
		{Serial: "K80", State: "device", ConnType: "usb", Res: "3200x1440", FPS: 120},
		{Serial: "PAD", State: "device", ConnType: "usb", Res: "3200x2136", FPS: 120},
	})

	// 1. USB resize on K80 / pkg.a -> writes Size, reduced RatioW:RatioH, and WindowX/Y ONLY to USB
	if err := e.a.StartAppWin("K80", "pkg.a", "AppA"); err != nil {
		t.Fatal(err)
	}
	e.f.waitParams(t, 1)
	e.fireLine("SCRCPY_EZ_WINDOW_RESIZED w=960 h=1080 x=320 y=140")

	v, err := e.a.GetAppWinParams("K80", "pkg.a")
	if err != nil {
		t.Fatal(err)
	}
	if !v.UsbSet || v.Usb.Size != "1080" || v.Usb.RatioW != 8 || v.Usb.RatioH != 9 ||
		!v.Usb.WindowPosSet || v.Usb.WindowX != 320 || v.Usb.WindowY != 140 {
		t.Fatalf("USB geometry not persisted as expected: %+v", v.Usb)
	}
	if v.WifiSet || v.Wifi.RatioW != 0 || v.Wifi.RatioH != 0 || v.Wifi.WindowPosSet {
		t.Fatalf("WiFi slot must remain untouched after USB drag: set=%v %+v", v.WifiSet, v.Wifi)
	}

	// 2. Per-app isolation: pkg.b on same device K80 must remain default
	vOtherApp, err := e.a.GetAppWinParams("K80", "pkg.b")
	if err != nil {
		t.Fatal(err)
	}
	if vOtherApp.UsbSet || vOtherApp.Usb.WindowPosSet {
		t.Fatalf("unrelated app on same device was modified: %+v", vOtherApp.Usb)
	}

	// 3. Per-device isolation: pkg.a on device PAD must remain default
	vOtherDev, err := e.a.GetAppWinParams("PAD", "pkg.a")
	if err != nil {
		t.Fatal(err)
	}
	if vOtherDev.UsbSet || vOtherDev.Usb.WindowPosSet {
		t.Fatalf("same app on another device was modified: %+v", vOtherDev.Usb)
	}

	// 4. Mid-session switch from USB to WiFi (KindSpec Wired=false), then resize -> writes ONLY to WiFi
	e.fireLine("[流畅] 无线模式：自动档（h264/15M/1920/60fps）")
	e.fireLine("SCRCPY_EZ_WINDOW_RESIZED w=1280 h=720 x=-1100 y=220")

	v2, err := e.a.GetAppWinParams("K80", "pkg.a")
	if err != nil {
		t.Fatal(err)
	}
	if !v2.WifiSet || v2.Wifi.Size != "1280" || v2.Wifi.RatioW != 16 || v2.Wifi.RatioH != 9 ||
		!v2.Wifi.WindowPosSet || v2.Wifi.WindowX != -1100 || v2.Wifi.WindowY != 220 {
		t.Fatalf("WiFi geometry not persisted after route switch: %+v", v2.Wifi)
	}
	// USB slot must still hold its own independent values
	if v2.Usb.Size != "1080" || v2.Usb.RatioW != 8 || v2.Usb.RatioH != 9 ||
		!v2.Usb.WindowPosSet || v2.Usb.WindowX != 320 || v2.Usb.WindowY != 140 {
		t.Fatalf("USB geometry was clobbered by WiFi drag: %+v", v2.Usb)
	}

	// 5. Disk persistence round-trip
	reloaded := NewProfileStore(e.a.profiles.Path())
	if err := reloaded.Load(); err != nil {
		t.Fatal(err)
	}
	entry, ok := reloaded.Entry(idK80)
	if !ok {
		t.Fatal("device entry missing after reload")
	}
	got := entry.AppParams["pkg.a"]
	if got.Usb.Size != "1080" || got.Usb.RatioW != 8 || got.Usb.RatioH != 9 ||
		!got.Usb.WindowPosSet || got.Usb.WindowX != 320 || got.Usb.WindowY != 140 ||
		got.Wifi.Size != "1280" || got.Wifi.RatioW != 16 || got.Wifi.RatioH != 9 ||
		!got.Wifi.WindowPosSet || got.Wifi.WindowX != -1100 || got.Wifi.WindowY != 220 {
		t.Fatalf("reloaded profile mismatch: %+v", got)
	}

	// 6. Close and relaunch on USB -> injects exact reconstructed WxH and USB position, plus WiFi set independently
	e.fireExit(0)
	waitAppWins(t, e.a, 0)
	if err := e.a.StartAppWin("K80", "pkg.a", "AppA"); err != nil {
		t.Fatal(err)
	}
	p := e.f.waitParams(t, 2)
	if p.VdUsb.Size != "960x1080" || p.VdUsb.FollowMainOrientation ||
		!p.VdUsb.WindowPosSet || p.VdUsb.WindowX != 320 || p.VdUsb.WindowY != 140 {
		t.Fatalf("relaunch USB params mismatch: %+v", p.VdUsb)
	}
	if p.VdWifi.Size != "1280x720" || p.VdWifi.FollowMainOrientation ||
		!p.VdWifi.WindowPosSet || p.VdWifi.WindowX != -1100 || p.VdWifi.WindowY != 220 {
		t.Fatalf("relaunch WiFi params mismatch: %+v", p.VdWifi)
	}
	if !p.VdWindowPosSet || p.VdWindowX != 320 || p.VdWindowY != 140 {
		t.Fatalf("fallback single-set position should match launch mode (USB): %+v", p)
	}

	// 7. Saving unrelated settings via SaveAppWinParams must preserve remembered window position
	if err := e.a.SaveAppWinParams("K80", "pkg.a",
		`{"mode":"usb","size":"1080","ratioW":8,"ratioH":9,"fps":90,"bitrate":32,"flex":true,"audio":"pc"}`); err != nil {
		t.Fatal(err)
	}
	v3, err := e.a.GetAppWinParams("K80", "pkg.a")
	if err != nil {
		t.Fatal(err)
	}
	if !v3.Usb.WindowPosSet || v3.Usb.WindowX != 320 || v3.Usb.WindowY != 140 || v3.Usb.FPS != 90 {
		t.Fatalf("SaveAppWinParams lost remembered window position: %+v", v3.Usb)
	}
}

func TestAppWinMoveOnlyPreservesDefaultRatioAndSupportsOriginZero(t *testing.T) {
	withWindowPosVisible(t, func(x, y, w, h int) bool { return true })

	e := newAppWinParamsEnv(t)
	setDevices(e.a, []adb.Device{{Serial: "K80", State: "device", ConnType: "usb", Res: "3200x1440", FPS: 120}})
	if err := e.a.StartAppWin("K80", "pkg.move", "MoveApp"); err != nil {
		t.Fatal(err)
	}
	e.f.waitParams(t, 1)

	// Move window to (0, 0) without resizing
	e.fireLine("SCRCPY_EZ_WINDOW_MOVED x=0 y=0")

	v, err := e.a.GetAppWinParams("K80", "pkg.move")
	if err != nil {
		t.Fatal(err)
	}
	if !v.Usb.WindowPosSet || v.Usb.WindowX != 0 || v.Usb.WindowY != 0 {
		t.Fatalf("origin (0,0) window position not persisted: %+v", v.Usb)
	}
	if v.Usb.RatioW != 0 || v.Usb.RatioH != 0 || v.Usb.Size != v.UsbDef.Size {
		t.Fatalf("move-only must not alter default size or follow-device ratio: %+v (def=%+v)", v.Usb, v.UsbDef)
	}
	if v.WifiSet || v.Wifi.WindowPosSet {
		t.Fatalf("WiFi slot must remain untouched on USB move: %+v", v.Wifi)
	}
}

func TestAppWinOffscreenSavedPositionFallsBackToCentered(t *testing.T) {
	e := newAppWinParamsEnv(t)
	setDevices(e.a, []adb.Device{{Serial: "K80", State: "device", ConnType: "usb", Res: "3200x1440", FPS: 120}})
	if err := e.a.StartAppWin("K80", "pkg.mon", "MonApp"); err != nil {
		t.Fatal(err)
	}
	e.f.waitParams(t, 1)
	e.fireLine("SCRCPY_EZ_WINDOW_MOVED x=2500 y=150")
	e.fireExit(0)
	waitAppWins(t, e.a, 0)

	// Simulate secondary monitor disconnected -> saved position is offscreen
	withWindowPosVisible(t, func(x, y, w, h int) bool { return x < 1920 })
	if err := e.a.StartAppWin("K80", "pkg.mon", "MonApp"); err != nil {
		t.Fatal(err)
	}
	p := e.f.waitParams(t, 2)
	if p.VdUsb.WindowPosSet || p.VdWindowPosSet {
		t.Fatalf("offscreen saved position should fall back to centered: usb=%+v single=%v", p.VdUsb, p.VdWindowPosSet)
	}
}

func TestWeChatScannerExemptFromGeometryPersistenceAndLaunchOverride(t *testing.T) {
	withWindowPosVisible(t, func(x, y, w, h int) bool { return true })

	e := newAppWinParamsEnv(t)
	setDevices(e.a, []adb.Device{{Serial: "K80", State: "device", ConnType: "usb", Res: "3200x1440", FPS: 120}})

	// 1. Dragging/resizing WeChat Scanner must NOT persist anything into com.tencent.mm profile
	if err := e.a.StartWeChatScanner("K80"); err != nil {
		t.Fatal(err)
	}
	e.f.waitParams(t, 1)
	e.fireLine("SCRCPY_EZ_WINDOW_RESIZED w=800 h=900 x=400 y=200")
	e.fireLine("SCRCPY_EZ_WINDOW_MOVED x=500 y=250")

	v, err := e.a.GetAppWinParams("K80", "com.tencent.mm")
	if err != nil {
		t.Fatal(err)
	}
	if v.UsbSet || v.WifiSet || v.Usb.WindowPosSet || v.Wifi.WindowPosSet || v.Usb.RatioW != 0 {
		t.Fatalf("WeChat scanner drag must not write into com.tencent.mm profile: usb=%+v wifi=%+v", v.Usb, v.Wifi)
	}
	e.fireExit(0)
	waitAppWins(t, e.a, 0)

	// 2. Normal WeChat window DOES persist its own geometry on drag
	if err := e.a.StartAppWin("K80", "com.tencent.mm", "微信"); err != nil {
		t.Fatal(err)
	}
	e.f.waitParams(t, 2)
	e.fireLine("SCRCPY_EZ_WINDOW_RESIZED w=900 h=1200 x=180 y=90")
	e.fireExit(0)
	waitAppWins(t, e.a, 0)

	vWeChat, err := e.a.GetAppWinParams("K80", "com.tencent.mm")
	if err != nil {
		t.Fatal(err)
	}
	if !vWeChat.UsbSet || vWeChat.Usb.Size != "1200" || vWeChat.Usb.RatioW != 3 || vWeChat.Usb.RatioH != 4 ||
		!vWeChat.Usb.WindowPosSet || vWeChat.Usb.WindowX != 180 || vWeChat.Usb.WindowY != 90 {
		t.Fatalf("normal WeChat drag should persist: %+v", vWeChat.Usb)
	}

	// 3. Reopening WeChat Scanner via device-page button STILL uses default size, default ratio, and centered position
	if err := e.a.StartWeChatScanner("K80"); err != nil {
		t.Fatal(err)
	}
	pScan := e.f.waitParams(t, 3)
	if pScan.VdUsb.Size != "2560x1152" || !pScan.VdUsb.FollowMainOrientation || pScan.VdUsb.WindowPosSet || pScan.VdWindowPosSet {
		t.Fatalf("WeChat scanner must always launch with defaults and centered position, got: %+v (single pos=%v)", pScan.VdUsb, pScan.VdWindowPosSet)
	}
}
