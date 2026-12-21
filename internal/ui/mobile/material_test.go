package mobile

import (
	"encoding/json"
	"fmt"
	"image/color"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/storage"
	"localink/internal/ui/theme"
)

func channelDelta(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

func colorDelta(c, base color.RGBA) int {
	return channelDelta(c.R, base.R) + channelDelta(c.G, base.G) + channelDelta(c.B, base.B)
}

// The status scrim stays clear at rest, fades in with scroll, feathers out
// below the top band, and leaves no idle frames behind.
func TestMobileStatusScrim(t *testing.T) {
	const band float32 = mobileHeaderHeight
	p := theme.Resolve(theme.Light, false)
	background := s.Hex("#e5484d")
	render := func(t *testing.T, withScrim bool) (*ui.Tester, *ui.Element, *ui.ScrollState) {
		t.Helper()
		scroll := ui.NewScrollState()
		var scrim ui.Element
		tt := ui.NewTester(func() {
			c := ui.Current()
			c.SetTheme(p.Widgets())
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(background)).Children(func() {
				ui.ScrollView().Scrollbars(false).TrackScroll(scroll).Style(
					s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Background(background),
				).Children(func() {
					ui.Box().Style(s.Width(s.Fill), s.Height(2000), s.Background(background))
				})
				if withScrim {
					scrim = (&App{}).mobileStatusScrim(p, scroll, func() float32 { return band })
				}
			})
		}, 390, 844)
		t.Cleanup(tt.Close)
		tt.Frame()
		tt.Frame()
		return tt, &scrim, scroll
	}
	scrollTo := func(t *testing.T, tt *ui.Tester, scroll *ui.ScrollState, y float32) {
		t.Helper()
		scroll.ScrollTo(0, y)
		tt.Frame()
		tt.Frame()
		if got := scroll.Y(); got != y {
			t.Fatalf("scrollY = %.1f, want %.1f", got, y)
		}
	}
	tt, scrim, scroll := render(t, true)
	ref, _, _ := render(t, false)
	base := ref.Image().RGBAAt(20, 800)
	if got := scrim.Bounds().H; got != mobileStatusScrimHeight(0, band) {
		t.Fatalf("scrim height = %.1f, want %.1f", got, mobileStatusScrimHeight(0, band))
	}
	if mobileStatusScrimOpacity(0) != 0 || mobileStatusScrimOpacity(mobileStatusScrimFade) != 1 {
		t.Fatal("scrim opacity did not cover its fade range")
	}
	rest := tt.Image()
	for _, y := range []int{4, 20, int(band - 1)} {
		if got, want := rest.RGBAAt(20, y), ref.Image().RGBAAt(20, y); got != want {
			t.Fatalf("unscrolled scrim changed pixel at y=%d: got %v, want %v", y, got, want)
		}
	}
	scrollTo(t, tt, scroll, 12)
	mid := tt.Image().RGBAAt(20, 8)
	if colorDelta(mid, rest.RGBAAt(20, 8)) == 0 {
		t.Fatal("scrim did not fade in while scrolling")
	}
	scrollTo(t, tt, scroll, mobileStatusScrimFade)
	full := tt.Image()
	top := full.RGBAAt(20, 8)
	if colorDelta(top, base) <= colorDelta(mid, base) {
		t.Fatal("scrim opacity did not ramp toward full strength")
	}
	featherStart := mobileRootTop + band
	feather := full.RGBAAt(20, int(featherStart+mobileStatusScrimFeather/2))
	if colorDelta(feather, base) == 0 || colorDelta(feather, base) >= colorDelta(top, base) {
		t.Fatal("scrim feather did not fade toward transparent")
	}
	if got := full.RGBAAt(20, int(featherStart+mobileStatusScrimFeather+1)); got != base {
		t.Fatalf("scrolled scrim reached below its band: got %v, want %v", got, base)
	}
	tt.Advance(500 * time.Millisecond)
	before := tt.Stats().Frames
	tt.Advance(500 * time.Millisecond)
	if frames := tt.Stats().Frames - before; frames != 0 {
		t.Fatalf("idle scrim painted %d frames", frames)
	}
}

// Scrolled content loses its hard stripe edges under the masked blur, while
// content below the feather stays untouched.
func TestMobileStatusScrimBlursContent(t *testing.T) {
	p := theme.Resolve(theme.Light, false)
	render := func(t *testing.T, withScrim bool) (*ui.Tester, *ui.ScrollState) {
		t.Helper()
		scroll := ui.NewScrollState()
		red, blue := s.Hex("#111111"), s.Hex("#fefefe")
		tt := ui.NewTester(func() {
			c := ui.Current()
			c.SetTheme(p.Widgets())
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(red)).Children(func() {
				ui.ScrollView().Scrollbars(false).TrackScroll(scroll).Style(
					s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0),
				).Children(func() {
					for i := 0; i < 220; i++ {
						color := red
						if i%2 == 1 {
							color = blue
						}
						ui.Box().Style(s.Width(s.Fill), s.Height(10), s.Background(color))
					}
				})
				if withScrim {
					(&App{}).mobileStatusScrim(p, scroll, func() float32 { return mobileHeaderHeight })
				}
			})
		}, 390, 844)
		t.Cleanup(tt.Close)
		tt.Frame()
		tt.Frame()
		scroll.ScrollTo(0, 70)
		tt.Frame()
		tt.Frame()
		return tt, scroll
	}
	contrast := func(img interface{ RGBAAt(x, y int) color.RGBA }) int {
		lo, hi := 0, 0
		for i, y := 0, 1; i < 10; i, y = i+1, y+4 {
			luma := 0
			c := img.RGBAAt(40, y)
			luma = int(c.R) + int(c.G) + int(c.B)
			if i == 0 || luma < lo {
				lo = luma
			}
			if luma > hi {
				hi = luma
			}
		}
		return hi - lo
	}
	blurred, _ := render(t, true)
	crisp, _ := render(t, false)
	if b, c := contrast(blurred.Image()), contrast(crisp.Image()); b >= c {
		t.Fatalf("top band contrast %d was not softened from crisp %d", b, c)
	}
	if got, want := blurred.Image().RGBAAt(40, 160), crisp.Image().RGBAAt(40, 160); got != want {
		t.Fatalf("content below the feather changed: got %v, want %v", got, want)
	}
}

// Pressing a dock tab previews the lens without navigating; cancelling returns it to rest.
func TestMobileDockPressCancel(t *testing.T) {
	a := New(nil)
	t.Cleanup(a.Close)
	a.page = devicesScreen
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	all, ok := tt.Find("全部")
	if !ok {
		t.Fatal("missing all tab")
	}
	tt.FingerDown(all.Center())
	tt.Advance(120 * time.Millisecond)
	if a.page != devicesScreen {
		t.Fatalf("press navigated before release: %v", a.page)
	}
	before := tt.Stats().Frames
	tt.Advance(80 * time.Millisecond)
	if tt.Stats().Frames == before {
		t.Fatal("press preview did not animate")
	}
	tt.FingerCancel()
	tt.Advance(80 * time.Millisecond)
	if a.page != devicesScreen {
		t.Fatalf("cancel navigated to %v", a.page)
	}
	tt.Advance(time.Second)
	before = tt.Stats().Frames
	tt.Advance(500 * time.Millisecond)
	if frames := tt.Stats().Frames - before; frames != 0 {
		t.Fatalf("cancelled press painted %d idle frames", frames)
	}
}

// Arrow keys move the dock selection and keyboard focus together, with tab-list semantics.
func TestMobileDockKeyboardNavigation(t *testing.T) {
	a := New(nil)
	t.Cleanup(a.Close)
	a.page = devicesScreen
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	if _, ok := tt.AccessByRole(ui.RoleTabList, "底部导航"); !ok {
		t.Fatal("dock does not expose a tab list")
	}
	devices, ok := tt.AccessByRole(ui.RoleTab, "设备")
	if !ok || !devices.Selected {
		t.Fatalf("devices tab is not selected: %+v, found %v", devices, ok)
	}
	if err := tt.Focus("全部"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyRight)
	tt.Advance(time.Second)
	if a.page != allScreen || !tt.Focused("全部") {
		t.Fatalf("right arrow selected %v, focus all %v", a.page, tt.Focused("全部"))
	}
	all, ok := tt.AccessByRole(ui.RoleTab, "全部")
	if !ok || !all.Selected {
		t.Fatalf("all tab did not become selected: %+v, found %v", all, ok)
	}
	tt.Key(0, ui.KeyEnd)
	tt.Advance(time.Second)
	if a.page != settingsScreen || !tt.Focused("设置") {
		t.Fatalf("end selected %v, focus settings %v", a.page, tt.Focused("设置"))
	}
	tt.Key(0, ui.KeyHome)
	tt.Advance(time.Second)
	if a.page != devicesScreen || !tt.Focused("设备") {
		t.Fatalf("home selected %v, focus devices %v", a.page, tt.Focused("设备"))
	}
	tt.Key(0, ui.KeyLeft)
	tt.Advance(time.Second)
	if a.page != settingsScreen || !tt.Focused("设置") {
		t.Fatalf("left arrow wrapped to %v, focus settings %v", a.page, tt.Focused("设置"))
	}
}

// The dock press light stays under the touch point while the clear lens arrives.
func TestMobileDockPressLightAnchor(t *testing.T) {
	touch := dockPressPoint(ui.PointerEvent{X: 39, Y: 22}, 1, 52, 44)
	arrived := dockLensLight(touch, 1, 0, 0, 52, 44)
	if abs32(arrived.X-.75) > .001 || abs32(arrived.Y-.5) > .001 {
		t.Fatalf("light arrived at %.3f, %.3f; want .750, .500", arrived.X, arrived.Y)
	}
	if departing := dockLensLight(touch, 0, 0, 0, 52, 44); departing.X != .86 {
		t.Fatalf("light departing from a cell away lands at %.3f; want the leading edge .860", departing.X)
	}
}

// Reduced motion presents a pressed dock tab immediately and leaves no animation frames pending.
func TestMobileDockPressReducedMotion(t *testing.T) {
	a := New(nil)
	t.Cleanup(a.Close)
	a.page = devicesScreen
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.SetReduceMotion(true)
	tt.Advance(time.Second)
	all, ok := tt.Find("全部")
	if !ok {
		t.Fatal("missing all tab")
	}
	tt.FingerDown(all.Center())
	before := tt.Stats().Frames
	tt.Advance(200 * time.Millisecond)
	if frames := tt.Stats().Frames - before; frames != 0 {
		t.Fatalf("reduced-motion press painted %d frames", frames)
	}
	tt.FingerCancel()
	before = tt.Stats().Frames
	tt.Advance(200 * time.Millisecond)
	if frames := tt.Stats().Frames - before; frames != 0 {
		t.Fatalf("reduced-motion cancel painted %d frames", frames)
	}
}

// The dock defaults to liquid glass and keeps a persisted frosted alternative.
func TestMobileDockMaterialSetting(t *testing.T) {
	a := mobileTestApp(t, t.TempDir())
	if got := a.dockMaterial(); got != dockMaterialLiquid {
		t.Fatalf("default dock material = %q", got)
	}
	a.navigate(settingsScreen)
	v := ui.NewTester(a.view, 390, 844)
	defer v.Close()
	v.Advance(time.Second)
	click(t, v, "更改底部玻璃")
	v.Advance(time.Second)
	click(t, v, "磨砂玻璃")
	v.Advance(time.Second)
	if got := setting[string](a, dockMaterialKey); got != dockMaterialFrosted {
		t.Fatalf("dock material setting = %q, want %q", got, dockMaterialFrosted)
	}
	if _, ok := v.AccessByRole(ui.RoleTabList, "底部导航"); !ok {
		t.Fatal("frosted dock did not render its tabs")
	}
	click(t, v, "更改底部玻璃")
	v.Advance(time.Second)
	click(t, v, "液态玻璃")
	v.Advance(time.Second)
	if got := setting[string](a, dockMaterialKey); got != dockMaterialLiquid {
		t.Fatalf("dock material setting = %q, want %q", got, dockMaterialLiquid)
	}
}

// Scrolling a real page moves its content under the header and fades the scrim in.
func TestMobilePageTopScrimWithScroll(t *testing.T) {
	a := New(nil)
	t.Cleanup(a.Close)
	for i := 0; i < 30; i++ {
		a.conversations = append(a.conversations, storage.ConversationSummary{
			Conversation:    storage.Conversation{PeerDeviceID: fmt.Sprintf("d%d", i)},
			PeerDisplayName: fmt.Sprintf("设备%02d", i),
		})
	}
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.Advance(time.Second)
	first := visible(t, tt, "设备00")
	header := visible(t, tt, "搜索全部内容")
	if first.Y < header.Y+header.H {
		t.Fatalf("first row %v overlapped header %v at rest", first, header)
	}
	a.pageScroll.ScrollTo(0, 140)
	tt.Frame()
	tt.Frame()
	tt.Advance(time.Second)
	if a.pageScroll.Y() <= 0 {
		t.Fatalf("page did not scroll: %.1f", a.pageScroll.Y())
	}
	under := false
	for i := 0; i < 30; i++ {
		row := visible(t, tt, fmt.Sprintf("设备%02d", i))
		if row.Y < header.Y+header.H && row.Y+row.H > header.Y {
			under = true
			break
		}
	}
	if !under {
		t.Fatal("scrolled rows did not pass under the header")
	}
	if _, ok := tt.Find("搜索全部内容"); !ok {
		t.Fatal("header disappeared after scroll")
	}
}

// Scrolling content runs under the status bar and the same scrim blurs it there,
// so the top edge no longer cuts off at a solid system bar.
func TestMobileTopScrimCoversStatusBar(t *testing.T) {
	a := New(nil)
	t.Cleanup(a.Close)
	a.settings = map[string]json.RawMessage{"ui.theme": json.RawMessage(`"dark"`)}
	for i := 0; i < 30; i++ {
		a.conversations = append(a.conversations, storage.ConversationSummary{
			Conversation:    storage.Conversation{PeerDeviceID: fmt.Sprintf("d%d", i)},
			PeerDisplayName: fmt.Sprintf("设备%02d", i),
		})
	}
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.SetInsets(36, 0, 24, 10)
	tt.Advance(time.Second)
	rest := tt.Image().RGBAAt(300, 8)
	a.pageScroll.ScrollTo(0, 140)
	tt.Frame()
	tt.Frame()
	tt.Advance(time.Second)
	row := visible(t, tt, "设备00")
	if row.Y+row.H <= 0 || row.Y >= 36 {
		t.Fatalf("row %v did not scroll into the status bar", row)
	}
	if got := tt.Image().RGBAAt(300, 8); colorDelta(got, rest) == 0 {
		t.Fatal("status bar stayed a solid color after scrolling content under it")
	}
}

// The chat page uses an always-on frosted top bar instead of the scroll scrim:
// messages pass beneath it, including through the status bar area.
func TestMobileChatFrostedTopBar(t *testing.T) {
	a := New(nil)
	t.Cleanup(a.Close)
	a.settings = map[string]json.RawMessage{"ui.theme": json.RawMessage(`"dark"`)}
	a.page, a.peer = chatScreen, "work"
	a.deviceInfo = map[string]storage.Device{"work": {DeviceID: "work", DisplayName: "Work-PC", DeviceType: "desktop"}}
	a.online = map[string]bool{"work": true}
	for i := 0; i < 40; i++ {
		a.feed = append(a.feed, feedCard{Message: storage.Message{
			MsgID: fmt.Sprintf("m%d", i), MsgType: storage.MessageText,
			TextContent:    fmt.Sprintf("消息内容 %d，今天天气不错，晚上一起吃饭。", i),
			OriginDeviceID: "work", ConvID: "peer_work", CreatedAt: int64(1700000000000 + i*60000),
		}})
	}
	tt := ui.NewTester(a.view, 390, 844)
	defer tt.Close()
	tt.SetInsets(36, 0, 24, 10)
	tt.Advance(time.Second)
	rest := tt.Image().RGBAAt(300, 8)
	a.scroll.ScrollTo(0, 240)
	tt.Frame()
	tt.Frame()
	tt.Advance(time.Second)
	if a.scroll.Y() <= 0 {
		t.Fatalf("chat did not scroll: %.1f", a.scroll.Y())
	}
	if got := tt.Image().RGBAAt(300, 8); colorDelta(got, rest) == 0 {
		t.Fatal("messages scrolled under the chat bar did not show through the status bar area")
	}
	if _, ok := tt.Find("返回"); !ok {
		t.Fatal("chat header disappeared under the frosted bar")
	}
}
