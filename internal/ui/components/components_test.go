package components

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/ui/theme"
)

func TestOTPCapsuleAndOneShotToast(t *testing.T) {
	var toast Toast
	var copied string
	frames := 0
	v := ui.NewTester(func() {
		c := ui.Current()
		frames++
		p := theme.Resolve(theme.System, c.Theme().Dark)
		OTPCapsule(p, "482619", false, func(code string) {
			copied = code
			toast.Show("已复制")
		})
		toast.Draw(p)
	}, 440, 300)
	if err := v.Click("复制验证码 482619"); err != nil {
		t.Fatal(err)
	}
	if copied != "482619" || !v.HasText("已复制") {
		t.Fatal("OTP action did not copy or show feedback")
	}
	v.Advance(1800 * time.Millisecond)
	if v.HasText("已复制") {
		t.Fatal("toast did not expire")
	}
	v.Advance(200 * time.Millisecond)
	before := frames
	v.Advance(2 * time.Second)
	if frames != before {
		t.Fatalf("toast scheduled %d additional frames", frames-before)
	}
}

func TestToastReplacementRestartsExpiry(t *testing.T) {
	var toast Toast
	v := ui.NewTester(func() {
		p := theme.Resolve(theme.Light, false)
		Button(p, "复制", false, false, func() { toast.Show("已复制") })
		toast.Draw(p)
	}, 440, 300)
	for range 2 {
		if err := v.Click("复制"); err != nil {
			t.Fatal(err)
		}
		v.Advance(time.Second)
	}
	if !v.HasText("已复制") {
		t.Fatal("first timer dismissed the second toast")
	}
	v.Advance(time.Second)
	if v.HasText("已复制") {
		t.Fatal("replacement toast did not expire")
	}
}

func TestLightboxZoomAndNavigation(t *testing.T) {
	var box Lightbox
	box.Open([]Photo{{ID: "1", Name: "第一张"}, {ID: "2", Name: "第二张"}}, 0)
	loads := 0
	v := ui.NewTester(func() {
		box.Draw(PhotoActions{Image: func(Photo) PhotoFrame { loads++; return PhotoFrame{Status: "预览"} }})
	}, 640, 480)
	point := ui.Point{X: 320, Y: 240}
	v.Pinch(point, 2)
	v.Pinch(point, 1.5)
	if !v.HasText("1 / 2") || !v.HasText("300%") || loads != 1 {
		t.Fatalf("zoom %v, image loads %d", box.Zoom, loads)
	}
	v.Key(0, ui.KeyRight)
	if !v.HasText("第二张") || !v.HasText("2 / 2") || !v.HasText("100%") {
		t.Fatal("navigation did not reset zoom")
	}
	v.Key(0, ui.KeyEscape)
	if box.Active() || v.HasText("第二张") {
		t.Fatal("preview still open")
	}
}

func TestDiagnosticClassificationAndRetry(t *testing.T) {
	for _, test := range []struct {
		kind  Diagnostic
		title string
	}{{AllTimeout, "连接全部超时"}, {ConnectionRefused, "对方拒绝连接"}} {
		open, retries := true, 0
		v := ui.NewTester(func() {
			if open {
				DiagnosticModal(theme.Resolve(theme.Light, false), test.kind, func() { open = false }, func() { retries++ })
			}
		}, 800, 580)
		if !v.HasText(test.title) {
			t.Fatalf("missing diagnosis %q", test.title)
		}
		if err := v.Click("重试"); err != nil {
			t.Fatal(err)
		}
		if retries != 1 {
			t.Fatal("retry callback did not run")
		}
		v.Key(0, ui.KeyEscape)
		if open {
			t.Fatal("Escape did not dismiss diagnosis")
		}
	}
}

func TestModalBackdropPixelsAndFocus(t *testing.T) {
	for _, mode := range []string{theme.Light, theme.Dark} {
		t.Run(mode, func(t *testing.T) {
			p := theme.Resolve(mode, false)
			open := ui.NewSignal(false)
			var blurred bool
			var frames, pageClicks int
			v := ui.NewTester(func() {
				c := ui.Current()
				frames++
				c.SetTheme(p.Widgets())
				page := ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.BGApp))
				BindBackdrop(page, p, open.Get, func(b bool) { blurred = b })
				page.Children(func() {
					ui.Column().Style(s.Width(120), s.Height(s.Fill), s.Background(p.Accent)).Children(func() {
						Button(p, "打开弹窗", false, false, func() { open.Set(true) })
						Button(p, "底层操作", false, false, func() { pageClicks++ })
					})
				})
				ui.Dynamic(func() {
					if open.Get() {
						Modal(p, "预览", 280, func() { open.Set(false) }, func() { ui.Text("示例") })
					}
				})
			}, 800, 580)
			pageAction, ok := v.Find("底层操作")
			if !ok {
				t.Fatal("missing background action")
			}
			x, y := pageAction.X+pageAction.W/2, pageAction.Y+pageAction.H/2
			pixel := func(x int) uint8 { return v.Image().RGBAAt(x, 290).R }
			initial := pixel(119)
			if blurred || initial != pixel(80) {
				t.Fatal("the page is blurred before opening a modal")
			}
			if err := v.Click("打开弹窗"); err != nil {
				t.Fatal(err)
			}
			v.Advance(90 * time.Millisecond)
			if !blurred || pixel(119) == pixel(80) || v.Focused("打开弹窗") {
				t.Fatal("dialog entry did not blur the edge and scope the focus")
			}
			v.Advance(150 * time.Millisecond)
			if px := v.Image().RGBAAt(530, 290); px.R != p.BGSurface.R || px.G != p.BGSurface.G || px.B != p.BGSurface.B {
				t.Fatalf("modal panel was tinted or blurred: %v", px)
			}
			v.Key(0, ui.KeyEscape)
			if open.Get() || !blurred {
				t.Fatal("Escape did not start closing the backdrop")
			}
			v.ClickAt(ui.Point{X: x, Y: y})
			if pageClicks != 0 {
				t.Fatal("click reached the page during the modal exit")
			}
			v.Advance(220 * time.Millisecond)
			if blurred || pixel(119) != initial || !v.Focused("打开弹窗") {
				t.Fatalf("closing did not restore the page and its focus: blurred %v, focused %v", blurred, v.Focused("打开弹窗"))
			}
			v.Advance(250 * time.Millisecond)
			before := frames
			v.Advance(2 * time.Second)
			if frames != before || v.FrameRequested() {
				t.Fatalf("closed dialog rebuilt %d frames", frames-before)
			}

			v.SetPreferences(ui.Preferences{ReduceMotion: true})
			if err := v.Click("打开弹窗"); err != nil {
				t.Fatal(err)
			}
			if !blurred {
				t.Fatal("reduced motion did not immediately apply blur")
			}
			v.Key(0, ui.KeyEscape)
			if blurred {
				t.Fatal("reduced motion did not immediately remove blur")
			}
		})
	}
}

func TestControlMotionSettles(t *testing.T) {
	const width, height = 420, 180
	var frames, actions int
	var quiet, selected bool
	v := ui.NewTester(func() {
		c := ui.Current()
		frames++
		p := theme.Resolve(theme.Light, false)
		c.SetTheme(p.Widgets())
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(12), s.Gap(8), s.Align(s.Start)).Children(func() {
			OutlinedButton(p, "继续", func() { actions++ })
			IconButton(p, Copy, 33, "复制", false, quiet, func() { actions++ })
			FilterChip(p, "文件", selected, quiet, func() { selected = !selected })
			OTPCapsule(p, "123456", quiet, func(string) { actions++ })
		})
	}, width, height)
	for _, label := range []string{"继续", "复制", "文件", "复制验证码 123456"} {
		r, ok := v.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		x, y := r.X+r.W/2, r.Y+r.H/2
		if err := v.Hover(label); err != nil {
			t.Fatal(err)
		}
		v.Advance(60 * time.Millisecond)
		v.Press(ui.Point{X: x, Y: y}, 0)
		if !v.Animating() {
			t.Fatalf("%q did not start press feedback", label)
		}
		v.Advance(75 * time.Millisecond)
		v.Release(ui.Point{X: x, Y: y})
		v.Advance(400 * time.Millisecond)
	}
	if actions != 3 || !selected {
		t.Fatalf("controls did not activate after the press: %d actions, selected %v", actions, selected)
	}
	quiet = true
	v.Frame()
	v.Advance(220 * time.Millisecond)
	before := frames
	v.Advance(2 * time.Second)
	if frames != before || v.FrameRequested() {
		t.Fatalf("control motion rebuilt %d idle frames", frames-before)
	}
}
