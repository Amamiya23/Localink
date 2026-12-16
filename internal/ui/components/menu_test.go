package components

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/ui/theme"
)

func crossesRow(v *ui.Tester, sample func() uint8, want uint8) bool {
	for range 20 {
		if sample() == want {
			return true
		}
		v.Advance(10 * time.Millisecond)
	}
	return false
}

// The panel used to inherit the trigger width and truncate longer choices.
func TestSelectMenuWidth(t *testing.T) {
	p := theme.Resolve(theme.Light, false)
	value := ui.NewSignal("不限")
	label := "10 GB"
	v := ui.NewTester(func() {
		ui.Current().SetTheme(p.Widgets())
		ui.Row().Style(s.Width(s.Fill), s.Padding(16), s.Justify(s.End)).Children(func() {
			SettingsSelect(p, value.Get, "上限", 96, func() []Action {
				return []Action{{Label: "不限"}, {Label: "1 GB"}, {Label: "5 GB"}, {Label: label, Run: func() { value.Set(label) }}, {Label: "自定义…"}}
			})
		})
	}, 400, 300)
	button, _ := v.Find("上限")
	open := func() ui.Rect {
		t.Helper()
		if err := v.Click("上限"); err != nil {
			t.Fatal(err)
		}
		v.Advance(250 * time.Millisecond)
		row, ok := v.Find(label)
		if !ok || row.W+10 < button.W || row.X+row.W != button.X+button.W-5 {
			t.Fatalf("menu should extend left from the button: button=%+v row=%+v", button, row)
		}
		return row
	}
	short := open()
	// A 160 DIP minimum left a large gap beside short numeric presets.
	t.Logf("trigger %.0f DIP, preset panel %.0f DIP", button.W, short.W+10)
	if short.W+10 > button.W+24 {
		t.Fatalf("short choices left excessive space: %+v", short)
	}
	if err := v.Click(label); err != nil {
		t.Fatal(err)
	}
	v.Advance(250 * time.Millisecond)
	if current, _ := v.Find("上限"); current != button || value.Peek() != label {
		t.Fatalf("selection moved the trigger: %+v -> %+v", button, current)
	}
	label = "这是一台名称非常长的设备用于检查菜单最大宽度"
	long := open()
	if long.W <= short.W || long.W > 280 {
		t.Fatalf("unexpected menu widths: %v -> %v", short.W, long.W)
	}
}

// The selected option used to retain a second background when hovering another row.
func TestSelectSlidingHighlight(t *testing.T) {
	for _, mode := range []string{theme.Light, theme.Dark} {
		t.Run(mode, func(t *testing.T) { testSelectSlidingHighlight(t, theme.Resolve(mode, false)) })
	}
}

func testSelectSlidingHighlight(t *testing.T, p theme.Palette) {
	picked := 1
	v := ui.NewTester(func() {
		ui.Current().SetTheme(p.Widgets())
		Select(p, func() string { return "当前" }, "选择", 180, func() ([]Action, int) {
			return []Action{{Label: "上"}, {Label: "中"}, {Label: "下", Run: func() { picked = 2 }}}, picked
		})
	}, 360, 260)
	if err := v.Click("选择"); err != nil {
		t.Fatal(err)
	}
	v.Advance(250 * time.Millisecond)
	if err := v.Hover("上"); err != nil {
		t.Fatal(err)
	}
	v.Advance(time.Second)
	r, ok := v.Find("中")
	if !ok {
		t.Fatal("missing selected row")
	}
	sample := func() uint8 { return v.Image().RGBAAt(int(r.Center().X), int(r.Center().Y)).R }
	before := sample()
	if err := v.Hover("下"); err != nil {
		t.Fatal(err)
	}
	if before != p.BGSurface.R || !crossesRow(v, sample, p.BGHover.R) || picked != 1 {
		t.Fatalf("selected row during hover: %d -> %d, picked %d", before, sample(), picked)
	}
	if err := v.Click("下"); err != nil || picked != 2 {
		t.Fatalf("selection in flight: %v, picked %d", err, picked)
	}
}

// Independent fades used to skip the middle row when moving across two commands.
func TestActionMenuHighlight(t *testing.T) {
	for _, mode := range []string{theme.Light, theme.Dark} {
		p := theme.Resolve(mode, false)
		var picked string
		v := ui.NewTester(func() {
			ui.Current().SetTheme(p.Widgets())
			ui.Box().Label("图片").Style(s.Width(100), s.Height(80)).PopoverMenu(Actions([]Action{
				{Label: "灯箱预览"},
				{Label: "复制图片", Run: func() { picked = "copy" }},
				{Label: "在文件夹中显示"},
				{Label: "仅本机隐藏", Disabled: true},
			}))
		}, 360, 260)
		if err := v.RightClick("图片"); err != nil {
			t.Fatal(err)
		}
		hover := func(label string) {
			if err := v.Hover(label); err != nil {
				t.Fatal(err)
			}
		}
		hover("灯箱预览")
		v.Advance(200 * time.Millisecond)
		r, ok := v.Find("复制图片")
		if !ok {
			t.Fatal("missing menu item")
		}
		sample := func() uint8 { return v.Image().RGBAAt(int(r.X+r.W-14), int(r.Center().Y)).R }
		before := sample()
		hover("在文件夹中显示")
		crossed := crossesRow(v, sample, p.BGActive.R)
		v.Advance(time.Second)
		after := sample()
		if before != p.BGSidebar.R || !crossed || after != before || v.Animating() {
			t.Errorf("%s highlight did not travel through middle row: %d -> %d, crossed=%v", mode, before, after, crossed)
		}
		hover("灯箱预览")
		hover("复制图片")
		if err := v.Click("复制图片"); err != nil || picked != "copy" {
			t.Fatalf("rapid selection: %v %s", err, picked)
		}
		v.SetPreferences(ui.Preferences{ReduceMotion: true})
		if err := v.RightClick("图片"); err != nil {
			t.Fatal(err)
		}
		hover("灯箱预览")
		v.Key(0, ui.KeyDown)
		if sample() != p.BGActive.R || v.Animating() {
			t.Fatal("keyboard highlight did not honor reduced motion")
		}
	}
}
