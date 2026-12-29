//go:build windows

package app

import (
	"runtime"
	"testing"
	"time"

	"github.com/MasoFod/ntfy-tray/internal/core"
)

func TestWheelDeltaToSteps(t *testing.T) {
	delta := int16(-120)
	neg120 := uintptr(uint32(uint16(delta))) << 16
	cases := []struct {
		wParam uintptr
		want   int
	}{
		{0, 0},
		{uintptr(120 << 16), -1},
		{neg120, 1},
		{uintptr(240 << 16), -1},
	}
	for _, c := range cases {
		if got := wheelDeltaToSteps(c.wParam); got != c.want {
			t.Errorf("wheelDeltaToSteps(%#x) = %d, want %d", c.wParam, got, c.want)
		}
	}
}

func TestPackPointSignedCoordinates(t *testing.T) {
	p := winPoint{X: -1920, Y: 640}
	v := packPoint(p)
	switch runtime.GOARCH {
	case "386", "arm":
		if uint16(v&0xFFFF) != uint16(p.X) || uint16((v>>16)&0xFFFF) != uint16(p.Y) {
			t.Fatalf("packPoint 32-bit mismatch: %#x", v)
		}
	default:
		if int32(uint32(v&0xFFFFFFFF)) != -1920 || int32(uint32((v>>32)&0xFFFFFFFF)) != 640 {
			t.Fatalf("packPoint 64-bit mismatch: %#x", v)
		}
	}
}

func TestSelectStateLazyInit(t *testing.T) {
	a := &guiApp{}
	st := a.selectStateOf(1234)
	if st == nil || st.cur != -1 || st.active != -1 || st.hoverItem != -1 || st.open {
		t.Fatalf("unexpected initial select state: %+v", st)
	}
	if again := a.selectStateOf(1234); again != st {
		t.Fatal("selectStateOf returned different pointer for same hwnd")
	}
}

func TestMessageTimePrefersPublishTime(t *testing.T) {
	now := time.Now().Local()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	// 固定取当天中午 12:00，避免在午夜前后执行测试时 now-2h 落到前一天导致断言不稳定。
	publish := dayStart.Add(12 * time.Hour)
	m := core.Message{Time: publish.Unix(), Received: now}
	if got := messageTime(m); !got.Equal(publish) && got.Unix() != publish.Unix() {
		t.Fatalf("messageTime used Received instead of publish time: got %v want unix %d", got, publish.Unix())
	}
	if lbl := historyTimeLabel(time.Unix(m.Time, 0)); lbl != publish.Format("15:04") {
		t.Fatalf("today label = %q, want %q", lbl, publish.Format("15:04"))
	}

	yesterday := dayStart.AddDate(0, 0, -1).Add(12 * time.Hour)
	oldMsg := core.Message{Time: yesterday.Unix(), Received: now}
	if lbl := historyTimeLabel(messageTime(oldMsg)); lbl != yesterday.Format("01-02") {
		t.Fatalf("non-today label = %q, want %q", lbl, yesterday.Format("01-02"))
	}
}
