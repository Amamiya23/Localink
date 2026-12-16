package desktop

import (
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"localink/internal/ui/theme"
)

func TestSidebarMaterial(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		t.Skip("no native sidebar material")
	}
	e := testEngine(t, "Material")
	a := testApp(t, e)
	if err := e.SetSetting(t.Context(), sidebarMaterialKey, "invalid"); err == nil {
		t.Fatal("invalid material saved")
	}
	if a.sidebarMaterial().native != materialChoices[0].native {
		t.Fatal("unexpected default material")
	}
	v := ui.NewTester(a.view, 960, 700)
	p := theme.Resolve(theme.Light, false)
	sample := func() uint8 { return v.Image().RGBAAt(40, 350).A }
	if sample() != 255 {
		t.Fatal("unsupported backdrop left sidebar transparent")
	}
	v.SetVibrancy(true)
	if sample() != 0 || v.Image().RGBAAt(230, 350).A != 255 {
		t.Fatalf("material should show only behind sidebar: %v, %v", v.Image().RGBAAt(40, 350), v.Image().RGBAAt(230, 350))
	}
	var applied []mygo.Vibrancy
	a.setVibrancy = func(m mygo.Vibrancy) { applied = append(applied, m) }
	click(t, v, "设置")
	v.Advance(time.Second)
	appearance := mustVisible(t, v, "切换外观")
	material := mustVisible(t, v, "切换侧边栏材质")
	if appearance.X != material.X || appearance.W != material.W {
		t.Fatalf("segment groups misaligned: %+v vs %+v", appearance, material)
	}
	choose := func(label string) {
		click(t, v, label)
		v.Advance(time.Second)
		// The old opaque selection completely hid the wallpaper tint.
		r := mustVisible(t, v, "设置")
		alpha := v.Image().RGBAAt(int(r.X+r.W-16), int(r.Center().Y)).A
		if label != "纯色" && (alpha == 0 || alpha == 255) {
			t.Fatalf("%s selection alpha = %d", label, alpha)
		}
	}
	choose("纯色")
	if sample() != 255 || len(applied) != 1 || applied[0] != mygo.VibrancyNone {
		t.Fatalf("solid material: %v", applied)
	}
	b := testApp(t, e)
	if b.sidebarMaterial().native != mygo.VibrancyNone {
		t.Fatal("solid preference not restored")
	}
	if runtime.GOOS == "windows" {
		choose("Acrylic")
		if applied[len(applied)-1] != mygo.VibrancyAcrylic {
			t.Fatal("no acrylic")
		}
	}
	choose(materialChoices[0].label)
	if sample() != 0 || applied[len(applied)-1] != materialChoices[0].native {
		t.Fatalf("material not restored: %v", applied)
	}
	v.SetVibrancy(false)
	if got := v.Image().RGBAAt(40, 350); got.R != p.BGSidebar.R {
		t.Fatalf("fallback: %v", got)
	}
}

// Changing targets must move the hover surface without moving the buttons.
// The old title-bar menu always targeted the open conversation.
func TestSidebarDeviceContextMenu(t *testing.T) {
	left, _, peer := testPair(t)
	a := testApp(t, left)
	a.navigate(peer, "")
	other := a.devices[0]
	other.DeviceID, other.DisplayName = "other-device-id", "另一台设备"
	a.devices = append(a.devices, other)
	v := ui.NewTester(a.view, 960, 700)
	if err := v.RightClick(other.DisplayName); err != nil {
		t.Fatal(err)
	}
	v.Advance(time.Second)
	click(t, v, "设备详情")
	v.Advance(time.Second)
	has(t, v, other.DeviceID)
	if a.page != peer {
		t.Fatal("right click switched conversations")
	}
}

func TestSidebarAndFilterHover(t *testing.T) {
	left, _, _ := testPair(t)
	a := testApp(t, left)
	v := ui.NewTester(a.view, 960, 700)
	v.Advance(time.Second)
	p := theme.Resolve(theme.Light, false)
	hover := func(label string) {
		if err := v.Hover(label); err != nil {
			t.Fatal(err)
		}
	}
	hover("对端 B")
	v.Advance(time.Second)
	r := mustVisible(t, v, "对端 B")
	sample := func() uint8 { return v.Image().RGBAAt(int(r.X+r.W-30), int(r.Center().Y)).R }
	if sample() >= p.BGSidebar.R {
		t.Fatalf("missing sidebar highlight: %d", sample())
	}
	hover("设置")
	if !v.Animating() {
		t.Fatal("sidebar hover jumped")
	}
	v.Advance(time.Second)
	if sample() != p.BGSidebar.R || v.Animating() {
		t.Fatal("sidebar highlight did not settle")
	}
	hover("文本")
	v.Advance(time.Second)
	hover("图片")
	link := mustVisible(t, v, "链接")
	for range 20 {
		if v.Image().RGBAAt(int(link.X+link.W-8), int(link.Center().Y)).R == p.BGActive.R {
			break
		}
		v.Advance(10 * time.Millisecond)
	}
	if v.Image().RGBAAt(int(link.X+link.W-8), int(link.Center().Y)).R != p.BGActive.R {
		t.Fatal("filter highlight missed intermediate chip")
	}
	click(t, v, "图片")
	if a.feed().filter != imageContent {
		t.Fatal("filter click intercepted")
	}
}
