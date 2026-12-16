package desktop

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/engine"
	"localink/internal/core/identity"
	"localink/internal/core/storage"
	blob "localink/internal/core/transfer"
	"localink/internal/ui/theme"
)

func testEngine(t *testing.T, name string) *engine.Engine {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	e := engine.New(engine.Options{UserDataDir: t.TempDir(), IdentityStore: &identity.MemorySecretStore{},
		ListenAddress: "127.0.0.1", CandidateIPs: []netip.Addr{netip.MustParseAddr("127.0.0.1")},
		DeviceType: "desktop", PreferredPort: port, DisableDiscovery: true})
	if err := e.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := e.Close(); err != nil {
			t.Error(err)
		}
	})
	for key, value := range map[string]any{
		"device.display_name": name,
		"storage.receive_dir": t.TempDir(),
	} {
		if err := e.SetSetting(t.Context(), key, value); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func testPair(t *testing.T) (*engine.Engine, *engine.Engine, string) {
	t.Helper()
	left, right := testEngine(t, "本机 A"), testEngine(t, "对端 B")
	session, err := right.StartPairingSession()
	if err != nil {
		t.Fatal(err)
	}
	device, err := left.PairByQR(t.Context(), session.QRURI)
	if err != nil {
		t.Fatal(err)
	}
	right.ClosePairingSession()
	return left, right, device.DeviceID
}

// Text arrives without a file transfer, so transfer completion alone never notified the recipient.
func TestIncomingTextNotification(t *testing.T) {
	sender, receiver, peer := testPair(t)
	a := testApp(t, receiver)
	var shown []mygo.NotificationOptions
	a.showNotification = func(n mygo.NotificationOptions) error {
		shown = append(shown, n)
		return nil
	}
	events, unsubscribe := receiver.Subscribe()
	defer unsubscribe()
	text := strings.Repeat("分享", 50)
	msg, err := sender.SendText(t.Context(), peer, text+"链接")
	if err != nil {
		t.Fatal(err)
	}
	timeout := time.After(8 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.Type != engine.EventMessages || ev.MsgID != msg.MsgID {
				continue
			}
			a.applyEvents([]engine.Event{ev, {Type: engine.EventMessages, PeerID: ev.PeerID},
				{Type: engine.EventMessages, PeerID: ev.PeerID, MsgID: "outgoing"}})
			if len(shown) != 1 || shown[0].Body != text+"…" {
				t.Fatalf("unexpected notifications: %+v", shown)
			}
			return
		case <-timeout:
			t.Fatal("timed out waiting for incoming text")
		}
	}
}

func TestReceiveNotification(t *testing.T) {
	a := testApp(t, testEngine(t, "desktop"))
	var shown []mygo.NotificationOptions
	a.showNotification = func(n mygo.NotificationOptions) error {
		shown = append(shown, n)
		return nil
	}
	// Skipping an automatic download also ends the transfer without an error.
	a.applyEvents([]engine.Event{
		{Type: engine.EventTransferDone, AttID: "skip", Transfer: blob.ActiveTransfer{Direction: blob.Receive}},
		{Type: engine.EventTransferDone, AttID: "send", Transfer: blob.ActiveTransfer{Direction: blob.Send}},
		{Type: engine.EventTransferDone, AttID: "fail", Transfer: blob.ActiveTransfer{Direction: blob.Receive}, Err: os.ErrPermission},
		{Type: engine.EventTransferDone, AttID: "photo", Transfer: blob.ActiveTransfer{Direction: blob.Receive, Received: true, FileName: "photo.jpg"}},
	})
	if len(shown) != 1 || shown[0].Body != "photo.jpg" {
		t.Fatalf("unexpected notifications: %+v", shown)
	}
}

func testApp(t *testing.T, e *engine.Engine) *App {
	t.Helper()
	a := New(e)
	a.run = func(fn func()) { fn() }
	a.post = func(fn func()) { fn() }
	a.identity, _ = e.Identity()
	a.settings, _ = e.Settings()
	a.refreshDevices()
	a.refreshFeed("")
	t.Cleanup(a.Close)
	return a
}

func click(t *testing.T, v *ui.Tester, text string) {
	t.Helper()
	if err := v.Click(text); err != nil {
		r, _ := v.Find(text)
		t.Fatalf("click %q (%+v): %v; visible %v", text, r, err, v.Texts())
	}
}

func has(t *testing.T, v *ui.Tester, text string) {
	t.Helper()
	if !v.HasText(text) {
		t.Fatalf("missing %q; visible %v", text, v.Texts())
	}
}

func mustVisible(t *testing.T, v *ui.Tester, label string) ui.Rect {
	t.Helper()
	r, ok := v.Find(label)
	if !ok {
		t.Fatalf("missing element %q; visible %v", label, v.Texts())
	}
	return r
}

func TestSidebarSelectionColors(t *testing.T) {
	left, _, peer := testPair(t)
	for _, mode := range []string{theme.Light, theme.Dark} {
		t.Run(mode, func(t *testing.T) {
			a := testApp(t, left)
			a.navigate(peer, "")
			p := theme.Resolve(mode, false)
			v := ui.NewTester(func() {
				ui.Current().SetTheme(p.Widgets())
				a.layout(p)
			}, 960, 700)
			var selectedRed uint8
			for _, label := range []string{"对端 B", "全部内容", "设置"} {
				if label != "对端 B" {
					click(t, v, label)
				}
				v.MoveTo(ui.Point{X: 300, Y: 20})
				v.Advance(200 * time.Millisecond)
				r := mustVisible(t, v, label)
				frame := v.Image()
				got := frame.RGBAAt(int(r.X+r.W-10), int(r.Center().Y))
				if label == "对端 B" {
					selectedRed = got.R
				}
				leftEdge := frame.RGBAAt(int(r.X+1), int(r.Center().Y))
				if got.R != selectedRed || got.R == p.BGSidebar.R || leftEdge != got {
					t.Errorf("%s inconsistent selection: background=%v left edge=%v", label, got, leftEdge)
				}
			}
		})
	}
}

// A leading status dot used to shift both the device icon and its name.
func TestSidebarGridAndSelectionMotion(t *testing.T) {
	left, _, _ := testPair(t)
	a := testApp(t, left)
	a.devices[0].online, a.devices[0].unread = true, 101
	v := ui.NewTester(a.view, 800, 580)
	v.Advance(time.Second)
	guide := int(mustVisible(t, v, "已配对设备").X)
	img := v.Image()
	for _, name := range []string{"全部内容", "对端 B", "设置"} {
		row := mustVisible(t, v, name)
		// Check the painted icon and first glyph separately, allowing for side bearings.
		ink := func(left, right int) bool {
			for x := left; x < right; x++ {
				for y := int(row.Center().Y) - 7; y <= int(row.Center().Y)+7; y++ {
					if img.RGBAAt(x, y).R < 165 {
						return true
					}
				}
			}
			return false
		}
		if !ink(guide+5, guide+11) || ink(guide+17, guide+22) || !ink(guide+24, guide+29) {
			t.Errorf("%s icon and name do not follow the heading at %d", name, guide)
		}
	}
	peer := mustVisible(t, v, "对端 B")
	if dot := mustVisible(t, v, "在线"); dot.X < peer.X+peer.W-30 {
		t.Fatalf("status dot is outside the trailing column: %+v", dot)
	}
	sample := func() uint8 { return v.Image().RGBAAt(int(peer.X+peer.W-10), int(peer.Center().Y)).R }
	before := sample()
	click(t, v, "对端 B")
	mid := sample()
	v.Advance(time.Second)
	if after := sample(); !(before > mid && mid > after) || !v.Checked("对端 B") {
		t.Fatalf("device selection jumped: %d -> %d -> %d", before, mid, after)
	}
}

func TestFeedViewportAndWheelHover(t *testing.T) {
	left, _, peer := testPair(t)
	a := testApp(t, left)
	a.navigate(peer, "")
	f := a.feed()
	for i := range 40 {
		id := fmt.Sprint(i)
		f.cards = append(f.cards, card{
			Message: storage.Message{MsgID: id, OriginDeviceID: peer, MsgType: storage.MessageText, TextContent: id},
			files:   []storage.Attachment{{AttID: id}},
		})
	}
	f.follow = false
	v := ui.NewTester(a.view, 960, 700)
	first, end := f.list.Visible()
	if first >= end || end >= len(f.cards) {
		t.Fatalf("expected partially visible list, got [%d,%d)", first, end)
	}
	visible := func(i int) bool {
		return a.feedHasTransfer([]engine.Event{{Type: engine.EventProgress, AttID: f.cards[i].files[0].AttID}})
	}
	if !visible(end-1) || visible(end) {
		t.Errorf("transfer visibility should end before row %d", end)
	}
	v.Scroll(ui.Point{X: 600, Y: 340}, 0, 180)
	if f.scroll.Y() == 0 || !f.quiet.Peek() {
		t.Fatalf("wheel should suppress hover, scroll Y=%v", f.scroll.Y())
	}
	// A second wheel movement must extend the quiet period past the first timer.
	v.Advance(100 * time.Millisecond)
	v.Scroll(ui.Point{X: 600, Y: 340}, 0, 100)
	v.Advance(85 * time.Millisecond)
	if !f.quiet.Peek() {
		t.Fatal("hover resumed during continued scrolling")
	}
	v.Advance(115 * time.Millisecond)
	if f.quiet.Peek() {
		t.Fatal("hover stayed disabled after scrolling stopped")
	}
	// An unrelated refresh used to discard measured rows and scroll position.
	list, y := f.list, f.scroll.Y()
	a.invalidate()
	v.Frame()
	if f.list != list || f.scroll.Y() != y {
		t.Fatal("unrelated refresh disturbed the timeline")
	}
}

func TestChatReadingPosition(t *testing.T) {
	left, _, peer := testPair(t)
	a := testApp(t, left)
	a.navigate(peer, "")
	f := a.feed()
	add := func() {
		id := fmt.Sprint(len(f.cards))
		f.cards = append(f.cards, card{Message: storage.Message{MsgID: id, OriginDeviceID: peer, MsgType: storage.MessageText, TextContent: id}})
	}
	for range 40 {
		add()
	}
	f.follow = true
	v := ui.NewTester(a.view, 960, 700)
	add()
	f.follow = f.list.AtEnd()
	a.invalidate()
	v.Frame()
	v.Advance(350 * time.Millisecond)
	if !f.list.AtEnd() {
		t.Fatalf("did not follow incoming message: %v/%v", f.scroll.Y(), f.scroll.MaxY())
	}
	// Refreshing a scrolled chat used to replace the measured list.
	v.Scroll(ui.Point{X: 600, Y: 340}, 0, -350)
	v.Advance(250 * time.Millisecond)
	first, _ := f.list.Visible()
	add()
	f.follow = f.list.AtEnd()
	a.invalidate()
	v.Frame()
	v.Advance(350 * time.Millisecond)
	if now, _ := f.list.Visible(); now != first || f.list.AtEnd() {
		t.Fatalf("incoming message moved the reader from %d to %d", first, now)
	}
}

func TestShortChatMessageKeepsHeaderOnOneLine(t *testing.T) {
	left, _, peer := testPair(t)
	a := testApp(t, left)
	a.navigate(peer, "")
	createdAt := time.Now().AddDate(0, 0, -7).UnixMilli()
	a.feed().cards = []card{{Message: storage.Message{
		MsgID: "short", OriginDeviceID: peer, MsgType: storage.MessageText,
		TextContent: "hihihi", CreatedAt: createdAt,
	}}}
	v := ui.NewTester(a.view, 960, 700)
	timestamp := mustVisible(t, v, formatTime(createdAt))
	copyButton := mustVisible(t, v, "复制全文")
	moreButton := mustVisible(t, v, "内容操作")
	if timestamp.H > 22 || timestamp.X+timestamp.W > copyButton.X || copyButton.X+copyButton.W > moreButton.X {
		t.Fatalf("message header is cramped: time=%+v copy=%+v menu=%+v", timestamp, copyButton, moreButton)
	}
}

func TestStartupWaitsForDevices(t *testing.T) {
	left, _, peer := testPair(t)
	for _, devicesFirst := range []bool{false, true} {
		a := New(left)
		t.Cleanup(a.Close)
		a.run = func(fn func()) { fn() }
		a.post = func(fn func()) { fn() }
		v := ui.NewTester(a.view, 960, 700)
		// Either startup query can finish first, even on an already paired install.
		check := func() {
			v.Frame()
			if v.HasText("在另一台设备上也打开 Localink") || v.HasText("添加第一台设备") || v.HasText("正在加载…") {
				t.Fatalf("transient startup prompt: %v", v.Texts())
			}
		}
		check()
		first, second := a.refreshDevices, func() { a.refreshFeed("") }
		if !devicesFirst {
			first, second = second, first
		}
		first()
		check()
		second()
		check()
		has(t, v, a.device(peer).DisplayName)
		has(t, v, "暂无内容")
	}
}

func TestFirstRunPairingCountdownAndIdle(t *testing.T) {
	a := testApp(t, testEngine(t, "首次启动"))
	frames := 0
	v := ui.NewTester(func() { frames++; a.view() }, 960, 700)
	has(t, v, "在另一台设备上也打开 Localink")
	click(t, v, "添加第一台设备")
	if a.pair == nil || a.pair.qr == nil || len(a.pair.session.Code) != 4 {
		t.Fatal("missing pairing session, QR or four-digit code")
	}
	mustVisible(t, v, "本机配对二维码")
	has(t, v, a.pair.session.Code)
	for _, label := range v.Texts() {
		if strings.Contains(label, "SPKI") || label == a.pair.session.ShortCode {
			t.Fatalf("technical pairing details are visible: %q", label)
		}
	}
	var copied string
	a.clipboardWrite = func(data transfer.Data) error {
		value, err := data.Read(transfer.Text)
		copied = string(value)
		return err
	}
	click(t, v, "复制本机配对码")
	if copied != a.pair.session.Code {
		t.Fatalf("copied %q, want %q", copied, a.pair.session.Code)
	}
	has(t, v, "已复制")
	if _, ok := v.Find("对方 IP"); ok {
		t.Fatal("manual address starts expanded")
	}
	click(t, v, "找不到设备？")
	click(t, v, "手动输入 IP")
	v.Advance(220 * time.Millisecond)
	mustVisible(t, v, "对方 IP")
	click(t, v, "关闭手动输入")
	if _, ok := v.Find("对方 IP"); ok {
		t.Fatal("manual address did not collapse")
	}
	has(t, v, "60s")
	v.Advance(time.Second)
	has(t, v, "59s")
	v.Advance(800 * time.Millisecond)
	if v.HasText("已复制") {
		t.Fatal("copy confirmation did not expire")
	}
	v.Key(0, ui.KeyEscape)
	if a.pair != nil {
		t.Fatal("Escape did not close pairing")
	}
	if session, err := a.engine.PairingSession(); err != nil || session.QRURI != "" {
		t.Fatalf("session still active: %v %v", session.ExpiresAt, err)
	}
	v.Advance(time.Second)
	before := frames
	v.Advance(2 * time.Second)
	if frames != before || v.FrameRequested() {
		t.Fatalf("closed modal rebuilt %d frames in 2 seconds", frames-before)
	}
}

func TestAggregateFiltersFTSDebounceAndSearchJump(t *testing.T) {
	left, right, peer := testPair(t)
	link, err := left.SendText(t.Context(), peer, "共同标记 https://example.org/localink")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := left.SendText(t.Context(), peer, "另一个普通文本"); err != nil {
		t.Fatal(err)
	}
	localID, _ := left.Identity()
	deadline := time.Now().Add(5 * time.Second)
	for {
		matches, err := right.SearchMessages(t.Context(), "共同标记", "peer_"+localID.DeviceID, 10)
		if err == nil && len(matches) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("paired peer did not receive searchable message: %v, %v", matches, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	a := testApp(t, left)
	v := ui.NewTester(a.view, 960, 700)
	v.SetTitleBar(ui.TitleBar{Height: 42, Right: 138})
	has(t, v, "另一个普通文本")
	if r := mustVisible(t, v, "来源设备"); r.Y < titlebarHeight || r.Y+r.H > titlebarHeight+filterHeight ||
		r.X+r.W != 960-contentInset {
		t.Fatalf("source filter is outside the secondary bar: %+v", r)
	}
	if r := mustVisible(t, v, "全部"); r.Y < titlebarHeight || r.X != sidebarWidth+contentInset {
		t.Fatalf("type chips are outside the secondary bar: %+v", r)
	}
	if r := mustVisible(t, v, "搜索全部内容"); r.Y+r.H > titlebarHeight || r.X+r.W > 960-138 {
		t.Fatalf("search is outside the title bar: %+v", r)
	}
	click(t, v, "链接")
	if v.HasText("另一个普通文本") || len(a.feed().cards) != 1 || a.feed().cards[0].MsgID != link.MsgID {
		t.Fatal("link filter did not restrict the aggregate list")
	}
	click(t, v, "来源设备")
	click(t, v, "对端 B")
	if a.feed().source != peer {
		t.Fatalf("source filter selected %q", a.feed().source)
	}
	click(t, v, "搜索全部内容")
	if !v.Focused("搜索全部内容") {
		t.Fatal("opening search did not focus its input")
	}
	v.Type("共同标记")
	// Type and Advance each finish with a 16 ms frame.
	v.Advance(searchDelay - 2*16*time.Millisecond - time.Millisecond)
	if len(a.search.cards) != 0 || !a.search.busy {
		t.Fatal("search ran before debounce")
	}
	v.Frame()
	if len(a.search.cards) != 1 || a.search.cards[0].MsgID != link.MsgID {
		t.Fatalf("FTS search returned %+v", a.search.cards)
	}
	click(t, v, "查看会话")
	if a.page != peer || a.search.query != "" {
		t.Fatal("result click did not open the conversation")
	}
	has(t, v, "共同标记 https://example.org/localink")
	click(t, v, "搜索此会话")
	v.Type("无匹配词条")
	v.Advance(220 * time.Millisecond)
	has(t, v, "没有匹配的内容")
	if a.search.err != nil {
		t.Fatal(a.search.err)
	}
	var pending []func()
	a.run = func(fn func()) { pending = append(pending, fn) }
	v.Key(ui.Cmd, ui.KeyA)
	v.Type("共同标记")
	v.Advance(searchDelay)
	v.Key(ui.Cmd, ui.KeyA)
	v.Type("另一个")
	v.Advance(searchDelay)
	if len(pending) != 2 {
		t.Fatalf("expected two search requests, got %d", len(pending))
	}
	pending[1]()
	pending[0]()
	v.Frame()
	if a.search.err != nil || len(a.search.cards) != 1 || a.search.cards[0].TextContent != "另一个普通文本" {
		t.Fatalf("superseded query overwrote the newer result: %+v, %v", a.search.cards, a.search.err)
	}
}

func TestComposerIMEURLCodeAndClipboardPNG(t *testing.T) {
	left, _, peer := testPair(t)
	a := testApp(t, left)
	var copied string
	a.clipboardWrite = func(data transfer.Data) error {
		value, err := data.Read(transfer.Text)
		copied = string(value)
		return err
	}
	v := ui.NewTester(a.view, 960, 700)
	click(t, v, "对端 B")
	// Empty chats used to claim an active connection even after going offline.
	a.devices[0].online = false
	a.devicesRevision++
	a.invalidate()
	v.Frame()
	if v.HasText("已与 对端 B 建立加密局域网连接") || v.HasText("在线") {
		t.Fatal("empty conversation still claims to be connected")
	}
	a.devices[0].online = true
	a.devicesRevision++
	a.invalidate()
	v.Frame()
	click(t, v, "消息输入")
	v.Compose("nihao", 5)
	v.Key(0, ui.KeyEnter)
	if list, _ := left.ListMessages(t.Context(), "peer_"+peer, "", 10); len(list) != 0 {
		t.Fatal("IME composition sent a message")
	}
	v.Type("你好")
	v.Key(ui.Shift, ui.KeyEnter)
	v.Type("验证码：482619 https://example.org")
	v.Key(0, ui.KeyEnter)
	messages, err := left.ListMessages(t.Context(), "peer_"+peer, "", 10)
	if err != nil || len(messages) != 1 || messages[0].TextContent != "你好\n验证码：482619 https://example.org" {
		t.Fatalf("sent text: %+v, %v", messages, err)
	}
	mustVisible(t, v, "https://example.org")
	click(t, v, "复制验证码 482619")
	if copied != "482619" {
		t.Fatalf("clipboard contained %q", copied)
	}
	has(t, v, "已复制")

	click(t, v, "消息输入")
	var photo bytes.Buffer
	if err := png.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	v.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, photo.Bytes()))))
	v.Key(ui.Cmd, ui.KeyV)
	if len(a.draft(peer).pngs) != 1 {
		t.Fatal("PNG paste did not stage an attachment")
	}
	v.Key(0, ui.KeyEnter)
	messages, err = left.ListMessages(t.Context(), "peer_"+peer, "", 10)
	if err != nil || len(messages) != 2 || messages[0].MsgType != storage.MessageMediaGroup {
		t.Fatalf("sent clipboard image: %+v, %v", messages, err)
	}
	atts, err := left.ListAttachments(t.Context(), messages[0].MsgID)
	if err != nil || len(atts) != 1 || atts[0].Width == nil || *atts[0].Width != 8 {
		t.Fatalf("clipboard image metadata: %+v, %v", atts, err)
	}
	if got, err := os.ReadFile(atts[0].Local.Locator); err != nil || !bytes.Equal(got, photo.Bytes()) {
		t.Fatalf("durable PNG source was missing or changed: %v", err)
	}
}

func TestAttachmentsDragTransferActionsAndLightbox(t *testing.T) {
	left, _, peer := testPair(t)
	a := testApp(t, left)
	a.navigate(peer, "")
	f := a.feed()
	att := storage.Attachment{AttID: "file1", FileName: "远端归档.zip", FileSize: 2048}
	att.Local.State = storage.RemoteOnly
	file := &card{Message: storage.Message{MsgID: "m1", OriginDeviceID: peer, MsgType: storage.MessageFile}, files: []storage.Attachment{att}}
	f.cards = []card{*file}
	v := ui.NewTester(a.view, 960, 700)
	r := mustVisible(t, v, "打开文件 "+att.FileName)
	x, y := r.X+12, r.Y+12
	v.Press(ui.Point{X: x, Y: y}, 0)
	v.MoveTo(ui.Point{X: x + 35, Y: y})
	v.Release(ui.Point{X: x + 35, Y: y})
	has(t, v, "请先下载到本地后再拖出")
	tr := blob.ActiveTransfer{AttID: att.AttID, BytesDone: 1024, TotalBytes: 2048, SpeedBPS: 1024}
	a.active.Sync([]blob.ActiveTransfer{tr})
	a.invalidate()
	v.Frame()
	mustVisible(t, v, "取消传输")
	has(t, v, "50%")
	has(t, v, "1.0 KiB / 2.0 KiB · 1.0 KiB/s · —")
	// Byte updates used to remount the list and interrupt interaction.
	list := f.list
	tr.BytesDone = 1536
	if a.active.Sync([]blob.ActiveTransfer{tr}) {
		t.Fatal("byte update requested a list rebuild")
	}
	v.Frame()
	has(t, v, "75%")
	if f.list != list {
		t.Fatal("progress replaced the list")
	}
	if v.HasText("暂停") {
		t.Fatal("transfer actions offered pause")
	}
	click(t, v, "取消传输")
	delete(a.active, att.AttID)
	a.failed[att.AttID] = true
	a.invalidate()
	v.Frame()
	mustVisible(t, v, "重新下载")
	f.cards[0].files[0].Local.State = storage.SourceModified
	a.invalidate()
	v.Frame()
	mustVisible(t, v, "下载最新版")
	f.cards[0].files[0].Local.State = storage.SourceMissing
	a.invalidate()
	v.Frame()
	mustVisible(t, v, "重新关联")
	if err := v.RightClick("打开文件 " + att.FileName); err != nil {
		t.Fatal(err)
	}
	has(t, v, "在文件夹中显示")
	has(t, v, "重新关联")
	v.Key(0, ui.KeyEscape)
	// The folder button used to request file selection instead of opening the parent.
	dir := filepath.Join(t.TempDir(), "接收 文件")
	path := filepath.Join(dir, att.FileName)
	f.cards[0].files[0].Local.State = storage.Ready
	f.cards[0].files[0].Local.Locator = path
	var opened []string
	a.openPath = func(path string) error {
		opened = append(opened, path)
		return nil
	}
	a.invalidate()
	v.Frame()
	click(t, v, "打开所在文件夹")
	click(t, v, "打开")
	if len(opened) != 2 || opened[0] != dir || opened[1] != path {
		t.Fatalf("opened %q, want parent then file", opened)
	}
	var photos []storage.Attachment
	for _, name := range []string{"1.png", "2.png", "3.png", "4.png", "5.png"} {
		photos = append(photos, storage.Attachment{AttID: name, FileName: name})
	}
	f.cards = []card{{Message: storage.Message{MsgID: "gallery", OriginDeviceID: peer, MsgType: storage.MessageMediaGroup}, files: photos}}
	a.invalidate()
	v.Frame()
	has(t, v, "+1")
	click(t, v, "预览 1.png")
	v.Key(0, ui.KeyRight)
	v.Key(0, ui.KeyRight)
	v.Key(0, ui.KeyRight)
	v.Key(0, ui.KeyRight)
	if !a.preview.Active() || a.preview.Current().Name != "5.png" {
		t.Fatal("folded image could not be reached")
	}
	v.Advance(200 * time.Millisecond)
	if a.modalBlur {
		t.Fatal("opaque lightbox blurred the desktop")
	}
	v.Wheel(ui.Point{X: 455, Y: 300}, 0, -120, false, 0)
	if a.preview.Zoom <= 1 {
		t.Fatalf("wheel zoom = %f", a.preview.Zoom)
	}
	v.Key(0, ui.KeyEscape)
	if a.preview.Active() {
		t.Fatal("Escape did not dismiss lightbox")
	}
	v.Advance(220 * time.Millisecond)
	if a.modalBlur {
		t.Fatal("closed lightbox left the desktop blurred")
	}
}

func TestDesktopGalleryLoadsLocalImageAtDisplayResolution(t *testing.T) {
	a := New(nil)
	t.Cleanup(a.Close)
	a.run = func(fn func()) { fn() }
	a.post = func(fn func()) { fn() }
	path := filepath.Join(t.TempDir(), "original.png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, image.NewRGBA(image.Rect(0, 0, 1600, 800))); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	att := storage.Attachment{AttID: "local", Local: storage.AttachmentLocal{State: storage.Ready, Locator: path}}
	var bitmap *ui.Bitmap
	v := ui.NewTester(func() {
		image := a.galleryImage(att, 480)
		ui.Effect(func() { bitmap = image.Get() })
	}, 400, 300)
	v.Frame()
	if bitmap == nil {
		t.Fatal("local image was not loaded")
	}
	if w, h := ui.ImageSize(bitmap); w != 480 || h != 240 {
		t.Fatalf("gallery image dimensions = %v × %v", w, h)
	}
}

func TestConnectionInfoCopy(t *testing.T) {
	a := testApp(t, testEngine(t, "连接信息测试"))
	var copied string
	a.clipboardWrite = func(data transfer.Data) error {
		value, err := data.Read(transfer.Text)
		copied = string(value)
		return err
	}
	v := ui.NewTester(a.view, 960, 700)
	click(t, v, "设置")
	v.Scroll(ui.Point{X: 600, Y: 470}, 0, 700)
	click(t, v, "连接信息")
	click(t, v, "复制监听端口")
	if copied != fmt.Sprint(a.engine.Port()) {
		t.Fatalf("copied port %q", copied)
	}
	click(t, v, "复制设备指纹")
	if copied != a.identity.DeviceID {
		t.Fatalf("expected full device ID, copied %q", copied)
	}
	click(t, v, "关闭本机连接信息")
	if a.modal != nil {
		t.Fatal("connection info still open")
	}
}

// Windows caption glyphs used to follow the OS even with an explicit app theme.
func TestWindowButtonsFollowAppearance(t *testing.T) {
	a := testApp(t, testEngine(t, "窗口主题"))
	var buttons mygo.ThemeSource
	a.setButtonsTheme = func(source mygo.ThemeSource) { buttons = source }
	v := ui.NewTester(a.view, 960, 700)
	click(t, v, "设置")
	for _, tc := range []struct {
		label string
		want  mygo.ThemeSource
	}{{"深色", mygo.ThemeDark}, {"浅色", mygo.ThemeLight}, {"跟随系统", mygo.ThemeSystem}} {
		click(t, v, tc.label)
		if buttons != tc.want {
			t.Fatalf("after selecting %s, window buttons use %q, want %q", tc.label, buttons, tc.want)
		}
	}
}

func TestSettingsThemeStealthAndIdle(t *testing.T) {
	a := testApp(t, testEngine(t, "设置测试"))
	frames := 0
	var dark bool
	v := ui.NewTester(func() { c := ui.Current(); frames++; a.view(); ui.Effect(func() { dark = c.Theme().Dark }) }, 960, 700)
	click(t, v, "设置")
	has(t, v, "常规")
	has(t, v, "传输与存储")
	click(t, v, "管理存储")
	click(t, v, "缩略图缓存上限（MiB）")
	click(t, v, "自定义…")
	v.Key(ui.Cmd, ui.KeyA)
	v.Type("275")
	click(t, v, "保存")
	if value := setting[int64](a.settings, "storage.thumb_cache_limit_mb"); value != 275 {
		t.Fatalf("custom cache limit was saved as %d", value)
	}
	// The exiting modal still blocks clicks until its backdrop clears.
	v.Advance(200 * time.Millisecond)
	click(t, v, "深色")
	v.Frame()
	if !dark || setting[string](a.settings, "ui.theme") != "dark" {
		t.Fatal("dark theme not applied or saved")
	}
	v.Scroll(ui.Point{X: 600, Y: 470}, 0, 700)
	has(t, v, "隐私与网络")
	has(t, v, "关于")
	if _, ok := v.Find("允许已配对设备发现我"); ok {
		t.Fatal("stealth opt-in subsetting visible before enabling stealth")
	}
	click(t, v, "切换隐身模式")
	v.Frame()
	mustVisible(t, v, "允许已配对设备发现我")
	if setting[bool](a.settings, "network.stealth_allow_trusted_probe") {
		t.Fatal("stealth subsetting should still be off")
	}
	click(t, v, "全部内容")
	v.Advance(2 * time.Second)
	before := frames
	v.Advance(2 * time.Second)
	if frames != before || v.FrameRequested() {
		t.Fatalf("idle view rebuilt %d frames in 2 seconds", frames-before)
	}
}

// Rebuilding the settings tree used to finish switches and conditional rows in one frame.
func TestSettingsTransitionsAndRest(t *testing.T) {
	a := testApp(t, testEngine(t, "设置动效"))
	v := ui.NewTester(a.view, 1400, 840)
	click(t, v, "设置")
	v.Advance(time.Second)
	name, edit := mustVisible(t, v, "本机名称"), mustVisible(t, v, "修改本机名称")
	if offset := (name.X+edit.X+edit.W)/2 - (1400+sidebarWidth)/2; offset < -1 || offset > 1 || edit.X+edit.W-name.X > 760 {
		t.Fatalf("settings not centered: %+v %+v", name, edit)
	}
	trigger := "自动下载文件大小上限（GB）"
	click(t, v, trigger)
	a.refreshSettings()
	v.Frame()
	click(t, v, "5 GB")
	v.Advance(time.Second)
	has(t, v, "5 GB")
	y := func() float32 { return mustVisible(t, v, "排除虚拟网卡").Y }
	start := y()
	click(t, v, "切换隐身模式")
	opening := y()
	v.Advance(time.Second)
	end := y()
	if !(start < opening && opening < end) || !v.Checked("切换隐身模式") {
		t.Fatalf("reveal jumped: %v -> %v -> %v", start, opening, end)
	}
	if v.FrameRequested() || v.Animating() || v.Timers() != 0 {
		t.Fatal("settings did not settle after opening the privacy row")
	}
	click(t, v, "切换隐身模式")
	if closing := y(); !(start < closing && closing < end) {
		t.Fatalf("collapse jumped to %v", closing)
	}
	v.Advance(time.Second)
	v.SetReduceMotion(true)
	click(t, v, "切换隐身模式")
	if got := y(); got != end {
		t.Fatalf("reduced motion row still moving: %v want %v", got, end)
	}
	v.Advance(time.Second)
	if v.FrameRequested() || v.Animating() || v.Timers() != 0 {
		t.Fatal("settings still requesting frames or timers at rest")
	}
}

// Dark settings cards should sit above the canvas, while non-clickable rows stay steady on hover or child focus.
func TestDarkSettingsRowHover(t *testing.T) {
	a := testApp(t, testEngine(t, "深色设置"))
	a.navigate(settingsPage, "")
	p := theme.Resolve(theme.Dark, false)
	v := ui.NewTester(func() { ui.Current().SetTheme(p.Widgets()); a.layout(p) }, 800, 580)
	row := mustVisible(t, v, "本机名称")
	sample := func() uint8 { return v.Image().RGBAAt(int(row.Center().X), int(row.Center().Y)).R }
	base := sample()
	canvas := v.Image().RGBAAt(sidebarWidth+8, int(row.Center().Y)).R
	if err := v.Hover("本机名称"); err != nil {
		t.Fatal(err)
	}
	v.Advance(250 * time.Millisecond)
	hovered := sample()
	click(t, v, "切换关闭窗口时最小化至托盘")
	v.Advance(250 * time.Millisecond)
	toggleRow := mustVisible(t, v, "关闭窗口时最小化至托盘")
	focused := v.Image().RGBAAt(int(toggleRow.Center().X), int(toggleRow.Center().Y)).R
	if !(canvas < base && hovered == base && focused == base) {
		t.Fatalf("dark canvas=%d, row=%d, hovered=%d, focused=%d", canvas, base, hovered, focused)
	}
	// The settings scrollbar should stay inset clear of the titlebar edge and window corner.
	if err := v.Hover("设置内容"); err != nil {
		t.Fatal(err)
	}
	v.Advance(100 * time.Millisecond)
	img := v.Image()
	if edge := img.RGBAAt(798, titlebarHeight+20).R; edge != canvas {
		t.Fatalf("scrollbar painted flush against the right edge: got %d want canvas %d", edge, canvas)
	}
	if top := img.RGBAAt(791, titlebarHeight+4).R; top != canvas {
		t.Fatalf("scrollbar painted into the top inset below the titlebar: got %d want canvas %d", top, canvas)
	}
}

func TestCopyFileToSamePathAndOverwrite(t *testing.T) {
	src, dst := filepath.Join(t.TempDir(), "source"), filepath.Join(t.TempDir(), "target")
	if err := os.WriteFile(src, []byte("source data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(src, src); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(src, dst); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(dst); err != nil || string(data) != "source data" {
		t.Fatalf("saved %q, %v", data, err)
	}
}

func TestAggregateDropConfirmsBeforeQueueing(t *testing.T) {
	left, _, peer := testPair(t)
	a := testApp(t, left)
	v := ui.NewTester(a.view, 800, 580)
	path := filepath.Join(t.TempDir(), "drop.txt")
	if err := os.WriteFile(path, []byte("drag and drop"), 0600); err != nil {
		t.Fatal(err)
	}
	if !v.DragFiles(ui.Point{X: 500, Y: 250}) {
		t.Fatal("the aggregate view rejected a file drag")
	}
	has(t, v, "松手后确认发送给 对端 B")
	if !v.DropFiles(ui.Point{X: 500, Y: 250}, path) {
		t.Fatal("the aggregate view rejected a file drop")
	}
	if msgs, err := left.ListMessages(t.Context(), "peer_"+peer, "", 10); err != nil || len(msgs) != 0 {
		t.Fatalf("drop sent before confirmation: %v, %v", msgs, err)
	}
	click(t, v, "确认发送")
	if msgs, err := left.ListMessages(t.Context(), "peer_"+peer, "", 10); err != nil || len(msgs) != 1 {
		t.Fatalf("confirmed drop was not queued: %v, %v", msgs, err)
	}
}

func TestDesktopControlsFitMinimumWindow(t *testing.T) {
	const width, height = 800, 580
	left, _, peer := testPair(t)
	a := testApp(t, left)
	a.devices[0].DisplayName = strings.Repeat("名称很长的设备", 7)
	const body = "这条消息用于检查较大的正文和行高。"
	fileName := strings.Repeat("很长的文件名", 10) + ".zip"
	message := card{Message: storage.Message{MsgID: "minimum-text", OriginDeviceID: peer, MsgType: storage.MessageText, TextContent: body}}
	file := card{Message: storage.Message{MsgID: "minimum-file", OriginDeviceID: peer, MsgType: storage.MessageFile},
		files: []storage.Attachment{{AttID: "minimum-attachment", FileName: fileName, FileSize: 1234}}}
	a.feed().cards = []card{message, file}
	v := ui.NewTester(a.view, width, height)
	v.SetTitleBar(ui.TitleBar{Height: titlebarHeight, Right: 138})
	fits := func(label string, minHeight float32) ui.Rect {
		t.Helper()
		r := mustVisible(t, v, label)
		if r.W <= 0 || r.H < minHeight || r.X < 0 || r.Y < 0 || r.X+r.W > width || r.Y+r.H > height {
			t.Fatalf("%q clipped at %dx%d: %+v", label, width, height, r)
		}
		return r
	}
	for _, scale := range []float32{1, 1.25, 1.5} {
		v.SetScale(scale)
		fits("来源设备", 32)
		fits(body, 17)
		fits("打开文件 "+fileName, 42)
	}
	click(t, v, a.devices[0].DisplayName)
	a.feed().cards = []card{message, file}
	a.invalidate()
	v.Frame()
	fits(body, 17)
	fits("打开文件 "+fileName, 42)
	fits("消息输入", 32)
	fits("发送", 32)

	click(t, v, "设置")
	for _, scale := range []float32{1, 1.25, 1.5} {
		v.SetScale(scale)
		header := fits("常规", 16)
		modify := fits("修改本机名称", 32)
		appearance := fits("切换外观", 32)
		label := fits("外观", 16)
		if header.Y >= modify.Y || appearance.Y-modify.Y < 48 || label.X+label.W > appearance.X {
			t.Fatalf("settings controls overlap at %g: header %+v, name %+v, appearance %+v", scale, header, modify, appearance)
		}
		fits("更改", 32)
		fits("管理存储", 32)
	}
	click(t, v, "添加设备")
	v.Advance(220 * time.Millisecond)
	if !a.modalBlur {
		t.Fatal("pairing did not blur the settings page")
	}
	click(t, v, "输入对方配对码")
	v.Advance(220 * time.Millisecond)
	for _, scale := range []float32{1, 1.25, 1.5} {
		v.SetScale(scale)
		qr := fits("本机配对二维码", 144)
		code := fits("对方配对码或配对链接", 34)
		if qr.W != 144 || qr.X+qr.W >= code.X || code.X+code.W > (width+460)/2-18 {
			t.Fatalf("pairing columns overlap or overflow at scale %g: QR %+v, code %+v", scale, qr, code)
		}
	}
	click(t, v, "找不到设备？")
	click(t, v, "手动输入 IP")
	v.Advance(220 * time.Millisecond)
	fits("对方 IP", 32)
	click(t, v, "找不到设备？")
	v.Advance(220 * time.Millisecond)
	fits("重新搜索", 32)
	v.Key(0, ui.KeyEscape)
	if a.pair == nil || a.modal != nil || !a.modalBlur {
		t.Fatal("dismissing diagnostics also cleared the underlying pairing backdrop")
	}
	v.Key(0, ui.KeyEscape)
	v.Advance(time.Second)
	if a.pair != nil || a.modalBlur {
		t.Fatal("closing the last dialog did not restore the settings page")
	}
}
