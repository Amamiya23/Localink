// Package components contains Localink's shared native UI elements.
package components

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
	"localink/internal/ui/theme"
)

func DevicePill(c *ui.Context, p theme.Palette, name, kind string, online bool) ui.Element {
	return ui.Row(c).Height(28).MinWidth(0).Gap(6).Padding(0, 10).Radius(14).
		Background(p.BGSurface).Border(1, p.Divider).AlignItems(ui.Center).Children(func() {
		if online {
			ui.Box(c).Size(7, 7).Shrink(0).Radius(4).Background(p.GreenSolid).Label("在线")
		}
		Icon(c, DeviceIcon(kind), 13, p.TextSecondary)
		ui.Text(c, name).MinWidth(0).SingleLine().Ellipsis("…").FontSize(theme.MetadataSize).FontWeight(500).TextColor(p.TextPrimary)
	})
}

func Button(c *ui.Context, p theme.Palette, text string, primary, quiet bool, action func()) ui.Element {
	bg, fg, hover, pressed := p.BGHover, p.TextPrimary, p.BGActive, p.BorderSubtle
	if primary {
		bg, fg, hover, pressed = p.Accent, p.AccentFG, p.AccentHover, p.Accent
	}
	return button(c, p, text, bg, fg, hover, pressed, 8, quiet, action)
}

func TintedButton(c *ui.Context, p theme.Palette, text string, bg, fg ui.Color, quiet bool, action func()) ui.Element {
	return button(c, p, text, bg, fg, p.BGHover, p.BGActive, 8, quiet, action)
}

func OutlinedButton(c *ui.Context, p theme.Palette, text string, action func()) ui.Element {
	return outlined(button(c, p, text, p.BGSidebar, p.TextPrimary, p.BGHover, p.BGActive, 8, false, action), p, false)
}

func FilterChip(c *ui.Context, p theme.Palette, text string, selected, quiet bool, action func()) ui.Element {
	bg, fg, hover, pressed := p.BGHover, p.TextSecondary, p.BGActive, p.BorderSubtle
	weight := 500
	if selected {
		bg, fg, hover, pressed = p.Accent, p.AccentFG, p.AccentHover, p.Accent
		weight = 600
	}
	return buttonBase(c, p, text, bg, hover, pressed, 15, quiet, action).
		Height(29).Padding(0, 12).Selected(selected).Children(func() {
		ui.Text(c, text).SingleLine().FontSize(13).FontWeight(weight).TextColor(fg)
	})
}

func button(c *ui.Context, p theme.Palette, text string, bg, fg, hover, pressed ui.Color, radius float32, quiet bool, action func()) ui.Element {
	return buttonBase(c, p, text, bg, hover, pressed, radius, quiet, action).Children(func() {
		ui.Text(c, text).SingleLine().FontSize(theme.ControlSize).FontWeight(500).TextColor(fg)
	})
}

func buttonBase(c *ui.Context, p theme.Palette, text string, bg, hover, pressed ui.Color, radius float32, quiet bool, action func()) ui.Element {
	b := ui.ButtonBase(c).Height(33).Padding(0, 12).Radius(radius).Shrink(0).
		AlignItems(ui.Center).Justify(ui.Center).Label(text).FocusRingColor(p.BlueFocus)
	if action != nil {
		b.OnClick(action)
	}
	return ControlFeedback(b, bg, hover, pressed, quiet, .97)
}

func ToolButton(c *ui.Context, p theme.Palette, icon *ui.SVG, label string, action func()) ui.Element {
	return buttonBase(c, p, label, ui.Transparent, p.BGHover, p.BGActive, 7, false, action).
		Gap(5).Padding(0, 8).Children(func() {
		Icon(c, icon, 14, p.TextSecondary)
		ui.Text(c, label).SingleLine().FontSize(theme.ControlSize).TextColor(p.TextSecondary)
	})
}

func OTPCapsule(c *ui.Context, p theme.Palette, code string, quiet bool, copyText func(string)) {
	b := ui.ButtonBase(c).Height(30).Padding(0, 12).Radius(15).
		FocusRingColor(p.BlueFocus).AlignItems(ui.Center).Gap(6).
		Label("复制验证码 " + code).OnClick(func() { copyText(code) })
	ControlFeedback(b, p.BlueBG, p.BlueHover, p.BluePressed, quiet, .96)
	border := ui.Transparent
	if b.Pressed() || (!quiet && b.Hovered()) {
		border = p.BlueFocus
	}
	b.Border(1, b.AnimateColor("border", border, controlColorMotion))
	b.Children(func() {
		Icon(c, Key, 13, p.BlueInk)
		ui.Text(c, "验证码").FontSize(13).FontWeight(600).TextColor(p.BlueInk)
		theme.Technical(ui.Text(c, code)).FontSize(14.5).FontWeight(700).TextColor(p.BlueInk)
		Icon(c, Copy, 12, p.BlueInk)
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

func StateBadge(c *ui.Context, p theme.Palette, state State, label string) {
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
	ui.Row(c).Height(19).Shrink(0).Padding(0, 8).Radius(6).Background(bg).
		AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).SingleLine().FontSize(11).FontWeight(600).TextColor(fg)
	})
}

type Toast struct {
	Text  string
	until time.Time
}

func (t *Toast) Show(text string) { *t = Toast{Text: text} }

func (t *Toast) Draw(c *ui.Context, p theme.Palette) {
	if t.Text == "" {
		return
	}
	if t.until.IsZero() {
		t.until = c.Now().Add(1800 * time.Millisecond)
	}
	if !c.Now().Before(t.until) {
		*t = Toast{}
		return
	}
	c.After(t.until.Sub(c.Now()))
	ui.Overlay(c, func() {
		ui.Row(c.Key("toast")).Absolute().Left(16).Right(16).Bottom(134).Justify(ui.Center).
			Transition(toastTransition).Children(func() {
			ui.Text(c, t.Text).MaxWidth(540).Padding(9, 15).Radius(9).Background(p.Accent).TextColor(p.AccentFG)
		})
	})
}

type Action struct {
	Label    string
	Run      func()
	Disabled bool
}

func Actions(items []Action) func(*ui.Menu) {
	return func(menu *ui.Menu) {
		for _, action := range items {
			if menu.Item(action.Label).Disabled(action.Disabled).Chosen() && action.Run != nil {
				action.Run()
			}
		}
	}
}

func Select(c *ui.Context, p theme.Palette, text, label string, width float32, quiet bool, items []Action) ui.Element {
	b := buttonBase(c, p, label, p.BGSidebar, p.BGHover, p.BGActive, 8, quiet, nil)
	return outlined(b, p, quiet).Width(width).Gap(6).Justify(ui.SpaceBetween).
		PopoverMenuButton(Actions(items), MenuButtonMotion(p)).
		Children(func() {
			ui.Text(c, text).MinWidth(0).SingleLine().Ellipsis("…").FontSize(theme.ControlSize).TextColor(p.TextPrimary)
			Icon(c, ChevronDown, 14, p.TextSecondary)
		})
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
