package mobile

import (
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/ui/theme"
)

const (
	dockMaterialKey     = "mobile.dock_material"
	dockMaterialLiquid  = "liquid"
	dockMaterialFrosted = "frosted"

	// Keep the press nearly as restrained as AppKit's control. The glassy
	// read comes from refraction and surface highlights, not a button pop.
	mobileDockPressGrowX    float32 = 1.3
	mobileDockPressGrowY    float32 = .55
	mobileDockIconPress     float32 = .06
	mobileDockTravelStretch float32 = .05
	mobileDockTravelSpeed   float32 = 450
)

var (
	mobileDockLensMotion  = ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond, Bounce: .10}}
	mobileDockPressMotion = ui.Animation{Spring: ui.SpringOptions{Duration: 240 * time.Millisecond, Bounce: .04}}
	mobileDockGlassMotion = ui.Animation{Duration: 140 * time.Millisecond, Ease: ui.EaseOut}

	dockMaterialOptions = []struct{ id, label string }{
		{dockMaterialLiquid, "液态玻璃"},
		{dockMaterialFrosted, "磨砂玻璃"},
	}

	dockAlpha = [...]float32{.05, .1, .15, .2, .3, .4, .5, .6, .7, .8, .9, .95}
)

func dockWhite(step int) s.Color {
	return s.Hex("#ffffff").Alpha(dockAlpha[step-1])
}

func (a *App) dockMaterial() string {
	if setting[string](a, dockMaterialKey) == dockMaterialFrosted {
		return dockMaterialFrosted
	}
	return dockMaterialLiquid
}

// mobileLiquidLensMaterial draws the clear traveling lens above the tabs.
// MyGo's glass shader samples the buttons and icons painted below it. The
// press light rings the touch point instead of washing the icon at its centre.
type mobileLiquidLensMaterial struct {
	press  float32
	travel float32
	light  ui.Point
	dark   bool
}

func (m mobileLiquidLensMaterial) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	k := clamp01(m.press)
	motion := min(abs32(m.travel), 1)
	glass.Paint(p, box, radii[0], glass.Glass{Style: glass.Clear})
	if p.Preferences().ReduceTransparency || k <= 0 && motion <= .01 {
		return
	}
	shine := max(k, motion)
	top := dockWhite(5)
	bottom := dockWhite(4)
	if m.dark {
		top = dockWhite(6)
		bottom = dockWhite(5)
	}
	p.FillGradient(box, ui.LinearGradient{
		Angle: 180,
		Stops: []ui.GradientStop{
			{Color: top.Alpha(.12*k + .04*motion), At: 0},
			{Color: s.Transparent, At: .36},
			{Color: s.Transparent, At: .84},
			{Color: bottom.Alpha(.05*k + .02*motion), At: 1},
		},
	}, radii[0])
	if k > .01 {
		light := ui.Point{X: min(.86, max(.14, m.light.X)), Y: min(.86, max(.14, m.light.Y))}
		p.FillRadialGradient(box, ui.RadialGradient{
			Center: light,
			Radius: max(box.W, box.H) * (.54 + .34*(1-k)),
			Stops: []ui.GradientStop{
				{Color: dockWhite(7).Alpha(.08 * k), At: 0},
				{Color: dockWhite(8).Alpha(.12 * k), At: .36},
				{Color: dockWhite(8).Alpha(.56 * k), At: .62},
				{Color: dockWhite(6).Alpha(.16 * k), At: .80},
				{Color: s.Transparent, At: 1},
			},
		}, radii[0])
	}
	p.Border(box, dockWhite(7).Alpha(.08+.22*shine), 1, radii[0])
}

func mobileDockRestTint(p theme.Palette) s.Color {
	return p.AccentSoft
}

func mobileDockBorder(p theme.Palette) s.Color {
	if p.Widgets().Dark {
		return p.BorderSubtle.Alpha(.92)
	}
	return p.BorderSubtle.Alpha(.86)
}

func dockPressPoint(ev ui.PointerEvent, index int, width, height float32) ui.Point {
	w, h := max(width, 1), max(height, 1)
	return ui.Point{
		X: clamp01((float32(index)*w + ev.X) / (w * float32(len(dockTabs)))),
		Y: clamp01(ev.Y / h),
	}
}

// dockLensLight maps the track-anchored press point into the current lens
// pose so the light stays under the finger while the lens arrives.
func dockLensLight(track ui.Point, at, press, travel, width, height float32) ui.Point {
	stretch := abs32(travel) * mobileDockTravelStretch
	scaleX := 1 + 2*mobileDockPressGrowX/max(width, 1)*press + stretch
	scaleY := 1 + 2*mobileDockPressGrowY/max(height, 1)*press - stretch*.32
	x := .5 + (track.X*float32(len(dockTabs))-(at+.5))/max(scaleX, .01)
	y := .5 + (track.Y-.5)/max(scaleY, .01)
	return ui.Point{X: min(.86, max(.14, x)), Y: min(.86, max(.14, y))}
}

func clamp01(v float32) float32 { return max(0, min(v, 1)) }

func clamp1(v float32) float32 { return max(-1, min(v, 1)) }

func abs32(v float32) float32 { return max(v, -v) }

func lerp(a, b, t float32) float32 { return a + (b-a)*t }

func b2f(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

func smoothstep(edge0, edge1, x float32) float32 {
	t := clamp01((x - edge0) / max(edge1-edge0, 1e-6))
	return t * t * (3 - 2*t)
}
