package components

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/ui/theme"
)

// Mount outside the settings data binding so saving a value doesn't replay entry.
func SettingsPage(body func()) {
	ui.Column().Key("settings-page").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Align(s.Stretch),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 170 * time.Millisecond, Ease: ui.EaseOut}, Pose: true, Opacity: true}),
		s.Enter(s.Y(6), s.Opacity(.55))).Children(body)
}

func SettingsGroup(p theme.Palette, icon *ui.SVG, title string, body func()) {
	ui.Column().Key(title).Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Stretch)).Children(func() {
		ui.Row().Style(s.Padding(0, 4), s.Align(s.Center), s.Gap(7)).Children(func() {
			Icon(icon, 16, p.TextSecondary)
			ui.Text(title).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(p.TextPrimary))
		})
		SettingsPanel(p, body)
	})
}

func SettingsPanel(p theme.Palette, body func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(1), s.Radius(14), s.Overflow(s.Clip), s.Background(p.Divider), s.BorderWidth(1), s.BorderColor(p.Divider), s.Align(s.Stretch)).Children(body)
}

func SettingRow(p theme.Palette, label, subtitle string, technical bool, body func()) ui.Element {
	return ui.Row().Key(label).Style(s.Width(s.Fill), s.MinHeight(52), s.Padding(9, 14), s.Gap(8), s.Align(s.Center),
		controlMotion, s.Background(p.BGSurface), s.Hover(s.Background(p.BGSidebar)), s.FocusWithin(s.Background(p.BGSidebar))).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text(label).Style(s.MinWidth(0), s.FontSize(theme.BodySize), s.FontWeight(500), s.TextColor(p.TextPrimary))
			if subtitle != "" {
				hint := ui.Text(subtitle).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(theme.MetadataSize), s.TextColor(p.TextSecondary))
				if technical {
					theme.Technical(hint).Selectable()
				}
			}
		})
		body()
	})
}

var menuCheck = lineIcon(`<path d="m4 12 5 5L20 6"/>`)

func SettingsSelect(p theme.Palette, text, label string, width float32, items []Action) ui.Element {
	opts := MenuButtonMotion(p)
	opts.Panel = s.Of(opts.Panel, s.MinWidth(width), s.Width(width), s.Radius(11), s.Padding(4), s.BorderColor(p.BorderSubtle))
	opts.Item = s.Of(s.Height(35), s.Radius(7), s.Padding(0))
	opts.Open = ui.NewSignal(false)
	opts.Placement.Align = s.End
	build := func(m *ui.Menu) {
		for _, item := range items {
			m.Item(item.Label).Disabled(item.Disabled).OnClick(item.Run).Content(func(state ui.MenuItemContent) {
				selected := item.Label == text
				bg, fg, weight := p.BGSurface, p.TextPrimary, s.Weight(400)
				if selected {
					bg, weight = p.BGHover, 600
				}
				if state.Disabled {
					fg = p.TextMuted
				}
				ui.Row().Role(ui.RoleRadio).Checked(selected).Label(item.Label).Style(
					s.Width(s.Fill), s.Height(35), s.Padding(0, 8), s.Gap(4), s.Align(s.Center), s.Radius(7),
					controlMotion, s.Background(bg), s.When(state.Highlighted.Get, s.Background(p.BGActive)),
				).Children(func() {
					ui.Text(item.Label).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"),
						s.FontSize(theme.ControlSize), s.FontWeight(weight), s.TextColor(fg))
					if selected {
						Icon(menuCheck, 15, p.GreenText)
					}
				})
			})
		}
	}
	b := buttonBase(p, label, p.BGSidebar, p.BGHover, p.BGActive, 8, false, nil)
	return outlined(b, p, false).Style(s.Width(width), s.Height(35), s.Gap(6), s.Justify(s.SpaceBetween),
		s.When(opts.Open, s.BorderColor(p.ControlBorder))).
		PopoverMenuButton(build, opts).Children(func() {
		ui.Text(text).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(theme.ControlSize), s.TextColor(p.TextPrimary))
		Icon(ChevronDown, 14, p.TextSecondary)
	})
}

func SettingsActions(p theme.Palette, close, save func(), disabled func() bool) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(4, 0, 0, 0), s.Gap(8), s.Justify(s.End)).Children(func() {
		OutlinedButton(p, "取消", close).Style(s.MinWidth(74), s.Height(36))
		Button(p, "保存", true, false, save).Style(s.MinWidth(74), s.Height(36)).Disabled(disabled)
	})
}
