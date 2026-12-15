package desktop

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"localink/internal/core/discovery"
	"localink/internal/core/engine"
)

// Nearby discovery used to move the QR code and replay the dialog entrance while scanning.
func TestPairingQRStaysPutDuringDiscovery(t *testing.T) {
	a := testApp(t, testEngine(t, "电脑"))
	v := ui.NewTester(a.view, 960, 700)
	click(t, v, "添加第一台设备")
	v.Advance(220 * time.Millisecond)
	initial := mustVisible(t, v, "本机配对二维码")
	for _, name := range []string{"手机", "平板"} {
		a.nearby = append(a.nearby, discovery.Advertisement{DeviceID: name, DisplayName: name, Port: 1234, CandidateIPs: []string{"127.0.0.1"}})
		a.invalidate()
		v.Frame()
		mustVisible(t, v, "配对 "+name)
		for _, delta := range []time.Duration{30 * time.Millisecond, 200 * time.Millisecond} {
			v.Advance(delta)
			if qr := mustVisible(t, v, "本机配对二维码"); qr != initial {
				t.Fatalf("QR moved after discovering %s: %+v -> %+v", name, initial, qr)
			}
		}
	}
}

// A successful remote scan used to leave the consumed QR dialog on the first-run page.
func TestDesktopRemoteScanOpensChat(t *testing.T) {
	scanner, receiver := testEngine(t, "手机"), testEngine(t, "电脑")
	phone, _ := scanner.Identity()
	a := testApp(t, receiver)
	v := ui.NewTester(a.view, 960, 700)
	click(t, v, "添加第一台设备")
	v.Advance(250 * time.Millisecond)
	events, unsubscribe := receiver.Subscribe()
	defer unsubscribe()
	if _, err := scanner.PairByQR(t.Context(), a.pair.session.QRURI); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(5 * time.Second)
	for a.pair != nil {
		select {
		case event := <-events:
			a.applyEvents([]engine.Event{event})
			v.Frame()
		case <-deadline:
			t.Fatal("successful scan did not dismiss Add Device")
		}
	}
	v.Advance(time.Second)
	if a.page != phone.DeviceID || a.modalBlur {
		t.Fatal("remote scan did not reveal the paired conversation")
	}
	click(t, v, "设置")
	a.applyEvents([]engine.Event{{Type: engine.EventPairing, PeerID: phone.DeviceID}})
	v.Frame()
	if a.page != settingsPage {
		t.Fatal("a late scan event changed the page after the dialog closed")
	}
}

func TestDesktopPairingLinkPairsImmediately(t *testing.T) {
	sender, receiver := testEngine(t, "扫码设备"), testEngine(t, "二维码设备")
	receiverID, _ := receiver.Identity()
	session, err := receiver.StartPairingSession()
	if err != nil {
		t.Fatal(err)
	}
	a := testApp(t, sender)
	a.OpenURL(session.QRURI)
	if a.page != receiverID.DeviceID || a.pair != nil || receiver.PendingPairRequest() != nil {
		t.Fatal("opening the QR link did not pair and navigate without a confirmation request")
	}
}

func TestDesktopNearbyPairRequest(t *testing.T) {
	for _, action := range []string{"confirm", "reject with Escape", "cancel from sender"} {
		t.Run(action, func(t *testing.T) {
			sender, receiver := testEngine(t, "发起设备"), testEngine(t, "接收设备")
			senderID, _ := sender.Identity()
			receiverID, _ := receiver.Identity()
			a, b := testApp(t, sender), testApp(t, receiver)
			from := ui.NewTester(a.view, 960, 700)
			frames := 0
			to := ui.NewTester(func() { frames++; b.view() }, 960, 700)
			click(t, from, "添加第一台设备")
			a.nearby = []discovery.Advertisement{{DeviceID: receiverID.DeviceID, DisplayName: "接收设备",
				DeviceType: "desktop", Port: receiver.Port(), CandidateIPs: []string{"127.0.0.1"}}}
			a.invalidate()
			from.Frame()
			if action == "confirm" {
				click(t, to, "设置")
			}
			if action == "reject with Escape" {
				click(t, to, "添加第一台设备")
			}
			click(t, from, "选择 接收设备 作为配对码目标")
			if !a.pair.target.IsValid() || a.pair.operation != nil {
				t.Fatal("selecting the device row did not set a code target")
			}

			events, unsubscribe := receiver.Subscribe()
			defer unsubscribe()
			posted := make(chan func(), 16)
			a.post = func(fn func()) { posted <- fn }
			var start func()
			a.run = func(fn func()) { start = fn }
			click(t, from, "配对 接收设备")
			if start == nil || a.pair.operation == nil {
				t.Fatal("nearby pair button did not initiate a request")
			}
			a.run = func(fn func()) { fn() }
			go start()
			has(t, from, "正在等待 接收设备 确认配对…")
			applyRequestEvent(t, b, to, events)
			drainUntil(t, posted, func() bool { return a.pair.operation.sas != "" })
			from.Frame()
			if b.incoming == nil {
				t.Fatal("incoming dialog was not shown")
			}
			to.Advance(220 * time.Millisecond)
			if !b.modalBlur {
				t.Fatal("incoming request did not blur the desktop")
			}
			has(t, to, "配对请求")
			has(t, to, "发起设备（桌面端）请求与本机建立信任连接")
			code := b.incoming.request.SASCode
			has(t, from, "安全核对码")
			has(t, from, code)
			has(t, to, code)
			switch action {
			case "confirm":
				click(t, to, "确认配对")
				drainUntil(t, posted, func() bool { return a.page == receiverID.DeviceID })
				applyRequestEvent(t, b, to, events)
				if b.page != senderID.DeviceID || a.pair != nil {
					t.Fatal("confirmation did not open the conversation on both desktops")
				}
			case "reject with Escape":
				to.Key(0, ui.KeyEscape)
				drainUntil(t, posted, func() bool { return a.pair.operation == nil })
				from.Frame()
				has(t, from, "对方已拒绝配对请求。")
				if b.pair == nil {
					t.Fatal("Escape closed the underlying Add Device dialog")
				}
				to.Key(0, ui.KeyEscape)
			case "cancel from sender":
				click(t, from, "取消")
				if a.pair.operation != nil {
					t.Fatal("sender wait card was not dismissed")
				}
				applyRequestEvent(t, b, to, events)
			}
			if b.incoming != nil || to.HasText("配对请求") || receiver.PendingPairRequest() != nil {
				t.Fatal("settled request remained visible")
			}
			to.Advance(time.Second)
			before := frames
			to.Advance(2 * time.Second)
			if frames != before || to.FrameRequested() {
				t.Fatalf("idle receiver rebuilt %d frames in two seconds", frames-before)
			}
		})
	}
}

func applyRequestEvent(t *testing.T, a *App, v *ui.Tester, events <-chan engine.Event) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case event := <-events:
			if event.Type == engine.EventPairRequest {
				a.applyEvents([]engine.Event{event})
				v.Frame()
				return
			}
		case <-deadline:
			t.Fatal("missing desktop pair request event")
		}
	}
}

func drainUntil(t *testing.T, posted <-chan func(), done func() bool) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for !done() {
		select {
		case fn := <-posted:
			fn()
		case <-deadline:
			t.Fatal("missing desktop pairing result")
		}
	}
}
