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
	ui.Watch(scroll.Y, func(y, _ float32) {
		if math.Abs(float64(y-lastY)) <= .5 {
			return
		}
		lastY = y
		quiet.Set(true)
		if cancel != nil {
			cancel()
		}
		cancel = c.After(160*time.Millisecond, func() { quiet.Set(false) })
	})
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
			quiet.Set(false)
		}
	})
}

var controlMotion = ui.Animate(&ui.Transition{
	Animation: ui.Animation{Duration: 110 * time.Millisecond, Ease: ui.EaseOut},
	Colors:    true, Pose: true,
})

func ControlFeedback(e ui.Element, bg, hover, pressed s.Color, quiet bool, pressScale float32) ui.Element {
	if quiet {
		hover = bg
	}
	return e.Style(controlMotion, s.Background(bg), s.Hover(s.Background(hover)), s.Pressed(s.Background(pressed), s.Scale(pressScale)))
}

func outlined(e ui.Element, p theme.Palette, quiet bool) ui.Element {
	return e.Style(controlBorder(p.Divider, p.BorderStrong, quiet))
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
	return ui.PopoverMenuButtonOptions{Panel: s.Of(s.Background(p.BGSurface), s.BorderWidth(1), s.BorderColor(p.BorderStrong), s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: p.Shadow}), overlayMotion(140, 100, -4, .97, true))}
}
