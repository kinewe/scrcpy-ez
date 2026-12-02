package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"scrcpy-ez/gui/internal/bridge"
)

// --- 设置面板两个开关：settings.json 持久化 + 与 profiles.json 分离 ---

// 出厂默认：参数控件显示（现状）、关闭窗口完整退出（现状）。
func TestSettingsDefaultsWhenFileMissing(t *testing.T) {
	dir := t.TempDir()
	s := NewSettingsStore(filepath.Join(dir, "settings.json"))
	if err := s.Load(); err != nil {
		t.Fatalf("文件缺失不应报错: %v", err)
	}
	got := s.Get()
	if !got.ShowParamOverlay || got.CloseToTray || got.ForcePerspectiveColorKey || !got.AutoBlackoutMainCast || got.AutoBlackoutMode != AutoBlackoutModeBacklight {
		t.Fatalf("默认值应为 {显示, 不最小化到托盘, 背光归零}，实际 %+v", got)
	}
}

// 写盘 → 新实例 Load → 值保持一致（重启 GUI 后设置保持）。
func TestSettingsPersistRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	s := NewSettingsStore(path)
	_ = s.Load()
	if err := s.Set(false, true); err != nil {
		t.Fatal(err)
	}

	s2 := NewSettingsStore(path)
	if err := s2.Load(); err != nil {
		t.Fatal(err)
	}
	if got := s2.Get(); got.ShowParamOverlay || !got.CloseToTray {
		t.Fatalf("跨实例往返持久化失败: %+v", got)
	}
}

// 落盘内容只含全局设置（不混入设备档案），且不留 .tmp 残留。
func TestSettingsFileContentIsolated(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	s := NewSettingsStore(path)
	_ = s.Load()
	if err := s.Set(true, true); err != nil {
		t.Fatal(err)
	}

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("settings.json 非法 JSON: %v", err)
	}
	if len(m) != 11 || m["videoSmoothing"] != false || m["videoSmoothingFrames"] != float64(2) || m["showParamOverlay"] != true || m["closeToTray"] != true || m["keepDeviceAwake"] != true || m["autoBlackoutMainCast"] != true || m["autoBlackoutMode"] != AutoBlackoutModeBacklight || m["otherAppWinSystemDecorations"] != true || m["notificationDefault"] != true || m["notificationPreview"] != true || m["notificationCopyMinutes"] != float64(1440) {
		t.Fatalf("settings.json 应只含全局设置: %v", m)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("原子写不应留下 .tmp 残留: %v", err)
	}
}

// 旧文件缺键 → 缺的键用默认值（不会把"显示"被零值 false 吃掉）。
func TestSettingsPartialFileKeepsDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte(`{"closeToTray": true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s := NewSettingsStore(path)
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	got := s.Get()
	if !got.ShowParamOverlay || !got.CloseToTray {
		t.Fatalf("缺键应保持默认（显示），实际 %+v", got)
	}
}

// 损坏文件 → 不阻断启动，回落默认值。
func TestSettingsCorruptFileFallsBackToDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte("{ not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := NewSettingsStore(path)
	if err := s.Load(); err == nil {
		t.Fatalf("损坏文件应返回错误（调用方按默认继续）")
	}
	if got := s.Get(); !got.ShowParamOverlay || got.CloseToTray {
		t.Fatalf("损坏文件应保持默认值，实际 %+v", got)
	}
}

// App 侧：SetSettings 立即反映到快照，并落盘（新 App 同路径重新加载后一致）。
func TestAppSettingsSnapshotAndReload(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")

	a := New(Config{BatPath: "C:\\x\\投屏启动.bat", AdbPath: "C:\\x\\adb.exe",
		Version: "test", SettingsPath: path})
	if got := a.Snapshot().Settings; !got.ShowParamOverlay || got.CloseToTray {
		t.Fatalf("新 App 快照默认值应为 {显示, 不最小化到托盘}: %+v", got)
	}
	if err := a.SetSettings(false, true); err != nil {
		t.Fatal(err)
	}
	if err := a.SetForcePerspectiveColorKey(true); err != nil {
		t.Fatal(err)
	}
	if got := a.Snapshot().Settings; got.ShowParamOverlay || !got.CloseToTray || !got.ForcePerspectiveColorKey {
		t.Fatalf("SetSettings 后快照应立即更新: %+v", got)
	}

	a2 := New(Config{BatPath: "C:\\x\\投屏启动.bat", AdbPath: "C:\\x\\adb.exe",
		Version: "test", SettingsPath: path})
	if got := a2.Settings(); got.ShowParamOverlay || !got.CloseToTray || !got.ForcePerspectiveColorKey {
		t.Fatalf("重启（新实例）后设置应保持: %+v", got)
	}
}

// 开关 A 贯通：启动投屏时按当前设置注入 CastParams（本轮由 UI 的 bat 注入消费）。
func TestStartCastInjectsParamOverlaySetting(t *testing.T) {
	cases := []struct {
		name    string
		setting bool
	}{
		{"开关 A 开（默认）：注入显示", true},
		{"开关 A 关：注入隐藏", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			a := New(Config{BatPath: "C:\\x\\投屏启动.bat", AdbPath: "C:\\x\\adb.exe",
				Version: "test", SettingsPath: filepath.Join(dir, "settings.json")})
			f := &fakeRunner{exitCode: -1}
			a.SetRunnerFactory(func(string, func(string), func(int)) (Runner, error) { return f, nil })

			if err := a.SetSettings(tc.setting, false); err != nil {
				t.Fatal(err)
			}
			if err := a.StartCast("12345TESTA"); err != nil {
				t.Fatal(err)
			}
			p := f.waitParams(t, 1)
			if !p.OverlayVisibleSet {
				t.Fatalf("GUI 会话必须显式注入参数控件可见性: %+v", p)
			}
			if p.OverlayVisible != tc.setting {
				t.Fatalf("注入值 %v，期望 %v", p.OverlayVisible, tc.setting)
			}
		})
	}
}

// 设置与设备档案互不干扰：写设置不动 profiles.json，写档案不动 settings.json。
func TestSettingsSeparateFromProfiles(t *testing.T) {
	dir := t.TempDir()
	settingsPath := filepath.Join(dir, "settings.json")
	profilesPath := filepath.Join(dir, "profiles.json")

	a := New(Config{BatPath: "C:\\x\\投屏启动.bat", AdbPath: "C:\\x\\adb.exe",
		Version: "test", ProfilesPath: profilesPath, SettingsPath: settingsPath})
	if err := a.SetSettings(false, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(profilesPath); !os.IsNotExist(err) {
		t.Fatalf("写设置不应创建/修改 profiles.json: %v", err)
	}
	if err := a.SetDeviceOrder([]string{"dev-a"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatalf("设备档案写入不应影响 settings.json: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil || len(m) != 11 || m["autoBlackoutMainCast"] != true || m["autoBlackoutMode"] != AutoBlackoutModeBacklight || m["videoSmoothing"] != false || m["videoSmoothingFrames"] != float64(2) || m["notificationDefault"] != true || m["notificationPreview"] != true || m["notificationCopyMinutes"] != float64(1440) {
		t.Fatalf("settings.json 被设备档案污染: %s (err=%v)", b, err)
	}
}

func TestAutoBlackoutModePersistenceAndValidation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	s := NewSettingsStore(path)
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAutoBlackoutMode("invalid"); err == nil {
		t.Fatal("非法黑屏方式应拒绝")
	}
	if err := s.SetAutoBlackoutMode(AutoBlackoutModeDisplayPower); err != nil {
		t.Fatal(err)
	}
	reloaded := NewSettingsStore(path)
	if err := reloaded.Load(); err != nil {
		t.Fatal(err)
	}
	if got := reloaded.Get().AutoBlackoutMode; got != AutoBlackoutModeDisplayPower {
		t.Fatalf("黑屏方式未持久化: got=%q", got)
	}
}

func TestParseBacklightNoticeReason(t *testing.T) {
	cases := []struct {
		line       string
		wantReason string
		wantOK     bool
	}{
		{"[cleanup] WARN: SCRCPY_EZ_DISPLAY_BACKLIGHT action=unavailable reason=unsupported_panel (use MOD+O for display power)", "unsupported_panel", true},
		{"[cleanup] WARN: SCRCPY_EZ_DISPLAY_BACKLIGHT action=unavailable reason=brightness_rejected (use MOD+O for display power)", "brightness_rejected", true},
		{"[cleanup] INFO: SCRCPY_EZ_DISPLAY_BACKLIGHT action=skip_auto reason=keyguard_locked", "keyguard_locked", true},
		{"[server] WARN: Main display backlight toggle requires the cleanup process", "cleanup_unavailable", true},
		{"[cleanup] INFO: SCRCPY_EZ_DISPLAY_BACKLIGHT action=off trigger=first_frame temporary_brightness=true", "", false},
		{"[cleanup] INFO: SCRCPY_EZ_DISPLAY_BACKLIGHT action=restore", "", false},
		{"[cleanup] INFO: SCRCPY_EZ_DISPLAY_BACKLIGHT action=unavailable reason=lock_busy", "", false},
	}
	for _, tc := range cases {
		reason, ok := parseBacklightNoticeReason(tc.line)
		if ok != tc.wantOK || reason != tc.wantReason {
			t.Fatalf("line=%q: got (%q, %v), want (%q, %v)", tc.line, reason, ok, tc.wantReason, tc.wantOK)
		}
	}
}

func TestBlackoutNoticeUpgradesFromKeyguardLocked(t *testing.T) {
	a := &App{sessions: map[string]*sessionState{}}
	st := &sessionState{cast: CastState{Active: true}}
	a.sessions["HUAWEI"] = st

	a.applyEventLocked(st, bridge.Event{Text: "[cleanup] [server] INFO: SCRCPY_EZ_DISPLAY_BACKLIGHT action=skip_auto reason=keyguard_locked"})
	if st.blackoutNoticeID != 1 || st.blackoutNoticeReason != "keyguard_locked" {
		t.Fatalf("after keyguard_locked: got (%d, %q), want (1, keyguard_locked)", st.blackoutNoticeID, st.blackoutNoticeReason)
	}
	// 重复锁屏跳过不重复弹窗
	a.applyEventLocked(st, bridge.Event{Text: "[cleanup] [server] INFO: SCRCPY_EZ_DISPLAY_BACKLIGHT action=skip_auto reason=keyguard_locked"})
	if st.blackoutNoticeID != 1 {
		t.Fatalf("duplicate keyguard_locked must not increment notice ID: got %d", st.blackoutNoticeID)
	}
	// 解锁后尝试 Ctrl+H 暴露出面板/系统不支持时，应升级为新的不可用提示
	a.applyEventLocked(st, bridge.Event{Text: "[cleanup] [server] WARN: SCRCPY_EZ_DISPLAY_BACKLIGHT action=unavailable reason=unsupported_panel (use MOD+O for display power)"})
	if st.blackoutNoticeID != 2 || st.blackoutNoticeReason != "unsupported_panel" {
		t.Fatalf("after unsupported_panel upgrade: got (%d, %q), want (2, unsupported_panel)", st.blackoutNoticeID, st.blackoutNoticeReason)
	}
	// 再次收到非手动的不可用不重复弹窗
	a.applyEventLocked(st, bridge.Event{Text: "[cleanup] [server] WARN: SCRCPY_EZ_DISPLAY_BACKLIGHT action=unavailable trigger=first_frame reason=brightness_rejected"})
	if st.blackoutNoticeID != 2 || st.blackoutNoticeReason != "unsupported_panel" {
		t.Fatalf("subsequent auto unavailable must not re-trigger: got (%d, %q)", st.blackoutNoticeID, st.blackoutNoticeReason)
	}
	// 但用户每次手动按 Ctrl+H（trigger=manual）失败时都必须重新触发提示
	a.applyEventLocked(st, bridge.Event{Text: "[cleanup] [server] WARN: SCRCPY_EZ_DISPLAY_BACKLIGHT action=unavailable trigger=manual reason=unsupported_panel (use MOD+O for display power)"})
	if st.blackoutNoticeID != 3 || st.blackoutNoticeReason != "unsupported_panel" {
		t.Fatalf("manual Ctrl+H failure must re-trigger notice: got (%d, %q), want (3, unsupported_panel)", st.blackoutNoticeID, st.blackoutNoticeReason)
	}
	a.applyEventLocked(st, bridge.Event{Text: "[cleanup] [server] WARN: SCRCPY_EZ_DISPLAY_BACKLIGHT action=unavailable trigger=manual reason=display_asleep"})
	if st.blackoutNoticeID != 4 || st.blackoutNoticeReason != "display_asleep" {
		t.Fatalf("subsequent manual Ctrl+H failure must re-trigger notice again: got (%d, %q), want (4, display_asleep)", st.blackoutNoticeID, st.blackoutNoticeReason)
	}
}
