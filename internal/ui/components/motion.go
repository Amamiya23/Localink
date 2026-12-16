package components

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/ui/theme"
	"math"
	"time"
)

// BindScrollQuiet suppresses hover while rows move under a stationary pointer.
// ScrollState.Scrolling only tracks animated ScrollTo calls.
func BindScrollQuiet(scroll *ui.ScrollState, quiet *ui.Signal[bool]) {
	c := ui.Current()
	lastY := ui.Untrack(scroll.Y)
	var cancel func()
	const delay = 160 * time.Millisecond
	var until time.Time
	var resume func()
	resume = func() {
		if remaining := until.Sub(c.Now()); remaining > 0 {
			cancel = c.After(remaining, resume)
			return
		}
		cancel = nil
		quiet.Set(false)
	}
	ui.Watch(scroll.Y, func(y, _ float32) {
		if math.Abs(float64(y-lastY)) <= .5 {
			return
		}
		lastY = y
		until = c.Now().Add(delay)
		if cancel == nil {
			quiet.Set(true)
			cancel = c.After(delay, resume)
		}
	})
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
			quiet.Set(false)
		}
	})
}

var ChatFollow = ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut}

// SameSnapshot is for feeds that publish a fresh slice on each load.
func SameSnapshot[T any](a, b []T) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

var controlMotion = ui.Animate(&ui.Transition{
	Animation: ui.Animation{Duration: 110 * time.Millisecond, Ease: ui.EaseOut},
	Colors:    true, Pose: true,
})

var ControlColors = ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 130 * time.Millisecond}, Colors: true})

func ControlFeedback(e ui.Element, bg, hover, pressed s.Color, quiet bool, pressScale float32) ui.Element {
	if quiet {
		hover = bg
	}
	return e.Style(controlMotion, s.Background(bg), s.Hover(s.Background(hover)),
		s.Pressed(s.Background(pressed), s.Scale(pressScale)),
		s.Disabled(s.Background(bg), s.Scale(1), s.Opacity(.48)))
}

// FieldFrame also covers composite fields with an embedded search or send action.
func FieldFrame(p theme.Palette) s.Attr {
	return s.Of(controlMotion, s.BorderWidth(1), s.BorderColor(p.BorderSubtle),
		s.Background(p.BGSidebar), s.Hover(s.BorderColor(p.ControlBorder)),
		s.FocusWithin(s.BorderColor(p.BlueFocus), s.Background(p.BGSurface)))
}

func Field(p theme.Palette) s.Attr {
	return s.Of(FieldFrame(p), s.Padding(0, 10), s.Radius(8), s.TextColor(p.TextPrimary),
		s.Focused(s.BorderColor(p.BlueFocus), s.Background(p.BGSurface)))
}

var thumbMotion = ui.Animate(&ui.Transition{
	Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 240 * time.Millisecond, Bounce: .14}}, Pose: true,
})

func Switch(p theme.Palette, key, label string, on *ui.Signal[bool]) ui.Element {
	return ui.SwitchBase(on).Key(key).Label("切换"+label).Group().FocusRingColor(p.BlueFocus).
		Style(s.Width(44), s.Height(44), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(10), s.Disabled(s.Opacity(.48))).
		Children(func() {
			ui.Row().Style(s.Width(38), s.Height(22), s.Padding(2), s.Radius(11),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond, Oklab: true}, Colors: true}),
				s.Background(p.SwitchOff), s.GroupHover(s.Background(p.SwitchOffHover)),
				s.When(on, s.Background(p.GreenSolid), s.GroupHover(s.Background(p.GreenHover)))).Children(func() {
				ui.Box().Style(s.Width(18), s.Height(18), s.Radius(9), s.Background(p.SwitchThumbOff), s.When(on, s.Background(p.Paper)),
					s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: p.Shadow}), thumbMotion, s.When(on, s.X(16)), s.GroupPressed(s.Scale(.94)))
			})
		})
}

func outlined(e ui.Element, p theme.Palette, quiet bool) ui.Element {
	return e.Style(controlBorder(p.BorderSubtle, p.ControlBorder, quiet))
}

func controlBorder(base, active s.Color, quiet bool) s.Attr {
	hover := active
	if quiet {
		hover = base
	}
	return s.Of(s.BorderWidth(1), s.BorderColor(base), s.Hover(s.BorderColor(hover)), s.Pressed(s.BorderColor(active)))
}

func overlayMotion(in, out time.Duration, y, scale float32, flip bool) s.Attr {
	pose := s.Pose(s.Transform{Y: y, Scale: scale})
	return s.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: in * time.Millisecond, Ease: ui.EaseOut}, ExitDuration: out * time.Millisecond, Position: true, Pose: true, Opacity: true, Flip: flip}),
		s.Enter(pose, s.Opacity(0)), s.Exit(pose, s.Opacity(0)))
}

var dialogTransition = overlayMotion(180, 140, 8, .96, false)
var toastTransition = overlayMotion(190, 150, 6, 1, false)
var RevealTransition = s.Of(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond}, ExitDuration: 120 * time.Millisecond, Height: true, Opacity: true}),
	s.Enter(s.Collapse(true), s.Opacity(0)), s.Exit(s.Collapse(true), s.Opacity(0)))

func MenuButtonMotion(p theme.Palette) ui.PopoverMenuButtonOptions {
	return ui.PopoverMenuButtonOptions{Panel: s.Of(s.Background(p.BGSurface), s.BorderWidth(1), s.BorderColor(p.BorderStrong), s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: p.Shadow}), overlayMotion(155, 110, -5, .98, true))}
}
