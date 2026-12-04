package mobile

import (
	"context"
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"localink/internal/core/engine"
	"localink/internal/core/identity"
	"localink/internal/core/mobilebridge"
	"localink/internal/core/pairing"
	"localink/internal/core/storage"
)

func mobileTestApp(t *testing.T) *App {
	t.Helper()
	socket, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := socket.Addr().(*net.TCPAddr).Port
	_ = socket.Close()
	e := engine.New(engine.Options{UserDataDir: t.TempDir(), IdentityStore: &identity.MemorySecretStore{},
		ListenAddress: "127.0.0.1", CandidateIPs: []netip.Addr{netip.MustParseAddr("127.0.0.1")},
		DeviceType: "mobile", PreferredPort: port, DisableDiscovery: true})
	if err := e.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	a := New(e)
	a.dispatch = func(fn func()) { fn() }
	a.run = func(fn func()) { fn() }
	a.settings, _ = e.Settings()
	t.Cleanup(func() { a.Close(); _ = e.Close() })
	return a
}

func click(t *testing.T, v *ui.Tester, name string) {
	t.Helper()
	if err := v.Click(name); err != nil {
		t.Fatalf("click %q: %v (visible %v)", name, err, v.Texts())
	}
}

func visible(t *testing.T, v *ui.Tester, name string) ui.Rect {
	t.Helper()
	if r, ok := v.Find(name); ok {
		return r
	}
	t.Fatalf("missing element %q (visible %v)", name, v.Texts())
	return ui.Rect{}
}

func TestMobileNavigationSheetsAndIdle(t *testing.T) {
	a := mobileTestApp(t)
	frames := 0
	v := ui.NewTester(func(c *ui.Context) { frames++; a.view(c) }, 390, 844)
	visible(t, v, "底部分体 Dock")
	click(t, v, "添加第一台设备")
	visible(t, v, "扫码框")
	if _, ok := v.Find("快速发送"); ok {
		t.Fatal("Dock was drawn on Add Device")
	}
	click(t, v, "我的二维码")
	visible(t, v, "本机配对二维码")
	if a.qr == nil || len(a.session.Code) != 4 {
		t.Fatal("missing real QR or four-digit code")
	}
	click(t, v, "返回")
	click(t, v, "返回")
	click(t, v, "全部")
	visible(t, v, "全部内容")
	click(t, v, "设置")
	visible(t, v, "存储空间面板")
	click(t, v, "快速发送")
	v.Advance(250 * time.Millisecond)
	visible(t, v, "发送面板")
	visible(t, v, "选择文件")
	if !a.modalBlur {
		t.Fatal("Quick Send did not blur the page")
	}
	v.ClickAt(12, 100)
	if a.quick {
		t.Fatal("clicking the scrim did not close the sheet")
	}
	v.Advance(250 * time.Millisecond)
	click(t, v, "快速发送")
	v.Advance(250 * time.Millisecond)
	grabber := visible(t, v, "下拉关闭")
	x, y := grabber.X+grabber.W/2, grabber.Y+grabber.H/2
	v.TouchDown(1, x, y)
	v.TouchMove(1, x, y+60)
	v.TouchMove(1, x, y+100)
	v.TouchUp(1, x, y+100)
	if a.quick {
		t.Fatal("swiping down did not close Quick Send")
	}
	v.Advance(time.Second)
	before := frames
	v.Advance(2 * time.Second)
	if frames != before || v.FramePending() {
		t.Fatalf("idle mobile view rebuilt %d frames", frames-before)
	}
}

func TestMobileChatPullAndIncomingPairOverlay(t *testing.T) {
	a := New(nil)
	t.Cleanup(a.Close)
	a.conversations = []storage.ConversationSummary{{
		Conversation:    storage.Conversation{ConvID: "peer_work", PeerDeviceID: "work"},
		PeerDisplayName: "Work-PC", PeerDeviceType: "desktop",
	}}
	a.online = map[string]bool{"work": true}
	v := ui.NewTester(a.view, 360, 740)
	click(t, v, "Work-PC")
	if a.page != chatScreen {
		t.Fatal("device row did not open chat")
	}
	a.feed = []feedCard{{Message: storage.Message{MsgID: "large", MsgType: storage.MessageFile, ConvID: "peer_work", OriginDeviceID: "work"},
		files: []storage.Attachment{{AttID: "video", FileName: "demo.mov", FileSize: 620 << 20,
			Local: storage.AttachmentLocal{State: storage.RemoteOnly, Tier: storage.TierNone}}}}}
	v.Frame()
	pull := visible(t, v, "拉取文件（620.0 MiB）")
	if pull.W < 245 {
		t.Fatalf("Lazy Pull CTA did not fill the card: %+v", pull)
	}
	if _, ok := v.Find("快速发送"); ok {
		t.Fatal("Dock was drawn on Device Chat")
	}
	a.pairPending = &pairing.IncomingRequest{RequestID: "test", DisplayName: "Mac", DeviceType: "desktop",
		SASCode: "4829", ExpiresAt: time.Now().Add(time.Minute)}
	v.Frame()
	v.Advance(250 * time.Millisecond)
	visible(t, v, "收到配对请求")
	visible(t, v, "确认配对")
	if !v.HasText("4829") || !a.modalBlur {
		t.Fatal("missing SAS or page blur")
	}
}

func TestMobileStorageSegmentsAndThreshold(t *testing.T) {
	a := mobileTestApp(t)
	a.stats = engine.StorageStats{DownloadedBytes: 120 << 20, ThumbnailBytes: 30 << 20, StagingBytes: 50 << 20}
	a.navigate(settingsScreen)
	v := ui.NewTester(a.view, 390, 844)
	bar := visible(t, v, "已下载文件、缩略图、临时暂存占比")
	if bar.W < 200 {
		t.Fatalf("storage bar clipped: %+v", bar)
	}
	v.Frame()
	image := v.Image()
	y := int(bar.Y + bar.H/2)
	colors := map[any]bool{}
	for _, ratio := range []float32{.2, .67, .90} {
		colors[image.RGBAAt(int(bar.X+bar.W*ratio), y)] = true
	}
	if len(colors) != 3 {
		t.Fatal("storage bar did not paint three distinct segments")
	}
	click(t, v, "更改按需拉取阈值")
	if err := v.ChooseMenuItem("始终自动"); err != nil {
		t.Fatal(err)
	}
	if got := setting[int64](a, "mobile.lazy_pull_threshold_mb"); got != 0 {
		t.Fatalf("threshold setting %d, want 0", got)
	}
	click(t, v, "更改按需拉取阈值")
	if err := v.ChooseMenuItem("> 50 MB"); err != nil {
		t.Fatal(err)
	}
	if got := setting[int64](a, "mobile.lazy_pull_threshold_mb"); got != 50 {
		t.Fatalf("threshold setting %d, want 50", got)
	}
	if !strings.Contains(strings.Join(v.Texts(), "\n"), "系统相册 0 MB") {
		t.Fatal("missing system album usage label")
	}
}

type androidFileViewer struct {
	mobilebridge.Unavailable
	calls [][3]string
}

func (v *androidFileViewer) OpenFile(_ context.Context, path, mime string) error {
	v.calls = append(v.calls, [3]string{"content", path, mime})
	return nil
}

func (v *androidFileViewer) OpenLocalFile(_ context.Context, path, mime string) error {
	v.calls = append(v.calls, [3]string{"local", path, mime})
	return nil
}

func TestAndroidOpenFileDispatch(t *testing.T) {
	a := New(nil)
	t.Cleanup(a.Close)
	a.run = func(fn func()) { fn() }
	viewer := &androidFileViewer{}
	a.bridge = viewer
	download := filepath.Join(t.TempDir(), "downloads", "report.pdf")
	for _, locator := range []string{"content://media/external/file/15", download} {
		a.openFile(storage.Attachment{MIMEType: "application/pdf", Local: storage.AttachmentLocal{Locator: locator}})
	}
	want := [][3]string{{"content", "content://media/external/file/15", "application/pdf"}, {"local", download, "application/pdf"}}
	if !slices.Equal(viewer.calls, want) {
		t.Fatalf("native open calls = %v, want %v", viewer.calls, want)
	}
}
