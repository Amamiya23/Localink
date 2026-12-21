package mobile

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/HugoSmits86/nativewebp"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/engine"
	"localink/internal/core/identity"
	"localink/internal/core/mobilebridge"
	"localink/internal/core/pairing"
	"localink/internal/core/storage"
	blob "localink/internal/core/transfer"
)

func mobileTestApp(t *testing.T, dataDir string) *App {
	t.Helper()
	socket, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := socket.Addr().(*net.TCPAddr).Port
	_ = socket.Close()
	e := engine.New(engine.Options{UserDataDir: dataDir, IdentityStore: &identity.MemorySecretStore{},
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

// The dock used to reserve a strip below the viewport instead of floating over rows.
func TestMobileFloatingDock(t *testing.T) {
	a := New(nil)
	t.Cleanup(a.Close)
	for _, name := range []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J"} {
		a.conversations = append(a.conversations, storage.ConversationSummary{
			Conversation: storage.Conversation{PeerDeviceID: name}, PeerDisplayName: name,
		})
	}
	v := ui.NewTester(a.view, 360, 640)
	dock := visible(t, v, "底部分体 Dock")
	row := visible(t, v, "H")
	if row.Y >= dock.Y+dock.H || row.Y+row.H <= dock.Y {
		t.Fatalf("row %v did not extend behind dock %v", row, dock)
	}
	a.pageScroll.ScrollTo(0, 1000)
	v.Advance(time.Second)
	last := visible(t, v, "J")
	if last.Y+last.H > dock.Y || visible(t, v, "底部分体 Dock") != dock {
		t.Fatalf("last row %v did not clear dock %v", last, dock)
	}
	click(t, v, "全部")
	if a.page != allScreen {
		t.Fatal("tap passed through dock to a device")
	}
}

func TestMobileNavigationSheetsAndIdle(t *testing.T) {
	a := mobileTestApp(t, t.TempDir())
	v := ui.NewTesterWith(a.view, 390, 844, ui.TesterOptions{Now: time.Now()})
	visible(t, v, "底部分体 Dock")
	// The first frame used to show pairing before the device query finished.
	if v.HasText("添加第一台设备") || v.HasText("在另一台设备上也打开 Localink") {
		t.Fatal("pairing shown before device load")
	}
	a.refreshDevices()
	v.Frame()
	click(t, v, "添加第一台设备")
	visible(t, v, "扫码框")
	if _, ok := v.Find("快速发送"); ok {
		t.Fatal("Dock was drawn on Add Device")
	}
	click(t, v, "找不到设备？")
	click(t, v, "手动输入 IP")
	v.Advance(250 * time.Millisecond)
	visible(t, v, "对方 IP 和端口")
	visible(t, v, "对方配对码")
	click(t, v, "收起")
	if a.showManual {
		t.Fatal("manual target still active after closing code input")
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
	v.ClickAt(ui.Point{X: 12, Y: 100})
	if a.quick {
		t.Fatal("clicking the scrim did not close the sheet")
	}
	v.Advance(250 * time.Millisecond)
	click(t, v, "快速发送")
	v.Advance(250 * time.Millisecond)
	grabber := visible(t, v, "下拉关闭")
	x, y := grabber.X+grabber.W/2, grabber.Y+grabber.H/2
	v.Touch(1, ui.TouchBegan, ui.Point{X: x, Y: y})
	v.Touch(1, ui.TouchMoved, ui.Point{X: x, Y: y + 60})
	v.Touch(1, ui.TouchMoved, ui.Point{X: x, Y: y + 100})
	v.Touch(1, ui.TouchEnded, ui.Point{X: x, Y: y + 100})
	if a.quick {
		t.Fatal("swiping down did not close Quick Send")
	}
	v.Advance(time.Second)
	before := v.Stats()
	v.Advance(2 * time.Second)
	if after := v.Stats(); after.Made != before.Made || after.Frames > before.Frames+1 {
		t.Fatalf("idle mobile view built %d nodes in %d frames", after.Made-before.Made, after.Frames-before.Frames)
	}
}

func TestMobileChatReadingPosition(t *testing.T) {
	a := New(nil)
	t.Cleanup(a.Close)
	a.page, a.peer = chatScreen, "work"
	add := func() {
		id := strconv.Itoa(len(a.feed))
		a.feed = append(a.feed, feedCard{Message: storage.Message{MsgID: id, MsgType: storage.MessageText, TextContent: id, OriginDeviceID: "work"}})
	}
	for range 40 {
		add()
	}
	v := ui.NewTester(a.view, 360, 740)
	add()
	a.invalidate()
	v.Frame()
	v.Advance(350 * time.Millisecond)
	if !a.list.AtEnd() {
		t.Fatal("new message not visible at the end of chat")
	}
	// Automatic following must stop when the reader scrolls back.
	v.Scroll(ui.Point{X: 180, Y: 340}, 0, -350)
	v.Advance(250 * time.Millisecond)
	first, _ := a.list.Visible()
	add()
	a.invalidate()
	v.Frame()
	v.Advance(350 * time.Millisecond)
	if now, _ := a.list.Visible(); now != first || a.list.AtEnd() {
		t.Fatalf("incoming message moved the reader from %d to %d", first, now)
	}
	// Toggling an empty search used to remount the chat at the latest message.
	list := a.list
	click(t, v, "搜索此会话")
	click(t, v, "关闭搜索")
	if now, _ := a.list.Visible(); a.list != list || now != first {
		t.Fatalf("empty search moved the reader from %d to %d", first, now)
	}
}

func TestMobileTimelineUpdates(t *testing.T) {
	a := New(nil)
	t.Cleanup(a.Close)
	a.page, a.peer, a.feedMore = chatScreen, "work", true
	a.feed = []feedCard{{Message: storage.Message{MsgID: "file", MsgType: storage.MessageFile, OriginDeviceID: "work"},
		files: []storage.Attachment{{AttID: "video", FileName: "demo.mov", Local: storage.AttachmentLocal{State: storage.RemoteOnly}}}}}
	tr := blob.ActiveTransfer{AttID: "video", BytesDone: 1, TotalBytes: 4, SpeedBPS: 1024}
	a.active.Sync([]blob.ActiveTransfer{tr})
	v := ui.NewTester(a.view, 360, 740)
	list := a.list
	visible(t, v, "25% · 1.0 KiB/s")
	tr.BytesDone = 3
	a.active.Sync([]blob.ActiveTransfer{tr})
	v.Frame()
	visible(t, v, "75% · 1.0 KiB/s")
	// Finishing pagination used to replace the list holding the reading position.
	click(t, v, "加载更早的内容")
	a.feedMore = false
	a.feed = append([]feedCard{{Message: storage.Message{MsgID: "older", MsgType: storage.MessageText, TextContent: "较早消息"}}}, a.feed...)
	a.invalidate()
	v.Frame()
	v.Advance(200 * time.Millisecond)
	visible(t, v, "较早消息")
	if list != a.list || v.HasText("加载更早的内容") {
		t.Fatal("pagination replaced the list or kept the load action")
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
	a.invalidate()
	v.Frame()
	pull := visible(t, v, "下载（620.0 MiB）")
	if pull.W < 245 {
		t.Fatalf("Lazy Pull CTA did not fill the card: %+v", pull)
	}
	// A failed transfer used to advertise a retry on a non-interactive label.
	a.failed = map[string]bool{"video": true}
	a.invalidate()
	v.Frame()
	visible(t, v, "重新下载（620.0 MiB）")
	if _, ok := v.Find("快速发送"); ok {
		t.Fatal("Dock was drawn on Device Chat")
	}
	a.pairPending = &pairing.IncomingRequest{RequestID: "test", DisplayName: "Mac", DeviceType: "desktop",
		SASCode: "4829", ExpiresAt: time.Now().Add(time.Minute)}
	a.invalidate()
	v.Frame()
	v.Advance(250 * time.Millisecond)
	visible(t, v, "收到配对请求")
	visible(t, v, "确认配对")
	if !v.HasText("4829") || !a.modalBlur {
		t.Fatal("missing SAS or page blur")
	}
}

// Android Back used to leave both pairing pages stuck on screen.
func TestMobilePairingBack(t *testing.T) {
	a := mobileTestApp(t, t.TempDir())
	a.navigate(allScreen)
	a.openAdd()
	v := ui.NewTester(a.view, 390, 844)
	click(t, v, "找不到设备？")
	v.Advance(time.Second)
	v.Key(0, ui.KeyEscape)
	v.Advance(time.Second)
	if a.modal != nil || a.page != addScreen {
		t.Fatal("closing discovery navigated away or left the modal open")
	}
	click(t, v, "我的二维码")
	uri := a.session.QRURI
	v.Key(0, ui.KeyBack)
	if a.page != addScreen || uri == "" || a.session.QRURI != uri || a.qr == nil {
		t.Fatal("back from QR did not preserve the pairing session")
	}
	v.Key(0, ui.KeyBack)
	if a.page != allScreen || a.session.QRURI != "" || a.session.Code != "" || a.qr != nil {
		t.Fatal("back from Add did not return to the original tab and clear pairing")
	}
}

// A finger tap used to paint keyboard focus on the first unselected item.
func TestMobileChoiceTouch(t *testing.T) {
	a := mobileTestApp(t, t.TempDir())
	a.navigate(settingsScreen)
	const key = "mobile.lazy_pull_threshold_mb"
	a.set(key, int64(100))
	v := ui.NewTester(a.view, 390, 740)
	v.Advance(time.Second)
	tap := func(label string) {
		t.Helper()
		r := visible(t, v, label)
		pt := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
		v.FingerDown(pt)
		v.FingerUp(pt)
		v.Advance(time.Second)
	}
	const first = "10 MB 及以下"
	tap("更改自动下载")
	pixel := func(label string) color.RGBA {
		r := visible(t, v, label)
		return v.Image().RGBAAt(int(r.X+8), int(r.Y+r.H/2))
	}
	base := pixel("20 MB 及以下")
	if got := pixel(first); got != base || base.A == 0 {
		t.Fatalf("first row background %v, want %v", got, base)
	}
	v.Key(0, ui.KeyDown)
	v.Advance(time.Second)
	if pixel(first) == base {
		t.Fatal("keyboard navigation did not reveal focus")
	}
	v.Key(0, ui.KeyBack)
	v.Advance(time.Second)
	if _, ok := v.Find(first); ok || setting[int64](a, key) != 100 {
		t.Fatal("back did not dismiss menu without selecting")
	}
	v.Resize(390, 540)
	v.Advance(time.Second)
	anchor := visible(t, v, "更改自动下载")
	tap("更改自动下载")
	if top := visible(t, v, first); top.Y < 0 || top.Y+top.H > anchor.Y {
		t.Fatalf("menu did not flip above the lower anchor: first=%+v anchor=%+v", top, anchor)
	}
	tap("50 MB 及以下")
	if _, ok := v.Find(first); ok || setting[int64](a, key) != 50 {
		t.Fatal("touch selection did not save and close")
	}
	tap("外观")
	visible(t, v, "深色")
	v.ClickAt(ui.Point{X: 8, Y: 80})
	v.Advance(time.Second)
	if _, ok := v.Find("深色"); ok {
		t.Fatal("outside click did not dismiss appearance menu")
	}
	a.conversations = []storage.ConversationSummary{{
		Conversation: storage.Conversation{PeerDeviceID: "work"}, PeerDisplayName: "Work-PC",
	}}
	a.navigate(allScreen)
	v.Resize(540, 740)
	v.Advance(time.Second)
	tap("来源设备")
	tap("Work-PC")
	if _, ok := v.Find("所有设备"); ok || a.source != "work" {
		t.Fatal("source selection did not filter and close")
	}
}

func TestSystemBackReturnsFromChat(t *testing.T) {
	for _, origin := range []screen{devicesScreen, allScreen} {
		a := New(nil)
		a.page = origin
		a.openChat("work", "")
		v := ui.NewTester(a.view, 390, 844)
		v.Key(0, ui.KeyBack)
		if a.page != origin {
			t.Errorf("chat opened from page %d returned to %d", origin, a.page)
		}
		a.Close()
	}
}

func TestMobileGalleryAndPreviewRespectInsets(t *testing.T) {
	dir := t.TempDir()
	cache, err := storage.OpenThumbCache(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	thumbColor := color.RGBA{R: 32, G: 150, B: 220, A: 255}
	thumb := image.NewRGBA(image.Rect(0, 0, 80, 320))
	draw.Draw(thumb, thumb.Bounds(), image.NewUniform(thumbColor), image.Point{}, draw.Src)
	var encoded bytes.Buffer
	if err := nativewebp.Encode(&encoded, thumb, nil); err != nil {
		t.Fatal(err)
	}
	hash := strings.Repeat("a", 64)
	if err := cache.Put(hash, encoded.Bytes()); err != nil {
		t.Fatal(err)
	}
	original := image.NewRGBA(image.Rect(0, 0, 900, 1200))
	encoded.Reset()
	if err := png.Encode(&encoded, original); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "photo.png")
	if err := os.WriteFile(path, encoded.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	a := mobileTestApp(t, dir)
	a.page, a.peer = chatScreen, "work"
	a.feed = []feedCard{
		{Message: storage.Message{MsgID: "image", MsgType: storage.MessageMediaGroup, OriginDeviceID: "work"},
			files: []storage.Attachment{{AttID: "photo", FileName: "photo.png", ThumbHash: hash,
				Local: storage.AttachmentLocal{State: storage.RemoteOnly}}}},
		{Message: storage.Message{MsgID: "text", MsgType: storage.MessageText, TextContent: "下一条消息", OriginDeviceID: "work"}},
	}
	v := ui.NewTester(a.view, 360, 740)
	v.SetInsets(36, 12, 24, 10)
	tile := visible(t, v, "photo.png")
	next := visible(t, v, "下一条消息")
	if tile.Y+tile.H > next.Y || tile.H <= 0 || tile.H > 240.1 {
		t.Fatalf("image tile and next message overlap or have unexpected heights: %+v, %+v", tile, next)
	}
	screen := v.Image()
	x := int(tile.X + tile.W/2)
	if screen.RGBAAt(x, int(tile.Y+tile.H/2)) != thumbColor ||
		screen.RGBAAt(x, int(tile.Y+tile.H+1)) == thumbColor {
		t.Fatal("thumbnail pixels escaped the measured tile")
	}
	if back := visible(t, v, "返回"); back.Y < 36 || back.Y >= 60 {
		t.Fatalf("chat applied the top inset more than once: %+v", back)
	}
	// The frosted chat bar is one surface across the status bar and header.
	if colorDelta(screen.RGBAAt(2, 2), screen.RGBAAt(2, 50)) > 2 {
		t.Fatal("chat bar surface changed color across the status bar")
	}

	click(t, v, "photo.png")
	v.Advance(250 * time.Millisecond)
	closeButton := visible(t, v, "关闭")
	load := visible(t, v, "下载原图")
	if closeButton.Y < 36 || closeButton.X+closeButton.W > 348 || load.Y+load.H > 716 {
		t.Fatalf("preview actions overlap system insets: %+v, %+v", closeButton, load)
	}
	visible(t, v, "缩略图")
	a.feed[0].files[0].Local = storage.AttachmentLocal{State: storage.Ready, Locator: path}
	a.invalidate()
	v.Frame()
	if v.HasText("缩略图") || a.fullPhoto.Bitmap == nil {
		t.Fatal("preview did not replace the thumbnail with the available original")
	}
	if width, height := ui.ImageSize(a.fullPhoto.Bitmap); width != 900 || height != 1200 {
		t.Fatalf("preview retained thumbnail resolution: %v × %v", width, height)
	}
	v.Key(0, ui.KeyBack)
	if a.preview.Active() {
		t.Fatal("Android Back did not close the preview")
	}
}

// System shares used to lose their readable original as soon as delivery completed.
func TestDeliveredSharePreview(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shared.png")
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 480, 640))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	a := mobileTestApp(t, dir)
	a.page, a.peer = chatScreen, "work"
	a.feed = []feedCard{{Message: storage.Message{MsgID: "share", MsgType: storage.MessageMediaGroup, OriginDeviceID: a.self}, delivered: true,
		files: []storage.Attachment{{AttID: "photo", FileName: "shared.png", Local: storage.AttachmentLocal{State: storage.StagingTemp, Tier: storage.TierStaging, Locator: path}}}}}
	v := ui.NewTester(a.view, 360, 740)
	click(t, v, "shared.png")
	v.Advance(250 * time.Millisecond)
	if !a.preview.Active() || a.fullPhoto.Bitmap == nil {
		t.Fatal("delivered image did not open from staging")
	}
}

func TestMobileChatDoesNotMarkReadEventsAgain(t *testing.T) {
	a := mobileTestApp(t, t.TempDir())
	a.page, a.peer = chatScreen, "work"
	events, unsubscribe := a.engine.Subscribe()
	defer unsubscribe()

	if err := a.engine.MarkConversationRead(t.Context(), "peer_work"); err != nil {
		t.Fatal(err)
	}
	select {
	case read := <-events:
		a.onEvents([]engine.Event{read})
	default:
		t.Fatal("marking a conversation read did not emit an event")
	}
	select {
	case event := <-events:
		t.Fatalf("processing a read event emitted another event: %+v", event)
	default:
	}
}

// Hover used to draw a thumb across the right edges of the inset cards.
func TestMobileSettingsScrollbar(t *testing.T) {
	a := New(nil)
	t.Cleanup(a.Close)
	a.navigate(settingsScreen)
	v := ui.NewTester(a.view, 360, 640)
	v.Advance(time.Second)
	if a.pageScroll.MaxY() <= 0 {
		t.Fatal("expected overflowing settings")
	}
	before := v.Image()
	v.MoveTo(ui.Point{X: 180, Y: 180})
	v.Advance(time.Second)
	after := v.Image()
	for y := 100; y < 400; y++ {
		for x := 332; x < 344; x++ {
			if before.RGBAAt(x, y) != after.RGBAAt(x, y) {
				t.Fatalf("scroll indicator over card at %d,%d", x, y)
			}
		}
	}
}

// A swipe starting on a switch must scroll without toggling or rebuilding the page.
func TestMobileSettingsScroll(t *testing.T) {
	a := New(nil)
	t.Cleanup(a.Close)
	a.navigate(settingsScreen)
	v := ui.NewTester(a.view, 360, 640)
	v.SetScale(3)
	v.Advance(time.Second)
	r := visible(t, v, "切换自动保存到相册")
	p := ui.Point{X: 180, Y: r.Y + r.H/2}
	start := v.Stats()
	v.FingerDown(p)
	for i := 0; i < 8; i++ {
		v.Advance(16 * time.Millisecond)
		p.Y -= 12
		v.FingerMove(p)
	}
	v.FingerUp(p)
	y := a.pageScroll.Y()
	if y <= 0 || !v.FingersMoving() {
		t.Fatalf("drag did not start a fling at %v", y)
	}
	v.Advance(64 * time.Millisecond)
	if a.pageScroll.Y() <= y {
		t.Fatal("fling did not advance")
	}
	v.Advance(3 * time.Second)
	end := v.Stats()
	t.Logf("scroll frames=%d painted=%d arranged=%d", end.Frames-start.Frames, end.Painted-start.Painted, end.Arranged-start.Arranged)
	if end.Made != start.Made || end.Measured != start.Measured || end.Layers != start.Layers {
		t.Fatalf("unexpected work during scroll: %+v -> %+v", start, end)
	}
	// The top scrim's live opacity binds to the scroll signal, at most once a frame.
	if extra := end.Bindings - start.Bindings; extra > end.Frames-start.Frames {
		t.Fatalf("scroll ran %d bindings in %d frames", extra, end.Frames-start.Frames)
	}
	v.Advance(time.Second)
	if v.Stats().Frames != end.Frames || v.FingersMoving() || v.Animating() || v.FrameRequested() || v.Timers() != 0 {
		t.Fatal("settings did not settle")
	}
}

// Saving a setting used to remount the whole tab, cutting the reveal short.
func TestMobileSettingsTransitionAtMinimumWidth(t *testing.T) {
	a := mobileTestApp(t, t.TempDir())
	a.navigate(settingsScreen)
	v := ui.NewTester(a.view, 360, 780)
	for _, label := range []string{"编辑本机名称", "更改自动下载", "切换自动保存到相册", "切换隐身模式"} {
		r := visible(t, v, label)
		if r.X < 16 || r.X+r.W > 344 || r.H < 56 || r.W < 300 {
			t.Fatalf("%q outside mobile settings: %+v", label, r)
		}
	}
	y := func() float32 { return visible(t, v, "排除虚拟网卡").Y }
	before := y()
	click(t, v, "切换隐身模式")
	mid := y()
	v.Advance(time.Second)
	if after := y(); !(before < mid && mid < after) {
		t.Fatalf("reveal jumped: %v -> %v -> %v", before, mid, after)
	}
	click(t, v, "切换允许已配对设备发现我")
	v.Advance(time.Second)
	if !setting[bool](a, "network.stealth_allow_trusted_probe") || v.FrameRequested() || v.Animating() || v.Timers() != 0 {
		t.Fatal("mobile settings did not save and settle")
	}
}

// A data refresh used to interrupt the menu and the switch transition.
func TestMobileTouchSettingsDark(t *testing.T) {
	a := mobileTestApp(t, t.TempDir())
	a.navigate(settingsScreen)
	v := ui.NewTester(a.view, 430, 920)
	v.SetInsets(36, 12, 24, 10)
	v.Advance(time.Second)
	click(t, v, "外观")
	v.Advance(time.Second)
	click(t, v, "深色")
	v.Advance(time.Second)
	if setting[string](a, "ui.theme") != "dark" {
		t.Fatal("theme selection was not saved")
	}
	row := visible(t, v, "更改自动下载")
	v.ClickAt(ui.Point{X: row.X + 12, Y: row.Y + 28})
	a.invalidate()
	v.Advance(time.Second)
	item := visible(t, v, "100 MB 及以下")
	if item.H < 46 || item.X < 10 || item.X+item.W > 418 || item.Y+item.H > 896 {
		t.Fatalf("menu outside safe area: %+v", item)
	}
	click(t, v, "100 MB 及以下")
	v.Advance(time.Second)
	if setting[int64](a, "mobile.lazy_pull_threshold_mb") != 100 || v.FrameRequested() || v.Animating() || v.Timers() != 0 {
		t.Fatal("menu did not save and settle")
	}
	click(t, v, "切换自动保存到相册")
	v.Advance(60 * time.Millisecond)
	if !v.Animating() {
		t.Fatal("switch jumped")
	}
	v.Advance(time.Second)
	v.SetPreferences(ui.Preferences{ReduceMotion: true})
	v.Advance(time.Second)
	click(t, v, "切换自动保存到相册")
	// Reduced motion skips the spring but allows the 150 ms color fade.
	v.Advance(190 * time.Millisecond)
	if v.Animating() || v.FrameRequested() || v.Timers() != 0 {
		t.Fatalf("reduced motion switch: animating=%v frame=%v timers=%d", v.Animating(), v.FrameRequested(), v.Timers())
	}
}

func TestMobileStorageSegmentsAndThreshold(t *testing.T) {
	a := mobileTestApp(t, t.TempDir())
	a.navigate(settingsScreen)
	a.stats = engine.StorageStats{DownloadedBytes: 120 << 20, ThumbnailBytes: 30 << 20, StagingBytes: 50 << 20}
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
	click(t, v, "更改自动下载")
	click(t, v, "全部")
	if got := setting[int64](a, "mobile.lazy_pull_threshold_mb"); got != 0 {
		t.Fatalf("threshold setting %d, want 0", got)
	}
	click(t, v, "更改自动下载")
	click(t, v, "50 MB 及以下")
	if got := setting[int64](a, "mobile.lazy_pull_threshold_mb"); got != 50 {
		t.Fatalf("threshold setting %d, want 50", got)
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
