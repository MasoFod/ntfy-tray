//go:build windows

package app

import (
	"os"
	"runtime"
	"testing"
)

// TestWinRTToastCOMIntegration 默认跳过；设置 NTFY_LIVE_TEST=1 后运行，
// 会在真实系统上调用 WinRT Toast COM 接口连续弹出两次通知。
func TestWinRTToastCOMIntegration(t *testing.T) {
	if os.Getenv("NTFY_LIVE_TEST") != "1" {
		t.Skip("set NTFY_LIVE_TEST=1 to run live toast test")
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hr, _, _ := pRoInitialize.Call(roInitMultithreaded)
	if !hrOK(hr) {
		t.Fatalf("RoInitialize failed: 0x%08X", uint32(hr))
	}
	defer pRoUninitialize.Call()

	s := &winRTToastState{}
	defer s.close()

	if err := s.show(toastJob{
		title:    "ntfy-tray 集成测试 (1/2)",
		body:     "第一条测试通知：验证 WinRT Toast COM 首次调用。",
		attr:     "http://192.168.1.10:8080 · alerts",
		priority: 3,
	}); err != nil {
		t.Fatalf("first toast failed: %v", err)
	}

	// 第二次调用复用已缓存的 manager / factory / notifier 接口指针。
	if err := s.show(toastJob{
		title:    "ntfy-tray 集成测试 (2/2)",
		body:     "第二条测试通知：<特殊字符 & 换行>\n第二行内容，验证缓存复用与 XML 转义。",
		attr:     "https://ntfy.sh · team/ops",
		priority: 4,
	}); err != nil {
		t.Fatalf("second toast (cached reuse) failed: %v", err)
	}
}

func TestCreateAppIconIntegration(t *testing.T) {
	if os.Getenv("NTFY_LIVE_TEST") != "1" {
		t.Skip("set NTFY_LIVE_TEST=1 to run icon test")
	}
	h := createAppIcon()
	if h == 0 {
		t.Fatal("createAppIcon returned NULL HICON")
	}
	pDestroyIcon.Call(h)
}
