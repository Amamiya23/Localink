// Package components contains Localink's shared native UI elements.
package components

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/ui/theme"
)

func DevicePill(p theme.Palette, name, kind string, online bool) ui.Element {
	return ui.Row().Style(s.Height(28), s.MinWidth(0), s.Gap(6), s.Padding(0, 10), s.Radius(14), s.Background(p.BGSurface), s.BorderWidth(1), s.BorderColor(p.Divider), s.Align(s.Center)).Children(func() {
		if online {
			ui.Box().Style(s.Width(7), s.Height(7), s.NoShrink(true), s.Radius(4), s.Background(p.GreenSolid)).Label("在线")
		}
		Icon(DeviceIcon(kind), 13, p.TextSecondary)
		ui.Text(name).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(theme.MetadataSize), s.FontWeight(500), s.TextColor(p.TextPrimary))
	})
}

func Button(p theme.Palette, text string, primary, quiet bool, action func()) ui.Element {
	bg, fg, hover, pressed := p.BGHover, p.TextPrimary, p.BGActive, p.BorderSubtle
	if primary {
		bg, fg, hover, pressed = p.Accent, p.AccentFG, p.AccentHover, p.Accent
	}
	return button(p, text, bg, fg, hover, pressed, quiet, action)
}

func WarningButton(p theme.Palette, text string, quiet bool, action func()) ui.Element {
	return button(p, text, p.AmberBG, p.AmberInk, p.AmberHover, p.AmberPressed, quiet, action)
}

func DangerButton(p theme.Palette, text string, action func()) ui.Element {
	return button(p, text, p.RedBG, p.RedInk, p.RedHover, p.RedPressed, false, action)
}

func OutlinedButton(p theme.Palette, text string, action func()) ui.Element {
	return outlined(button(p, text, p.ControlBG, p.TextPrimary, p.ControlHover, p.ControlPressed, false, action), p, false)
}

func FilterChip(p theme.Palette, text string, selected, quiet bool, action func()) ui.Element {
	bg, fg, hover, pressed := p.BGHover, p.TextSecondary, p.BGActive, p.BorderSubtle
	weight := 500
	if selected {
		bg, fg, hover, pressed = p.Accent, p.AccentFG, p.AccentHover, p.Accent
		weight = 600
	}
	return buttonBase(p, text, bg, hover, pressed, 15, quiet, action).
		Style(s.Height(29), s.Padding(0, 12)).Selected(selected).Children(func() {
		ui.Text(text).Style(s.SingleLine(true), s.FontSize(theme.ControlSize), s.FontWeight(s.Weight(weight)), s.TextColor(fg))
	})
}

func button(p theme.Palette, text string, bg, fg, hover, pressed s.Color, quiet bool, action func()) ui.Element {
	b := buttonBase(p, text, bg, hover, pressed, 8, quiet, action)
	if p.Touch {
		b.Style(s.MinHeight(44))
	}
	return b.Children(func() {
		ui.Text(text).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(theme.ControlSize), s.FontWeight(500), s.TextColor(fg))
	})
}

func buttonBase(p theme.Palette, text string, bg, hover, pressed s.Color, radius float32, quiet bool, action func()) ui.Element {
	b := ui.ButtonBase().Style(s.Height(33), s.Padding(0, 12), s.Radius(radius), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Label(text).FocusRingColor(p.BlueFocus)
	if action != nil {
		b.OnClick(action)
	}
	return ControlFeedback(b, bg, hover, pressed, quiet, .97)
}

func ToolButton(p theme.Palette, icon *ui.SVG, label string, action func()) ui.Element {
	return buttonBase(p, label, s.Transparent, p.BGHover, p.BGActive, 7, false, action).
		Style(s.Gap(5), s.Padding(0, 8)).Children(func() {
		Icon(icon, 14, p.TextSecondary)
		ui.Text(label).Style(s.SingleLine(true), s.FontSize(theme.ControlSize), s.TextColor(p.TextSecondary))
	})
}

func OTPCapsule(p theme.Palette, code string, quiet bool, copyText func(string)) {
	b := ui.ButtonBase().Style(s.Height(30), s.Padding(0, 12), s.Radius(15), s.Align(s.Center), s.Gap(6)).FocusRingColor(p.BlueFocus).
		Label("复制验证码 " + code).OnClick(func() { copyText(code) })
	ControlFeedback(b, p.BlueBG, p.BlueHover, p.BluePressed, quiet, .96)
	b.Style(controlBorder(s.Transparent, p.BlueFocus, quiet))
	b.Children(func() {
		Icon(Key, 13, p.BlueInk)
		ui.Text("验证码").Style(s.FontSize(theme.ControlSize), s.FontWeight(600), s.TextColor(p.BlueInk))
		theme.Technical(ui.Text(code)).Style(s.FontSize(theme.BodySize), s.FontWeight(700), s.TextColor(p.BlueInk))
		Icon(Copy, 12, p.BlueInk)
	})
}

type State int

const (
	Neutral State = iota
	Ready
	Transfer
	Warning
	Danger
)

func StateBadge[V ui.StringValue](p theme.Palette, state State, label V) {
	bg, fg := p.BGHover, p.TextSecondary
	switch state {
	case Ready:
		bg, fg = p.GreenBG, p.GreenText
	case Transfer:
		bg, fg = p.BlueBG, p.BlueText
	case Warning:
		bg, fg = p.AmberBG, p.AmberText
	case Danger:
		bg, fg = p.RedBG, p.RedText
	}
	ui.Row().Style(s.Height(19), s.NoShrink(true), s.Padding(0, 8), s.Radius(6), s.Background(bg), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.SingleLine(true), s.FontSize(11), s.FontWeight(600), s.TextColor(fg))
	})
}

type Toast struct {
	Text     string
	until    time.Time
	revision *ui.Signal[int]
}

func (t *Toast) Show(text string) {
	t.Text, t.until = text, time.Time{}
	if t.revision != nil {
		t.revision.Set(t.revision.Peek() + 1)
	}
}

func (t *Toast) Draw(p theme.Palette) {
	c := ui.Current()
	if t.revision == nil {
		t.revision = ui.NewSignal(0)
	}
	ui.Dynamic(func() {
		t.revision.Get()
		if t.Text == "" {
			return
		}
		if t.until.IsZero() {
			t.until = c.Now().Add(1800 * time.Millisecond)
		}
		ui.OnCleanup(c.After(max(0, t.until.Sub(c.Now())), func() { t.Show("") }))
		ui.Overlay(func() {
			ui.Row().Key("toast").Style(s.Position(s.Absolute), s.Left(16), s.Right(16), s.Bottom(134), s.Justify(s.Center)).
				Style(toastTransition).Children(func() {
				ui.Text(t.Text).Style(s.MaxWidth(540), s.Padding(9, 15), s.Radius(9), s.Background(p.Accent), s.TextColor(p.AccentFG))
			})
		})
	})
}

type Action struct {
	Label    string
	Run      func()
	Disabled bool
}

func HighlightMotion() ui.Animation {
	// A spring preserves velocity when the pointer changes targets mid-flight.
	return ui.Animation{Spring: ui.SpringOptions{Duration: 260 * time.Millisecond, Bounce: .14}}
}

// MenuHighlight shares one moving background across equal-height menu rows.
// Create it per menu and draw it first in each clipped row so hit targets stay fixed.
func MenuHighlight(height, radius float32, fill s.Attr) func(int, ui.MenuItemContent) {
	var y *ui.Animated
	active := ui.NewSignal(-1)
	return func(i int, state ui.MenuItemContent) {
		if y == nil {
			y = ui.NewAnimated(-height, HighlightMotion())
		}
		top := float32(i) * height
		move := func(highlighted, _ bool) {
			if highlighted && !state.Disabled {
				active.Set(i)
				if y.Target() < 0 {
					y.Jump(top)
				} else {
					y.Set(top)
				}
			} else if active.Peek() == i {
				active.Set(-1)
			}
		}
		move(ui.Untrack(state.Highlighted.Get), false)
		ui.Watch(state.Highlighted.Get, move)
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(1), s.Height(height-2), s.Radius(radius), fill, s.Dynamic(func() s.Attr {
			if active.Get() < 0 {
				return s.Opacity(0)
			}
			return s.Y(y.Get() - top)
		}))
	}
}

func Actions(items []Action) func(*ui.Menu) {
	return func(menu *ui.Menu) {
		const height, inset = 32, 10
		menu.Style(s.Background(s.Palette.Surface), s.Padding(4), s.Radius(11))
		menu.ItemStyle(s.Height(height), s.Padding(0, inset), s.Radius(7))
		highlight := MenuHighlight(height, 7, s.Background(s.Palette.SurfacePressed))
		for i, action := range items {
			menu.Item(action.Label).Disabled(action.Disabled).OnClick(action.Run).Content(func(state ui.MenuItemContent) {
				fg := s.Palette.Text
				if state.Disabled {
					fg = s.Palette.TextMuted
				}
				ui.Row().Style(s.Height(height), s.Margin(0, -inset), s.Padding(0, inset), s.Align(s.Center), s.Overflow(s.Clip), s.Background(s.Palette.Surface)).Children(func() {
					highlight(i, state)
					ui.Text(action.Label).Style(s.FontSize(theme.BodySize), s.SingleLine(true), s.TextColor(fg))
				})
			})
		}
	}
}

func Size(bytes int64) string {
	switch {
	case bytes >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(bytes)/(1<<30))
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(bytes)/(1<<20))
	case bytes >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(bytes)/(1<<10))
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}
