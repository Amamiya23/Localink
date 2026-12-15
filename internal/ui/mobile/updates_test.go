package mobile

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// A newer release needs a matching APK, and the download guide stays out of the dialog.
func TestAndroidRelease(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/missing":
			fmt.Fprint(w, `{"tag_name":"v0.10.0","assets":[{"name":"localink-0.10.0-android-arm64.apk.sha256"}]}`)
		case "/offline":
			w.WriteHeader(503)
		case "/empty":
			w.WriteHeader(404)
		default:
			fmt.Fprint(w, `{"tag_name":"v0.10.0","published_at":"2026-12-16T08:30:00Z","body":"- **更快的传输**\r\n\r\n### 下载指南\n- 下载链接","assets":[{"name":"localink-0.10.0-android-arm64.apk"}]}`)
		}
	}))
	defer server.Close()
	r, err := fetchAndroidRelease(t.Context(), server.URL, "0.9.0")
	if err != nil || r == nil || r.published.Format(time.DateOnly) != "2026-12-16" || r.notes != "• 更快的传输" || r.url != "https://github.com/Amamiya23/Localink/releases/download/v0.10.0/localink-0.10.0-android-arm64.apk" {
		t.Fatalf("unexpected release %+v, %v", r, err)
	}
	for _, tc := range []struct {
		path, version string
		fail          bool
	}{{"", "0.10.0", false}, {"", "1.0.0", false}, {"/missing", "0.9.0", true}, {"/offline", "0.9.0", true}, {"/empty", "0.9.0", false}} {
		if r, err := fetchAndroidRelease(t.Context(), server.URL+tc.path, tc.version); r != nil || (err != nil) != tc.fail {
			t.Fatalf("%+v: %+v %v", tc, r, err)
		}
	}
}

// Long notes previously scrolled the download action off the bottom of a small phone.
func TestAndroidUpdateScroll(t *testing.T) {
	a := mobileTestApp(t, t.TempDir())
	var opened bool
	a.updates = &androidUpdates{open: func(string) error { opened = true; return nil }}
	r := &androidRelease{version: "0.10.0", published: time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC), notes: "• 支持在手机上检查更新\n" + strings.Repeat("• 优化大文件传输，改善连接稳定性\n• 改进图片预览体验\n", 12)}
	v := ui.NewTester(a.view, 360, 500)
	a.showAndroidRelease(r)
	v.Advance(time.Second)
	date, button := visible(t, v, "2026-12-16"), visible(t, v, "下载 APK")
	if date.Y < 0 || button.Y+button.H > 500 {
		t.Fatal("update actions outside screen")
	}
	before := bytes.Clone(v.Image().Pix)
	if dir := os.Getenv("NM_FRAMES"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "android-update.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, v.Image()); err != nil {
			t.Fatal(err)
		}
	}
	v.Scroll(ui.Point{X: 180, Y: 250}, 0, 900)
	v.Advance(time.Second)
	if bytes.Equal(before, v.Image().Pix) || date != visible(t, v, "2026-12-16") || button != visible(t, v, "下载 APK") {
		t.Fatal("notes should scroll independently of the header and actions")
	}
	click(t, v, "下载 APK")
	if !opened {
		t.Fatal("download unavailable after scroll")
	}
}

// Automatic checks respect the setting and only a confirmed tap opens the APK.
func TestAndroidUpdateActions(t *testing.T) {
	a := mobileTestApp(t, t.TempDir())
	calls := 0
	opened := ""
	a.updates = &androidUpdates{current: "0.1.0", check: func(context.Context, string) (*androidRelease, error) {
		calls++
		if calls == 1 {
			return nil, nil
		}
		return &androidRelease{version: "0.2.0", notes: "• 改善连接", url: "https://example.org/update.apk"}, nil
	}, open: func(url string) error { opened = url; return nil }}
	a.page = settingsScreen
	a.refreshSettings()
	a.checkAndroidUpdate(false)
	if calls != 1 {
		t.Fatal("duplicate automatic checks")
	}
	v := ui.NewTester(a.view, 390, 844)
	v.Scroll(ui.Point{X: 195, Y: 400}, 0, 1300)
	v.Advance(time.Second)
	click(t, v, "切换自动检查更新")
	a.updates.last = time.Time{}
	a.checkAndroidUpdate(false)
	if calls != 1 || setting[bool](a, androidAutoKey) {
		t.Fatal("automatic check after opt-out")
	}
	click(t, v, "检查更新")
	v.Advance(300 * time.Millisecond)
	if calls != 2 || opened != "" || a.modal == nil {
		t.Fatal("expected confirmation before download")
	}
	click(t, v, "下载 APK")
	if opened != "https://example.org/update.apk" || a.modal != nil {
		t.Fatal("confirmed APK did not open")
	}
}
