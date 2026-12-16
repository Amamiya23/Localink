package desktop

import (
	"context"
	"errors"
	"github.com/egoist/mygo/ui"
	"image/png"
	blob "localink/internal/core/transfer"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Checking never installs until the user clicks, and restarting waits for transfers.
func TestSidebarUpdate(t *testing.T) {
	a := testApp(t, testEngine(t, "更新"))
	u := &a.update
	u.enabled = true
	attempts, restarts := 0, 0
	u.relaunch = func() { restarts++ }
	u.check = func(context.Context) (*updateRelease, error) {
		return &updateRelease{
			Version: "0.2.0", Date: time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC), Notes: "- 支持在侧边栏查看更新说明\n- 优化图片预览和文件传输体验",
			Install: func(ctx context.Context, progress func(int64, int64)) error {
				attempts++
				progress(3, 4)
				if u.state != updateDownloading || u.progress != 0.75 {
					t.Fatal("missing download progress")
				}
				progress(4, 4)
				if u.state != updateInstalling {
					t.Fatal("missing install phase")
				}
				if attempts == 1 {
					return errors.New("offline")
				}
				return nil
			}}, nil
	}
	v := ui.NewTester(a.view, 800, 580)
	a.checkForUpdates(false)
	v.Frame()
	if u.state != updateAvailable || attempts != 0 {
		t.Fatal("automatic check should only offer an update")
	}
	if err := v.Hover("更新"); err != nil {
		t.Fatal(err)
	}
	v.Advance(updateHoverDelay + 250*time.Millisecond)
	mustVisible(t, v, "更新说明内容")
	if dir := os.Getenv("NM_FRAMES"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "localink-update.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, v.Image()); err != nil {
			t.Fatal(err)
		}
	}
	click(t, v, "更新")
	if attempts != 1 || u.state != updateFailed {
		t.Fatal("failed install should allow retry")
	}
	click(t, v, "重试")
	if attempts != 2 || u.state != updateReady || restarts != 0 {
		t.Fatal("expected explicit restart")
	}
	a.active["file"] = ui.NewSignal(blob.ActiveTransfer{})
	click(t, v, "重启")
	if restarts != 0 {
		t.Fatal("interrupted a transfer")
	}
	delete(a.active, "file")
	click(t, v, "重启")
	if restarts != 1 {
		t.Fatal("restart was not requested")
	}
}

// Opting out stops background checks while leaving the manual action available.
func TestManualUpdateCheck(t *testing.T) {
	a := testApp(t, testEngine(t, "手动检查"))
	a.update.enabled = true
	calls := 0
	a.update.check = func(context.Context) (*updateRelease, error) { calls++; return nil, nil }
	v := ui.NewTester(a.view, 960, 700)
	click(t, v, "设置")
	v.Scroll(ui.Point{X: 600, Y: 470}, 0, 900)
	v.Advance(time.Second)
	click(t, v, "切换自动检查更新")
	a.checkForUpdates(false)
	if calls != 0 || setting[bool](a.settings, autoUpdateKey) {
		t.Fatal("opt-out not applied")
	}
	click(t, v, "检查更新")
	if calls != 1 || a.update.checking || a.update.state != updateIdle {
		t.Fatal("manual check failed")
	}
}
