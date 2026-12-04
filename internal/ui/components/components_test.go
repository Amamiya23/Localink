package components

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"localink/internal/ui/theme"
)

func TestOTPCapsuleAndOneShotToast(t *testing.T) {
	var toast Toast
	var copied string
	frames := 0
	v := ui.NewTester(func(c *ui.Context) {
		frames++
		p := theme.Resolve(theme.System, c.Theme().Dark)
		OTPCapsule(c, p, "482619", false, func(code string) {
			copied = code
			toast.Show("已复制")
		})
		toast.Draw(c, p)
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

func TestDiagnosticClassificationAndRetry(t *testing.T) {
	for _, test := range []struct {
		kind  Diagnostic
		title string
	}{{AllTimeout, "连接全部超时"}, {ConnectionRefused, "对方拒绝连接"}} {
		open, retries := true, 0
		v := ui.NewTester(func(c *ui.Context) {
			if open {
				DiagnosticModal(c, theme.Resolve(theme.Light, false), test.kind, func() { open = false }, func() { retries++ })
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
			var open, blurred bool
			var frames, pageClicks int
			v := ui.NewTester(func(c *ui.Context) {
				frames++
				c.SetTheme(p.Widgets())
				page := ui.Row(c).Fill().Background(p.BGApp)
				blurred = ModalBackdrop(c, page, p, open)
				page.Children(func() {
					ui.Column(c).Width(120).FillHeight().Background(p.Accent).Children(func() {
						Button(c, p, "打开弹窗", false, false, func() { open = true })
						Button(c, p, "底层操作", false, false, func() { pageClicks++ })
					})
				})
				if open {
					Modal(c, p, "预览", 280, func() { open = false }, func() { ui.Text(c, "示例") })
				}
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
			if open || !blurred {
				t.Fatal("Escape did not start closing the backdrop")
			}
			v.ClickAt(x, y)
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
			if frames != before || v.FramePending() {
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
	v := ui.NewTester(func(c *ui.Context) {
		frames++
		p := theme.Resolve(theme.Light, false)
		c.SetTheme(p.Widgets())
		ui.Row(c).Fill().Padding(12).Gap(8).AlignItems(ui.Start).Children(func() {
			OutlinedButton(c, p, "继续", func() { actions++ })
			IconButton(c, p, Copy, 33, "复制", false, quiet, func() { actions++ })
			FilterChip(c, p, "文件", selected, quiet, func() { selected = !selected })
			OTPCapsule(c, p, "123456", quiet, func(string) { actions++ })
		})
	}, width, height)
	for _, label := range []string{"继续", "复制", "文件", "复制验证码 123456"} {
		r, ok := v.Find(label)
		if !ok {
			t.Fatalf("missing %q", label)
		}
		x, y := r.X+r.W/2, r.Y+r.H/2
		v.Move(x, y)
		v.Advance(60 * time.Millisecond)
		v.Press(x, y)
		if !v.FramePending() {
			t.Fatalf("%q did not start press feedback", label)
		}
		v.Advance(75 * time.Millisecond)
		v.Release(x, y)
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
	if frames != before || v.FramePending() {
		t.Fatalf("control motion rebuilt %d idle frames", frames-before)
	}
}
