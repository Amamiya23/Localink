package components

import (
	"time"

	"github.com/egoist/mygo/ui"
	"localink/internal/ui/theme"
)

var controlColorMotion = ui.Animation{Duration: 110 * time.Millisecond, Ease: ui.EaseOut}

var pressMotion = func() ui.Animation {
	motion := ui.Snappy
	motion.Spring.Duration = 180 * time.Millisecond
	return motion
}()

// ControlFeedback preserves the selected fill supplied by the caller while
// scroll suppression removes hover. A press takes priority over both.
func ControlFeedback(e ui.Element, bg, hover, pressed ui.Color, quiet bool, pressScale float32) ui.Element {
	pose := ui.Pose{}
	switch {
	case e.Pressed():
		bg, pose.Scale = pressed, pressScale
	case !quiet && e.Hovered():
		bg = hover
	}
	return e.Background(e.AnimateColor("fill", bg, controlColorMotion)).AnimatePose(pose, pressMotion)
}

func outlined(e ui.Element, p theme.Palette, quiet bool) ui.Element {
	border := p.Divider
	if e.Pressed() || (!quiet && e.Hovered()) {
		border = p.BorderStrong
	}
	return e.Border(1, e.AnimateColor("border", border, controlColorMotion))
}

var dialogTransition = ui.ElementTransition{
	Duration: 180 * time.Millisecond, ExitDuration: 140 * time.Millisecond,
	Position: true,
	Enter:    &ui.Motion{Y: 8, Scale: .96, Opacity: .08}, Exit: &ui.Motion{Y: 8, Scale: .96},
}

var toastTransition = ui.ElementTransition{
	Duration: 190 * time.Millisecond, ExitDuration: 150 * time.Millisecond,
	Position: true,
	Enter:    &ui.Motion{Y: 6}, Exit: &ui.Motion{Y: 6},
}

var RevealTransition = ui.ElementTransition{
	Duration: 160 * time.Millisecond, ExitDuration: 120 * time.Millisecond,
	Height: true,
	Enter:  &ui.Motion{Collapse: true, Opacity: 0}, Exit: &ui.Motion{Collapse: true, Opacity: 0},
}

func MenuMotion(p theme.Palette) ui.PopoverMenuOptions {
	return ui.PopoverMenuOptions{Panel: func(panel ui.Element) {
		motion := ui.ElementTransition{
			Duration: 140 * time.Millisecond, ExitDuration: 100 * time.Millisecond,
			Position: true,
			Enter:    &ui.Motion{Y: -4, Scale: .97, Flip: true},
			Exit:     &ui.Motion{Y: -4, Scale: .97, Flip: true},
		}
		panel.Background(p.BGSurface).Border(1, p.BorderStrong).NoShadow().
			Shadow(0, 6, 20, 0, p.Shadow).Transition(motion)
	}}
}

func MenuButtonMotion(p theme.Palette) ui.PopoverMenuButtonOptions {
	return ui.PopoverMenuButtonOptions{Panel: MenuMotion(p).Panel}
}
