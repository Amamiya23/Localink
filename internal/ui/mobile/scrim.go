package mobile

import (
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/ui/theme"
)

const (
	mobileHeaderHeight float32 = 54
	mobileRootTop      float32 = 6
	mobileSidePadding  float32 = 16
	mobileBottomGap    float32 = 8
	mobileSearchHeight float32 = 44
	mobileFilterHeight float32 = 48

	mobileStatusScrimFeather float32 = 32
	mobileStatusScrimFade    float32 = 44
	mobileStatusScrimTint    float32 = .16
)

func mobileStatusScrimHeight(safeTop, band float32) float32 {
	return contentTopInset(safeTop, band) + mobileStatusScrimFeather
}

// contentTopInset is the distance from the window's top edge to the start of
// a page's content, below the status area and the fixed top band.
func contentTopInset(safeTop, band float32) float32 {
	return safeTop + mobileRootTop + band
}

func mobileStatusScrimOpacity(scrollY float32) float32 {
	return smoothstep(0, mobileStatusScrimFade, scrollY)
}

// mobileStatusScrim is the masked blur across the top edge: the page's own
// color at 16% over content blurred by 8 and faded to nothing below the top
// band. It stays off at rest and eases in as the page scrolls under its
// header, so the untouched header stays crisp.
func (a *App) mobileStatusScrim(p theme.Palette, scroll *ui.ScrollState, band func() float32) ui.Element {
	bg := p.Canvas()
	safe := ui.Current().SafeArea()
	edge := ui.Box().Key("mobile-status-scrim").PassThrough(true).Style(
		s.Position(s.Absolute), s.Top(0),
		s.Left(func() float32 { return -(mobileSidePadding + safe.Get().Left) }),
		s.Right(func() float32 { return -(mobileSidePadding + safe.Get().Right) }),
		s.Dynamic(func() s.Attr { return s.Height(mobileStatusScrimHeight(safe.Get().Top, band())) }),
		ui.LiveOpacity(func() float32 { return mobileStatusScrimOpacity(scroll.Y()) }),
	).Material(glass.Blur{
		Radius: 8,
		Mask:   &ui.LinearGradient{From: s.Hex("#000000"), To: s.Transparent, Angle: 180},
	}).Draw(func(p *ui.Painter, r ui.Rect) {
		p.FillGradient(r, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{Color: bg.Alpha(mobileStatusScrimTint), At: 0},
			{Color: bg.Alpha(mobileStatusScrimTint * .75), At: .25},
			{Color: bg.Alpha(mobileStatusScrimTint * .5), At: .5},
			{Color: bg.Alpha(mobileStatusScrimTint * .25), At: .75},
			{Color: bg.Alpha(0), At: 1},
		}}, 0)
	})
	return edge
}

// topLayer keeps the fixed header controls mounted above the scrolling
// content while letting drags in the empty gaps reach the page underneath.
func topLayer(body func()) ui.Element {
	safe := ui.Current().SafeArea()
	return ui.Column().PassThrough(true).Style(
		s.Position(s.Absolute), s.Top(func() float32 { return safe.Get().Top + mobileRootTop }),
		s.Left(0), s.Right(0), s.Align(s.Stretch),
	).Children(body)
}

func headerBand(searchOpen bool) float32 {
	if searchOpen {
		return mobileHeaderHeight + mobileSearchHeight
	}
	return mobileHeaderHeight
}

func listBand(searchOpen, filterVisible bool) float32 {
	band := headerBand(searchOpen)
	if filterVisible {
		band += mobileFilterHeight
	}
	return band
}

// chatTopBar is the chat page's frosted navigation bar: the status bar and
// header sit on one always-on blurred surface, while message bubbles scroll
// beneath its hairline edge instead of fading through a scroll scrim.
func (a *App) chatTopBar(p theme.Palette, band func() float32) ui.Element {
	bg := p.Canvas()
	safe := ui.Current().SafeArea()
	bar := ui.Box().PassThrough(true).Style(
		s.Position(s.Absolute), s.Top(0),
		s.Left(func() float32 { return -(mobileSidePadding + safe.Get().Left) }),
		s.Right(func() float32 { return -(mobileSidePadding + safe.Get().Right) }),
		s.Dynamic(func() s.Attr { return s.Height(contentTopInset(safe.Get().Top, band())) }),
	).Material(glass.Blur{Radius: 18}).Draw(func(pr *ui.Painter, r ui.Rect) {
		if pr.Preferences().ReduceTransparency {
			pr.Fill(r, bg, 0)
		} else {
			pr.Fill(r, bg.Alpha(.72), 0)
		}
		pr.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, p.Divider, 0)
	})
	return bar
}
