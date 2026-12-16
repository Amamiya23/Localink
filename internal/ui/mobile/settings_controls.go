package mobile

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

func settingsCard(p theme.Palette) ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.Align(s.Stretch), s.Radius(22),
		s.Background(p.BGSurface), s.BorderWidth(1), s.BorderColor(p.Divider))
}

func settingsGroup(p theme.Palette, title string, body func()) {
	ui.Column().Key(title).Style(s.Width(s.Fill), s.Gap(7), s.Align(s.Stretch)).Children(func() {
		sectionTitle(p, title).Style(s.Margin(0, 16))
		settingsCard(p).Children(body)
	})
}

func divider(p theme.Palette) {
	ui.Box().Style(s.Height(1), s.Margin(0, 16), s.Background(p.Divider))
}

func touchRow(e ui.Element, p theme.Palette, title string, trailing func()) ui.Element {
	return e.Key(title).FocusRingColor(p.BlueFocus).Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.MinHeight(56), s.Padding(0, 16), s.Gap(7), s.Align(s.Center),
		s.Radius(21), s.Pressed(s.Background(p.BGHover))).Children(func() {
		ui.Text(title).Style(s.Grow(1), s.NoShrink(true), s.FontSize(15), s.FontWeight(500), s.TextColor(p.TextPrimary))
		trailing()
	})
}

func rowValue(p theme.Palette, value func() string) {
	ui.Text(value).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(14), s.TextColor(p.TextSecondary))
}

func actionRow(p theme.Palette, title, label string, value func() string, action func()) {
	e := ui.Row()
	if action != nil {
		e = ui.ButtonBase().Label(label).OnClick(action)
	}
	touchRow(e, p, title, func() {
		rowValue(p, value)
		if action != nil {
			components.Icon(components.ChevronRight, 16, p.TextSecondary)
		}
	})
}

func choiceRow(p theme.Palette, title, label string, value func() string, choices []components.Action) {
	button, arrow := choiceButton(p, label, func() ([]components.Action, int) {
		current := value()
		for i, item := range choices {
			if item.Label == current {
				return choices, i
			}
		}
		return choices, -1
	})
	touchRow(button, p, title, func() {
		choiceValue(p, value, 14)
		arrow()
	})
}

// Only the changed text enters. The menu anchor and arrow stay mounted.
func choiceValue(p theme.Palette, value func() string, size float32) {
	ui.DynamicOn(value, func(text string) {
		ui.Text(text).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(size), s.TextColor(p.TextSecondary),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 130 * time.Millisecond}, Opacity: true}), s.Enter(s.Opacity(.4)))
	})
}

func choiceButton(p theme.Palette, label string, items func() ([]components.Action, int)) (ui.Element, func()) {
	opts := components.MenuButtonMotion(p)
	opts.Open = ui.NewSignal(false)
	opts.Placement.Align = s.End
	opts.Panel = s.Of(opts.Panel, s.Radius(20), s.Padding(7), s.BorderColor(p.Divider))
	opts.Item = s.Of(s.Height(48), s.Radius(13), s.Padding(0))
	build := func(m *ui.Menu) {
		choices, current := items()
		components.SizeChoiceMenu(m, choices, 160, 15, 7, 18, 8)
		highlight := components.MenuHighlight(48, 13, s.Of(s.Background(p.BGHover), s.GroupPressed(s.Background(p.BGActive))))
		for i, item := range choices {
			m.Item(item.Label).Disabled(item.Disabled).OnClick(item.Run).Content(func(state ui.MenuItemContent) {
				selected := i == current
				if i == 0 {
					ui.Shortcut(0, ui.KeyBack, func() { opts.Open.Set(false) })
				}
				fg := p.TextPrimary
				if state.Disabled {
					fg = p.TextMuted
				}
				ui.Row().Group().Role(ui.RoleRadio).Checked(selected).Label(item.Label).Style(s.Width(s.Fill), s.Height(48), s.Radius(13), s.Padding(0, 12), s.Align(s.Center), s.Gap(8),
					s.Overflow(s.Clip), s.Background(p.BGSurface), s.Pressed(s.Background(p.BGActive))).Children(func() {
					highlight(i, state)
					ui.Text(item.Label).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(15), s.TextColor(fg))
					if selected {
						components.Icon(components.Check, 18, p.GreenText)
					}
				})
			})
		}
	}
	arrow := func() {
		components.Icon(components.ChevronDown, 16, p.TextSecondary).Style(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond}, Pose: true}), s.When(opts.Open, s.Rotate(180)))
	}
	button := ui.ButtonBase().Label(label).FocusRingColor(p.BlueFocus).PopoverMenuButton(build, opts)
	// MyGo routes finger taps through its keyboard-style click handler.
	// Opening via the signal leaves focus on the panel until an arrow key moves it.
	button.OnClick(func() { opts.Open.Set(!opts.Open.Peek()) })
	return button, arrow
}

func (a *App) toggle(p theme.Palette, key, label string) ui.Element {
	on := ui.NewSignal(setting[bool](a, key))
	ui.Watch(func() uint64 { a.revision.Get(); return a.settingsLoaded }, func(_, _ uint64) { on.Set(setting[bool](a, key)) })
	e := ui.SwitchBase(on).Group().Label("切换" + label).OnChange(func() { a.set(key, on.Peek()) })
	return touchRow(e, p, label, func() {
		ui.Row().Style(s.NoShrink(true), s.Width(48), s.Height(28), s.Padding(2), s.Radius(14),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond, Oklab: true}, Colors: true}),
			s.Background(p.SwitchOff), s.When(on, s.Background(p.GreenSolid))).Children(func() {
			ui.Box().Style(s.Width(24), s.Height(24), s.Radius(12), s.Background(p.SwitchThumbOff), s.When(on, s.Background(p.Paper)), s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: p.Shadow}),
				ui.Animate(&ui.Transition{Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 240 * time.Millisecond, Bounce: .14}}, Pose: true}), s.When(on, s.X(20)), s.GroupPressed(s.Scale(.94)))
		})
	})
}
