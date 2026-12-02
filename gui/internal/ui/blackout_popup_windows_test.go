//go:build windows

package ui

import (
	"strings"
	"testing"
)

func TestBlackoutPopupCopyAndSingleLineLayout(t *testing.T) {
	lines := blackoutNoticeLines("unsupported_panel")
	if len(lines) != 2 ||
		lines[0] != "当前设备的系统或面板不支持「背光归零」黑屏路径" ||
		lines[1] != "可在设置改用直接「关闭屏幕」" {
		t.Fatalf("unexpected default notice lines: %#v", lines)
	}
	if strings.HasSuffix(blackoutWarningLine, "。") {
		t.Fatalf("warning line must not end with period: %q", blackoutWarningLine)
	}
	if strings.Contains(blackoutWarningLine, "关闭显示") || !strings.Contains(blackoutWarningLine, "关闭屏幕") {
		t.Fatalf("warning line must use 关闭屏幕 wording: %q", blackoutWarningLine)
	}
	for _, dpi := range []int32{96, 120, 144} {
		st := &blackoutPopupState{
			dpi:          dpi,
			messageLines: lines,
			warningLine:  blackoutWarningLine,
			showSwitch:   true,
		}
		st.computeLayout(1920)
		textW := measureTextWidth(st.warningLine, -scaleDPI(12, dpi), false)
		pillW := st.warningRect.Right - st.warningRect.Left
		if pillW < textW+scaleDPI(16, dpi) {
			t.Fatalf("dpi=%d warning pill too narrow for single line: pillW=%d textW=%d", dpi, pillW, textW)
		}
		if st.okRect.Right >= st.switchRect.Left {
			t.Fatalf("dpi=%d buttons overlap: ok=%+v switch=%+v", dpi, st.okRect, st.switchRect)
		}
	}

	lockLines := blackoutNoticeLines("keyguard_locked")
	for _, line := range lockLines {
		if strings.Contains(line, "关闭屏幕") || strings.Contains(line, "关闭显示") {
			t.Fatalf("lock-screen notice must not suggest display power switch: %#v", lockLines)
		}
	}
	lockState := &blackoutPopupState{
		dpi:          96,
		messageLines: lockLines,
		warningLine:  "",
		showSwitch:   false,
	}
	lockState.computeLayout(1920)
	if lockState.warningRect != (bpRect{}) || lockState.switchRect != (bpRect{}) {
		t.Fatalf("lock-screen popup must omit warning and switch rects: warn=%+v switch=%+v", lockState.warningRect, lockState.switchRect)
	}
}
