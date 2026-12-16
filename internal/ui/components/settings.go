package components

import (
	"math"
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
			Icon(icon, 15, p.TextSecondary)
			ui.Text(title).Style(s.FontSize(theme.GroupSize), s.FontWeight(550), s.TextColor(p.TextPrimary))
		})
		SettingsPanel(p, body)
	})
}

func SettingsPanel(p theme.Palette, body func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(1), s.Radius(14), s.Overflow(s.Clip), s.Background(p.Divider), s.BorderWidth(1), s.BorderColor(p.Divider), s.Align(s.Stretch)).Children(body)
}

func SettingRow(p theme.Palette, label, subtitle string, technical bool, body func()) ui.Element {
	var hint func() string
	if subtitle != "" {
		hint = func() string { return subtitle }
	}
	return SettingValueRow(p, label, hint, technical, body)
}

func SettingValueRow(p theme.Palette, label string, subtitle func() string, technical bool, body func()) ui.Element {
	return ui.Row().Key(label).Style(s.Width(s.Fill), s.MinHeight(52), s.Padding(5, 14), s.Gap(8), s.Align(s.Center),
		s.Background(p.BGSurface)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text(label).Style(s.MinWidth(0), s.FontSize(theme.BodySize), s.FontWeight(500), s.TextColor(p.TextPrimary))
			if subtitle != nil {
				hint := ui.Text(subtitle).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(theme.MetadataSize), s.TextColor(p.TextSecondary))
				if technical {
					theme.Technical(hint).Selectable()
				}
			}
		})
		body()
	})
}

const (
	SettingsControlHeight = 32
	SettingsControlRadius = 8
)

func controlSurface(p theme.Palette) s.Color {
	if p.Widgets().Dark {
		return p.ControlBG
	}
	return p.BGSurface
}

func SettingsControlFrame(p theme.Palette) s.Attr {
	shadow := p.Shadow.Alpha(.05)
	if p.Widgets().Dark {
		shadow = p.Shadow.Alpha(.24)
	}
	return s.Of(s.Height(SettingsControlHeight), s.Radius(SettingsControlRadius), s.Background(controlSurface(p)),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: shadow}))
}

func SettingsButton(p theme.Palette, text string, action func()) ui.Element {
	b := buttonBase(p, text, controlSurface(p), p.ControlHover, p.ControlPressed, SettingsControlRadius, false, action)
	return outlined(b, p, false).Style(SettingsControlFrame(p), s.MinWidth(72), s.Padding(0, 14)).Children(func() {
		ui.Text(text).Style(s.SingleLine(true), s.FontSize(13), s.FontWeight(500), s.TextColor(p.TextPrimary))
	})
}

func SettingsSelect(p theme.Palette, text func() string, label string, width float32, items func() []Action) ui.Element {
	return Select(p, text, label, width, func() ([]Action, int) {
		options, current := items(), text()
		for i, option := range options {
			if option.Label == current {
				return options, i
			}
		}
		return options, -1
	}).Style(SettingsControlFrame(p))
}

// SizeChoiceMenu reserves the check column
// on every row so changing the selection cannot change the menu width.
func SizeChoiceMenu(m *ui.Menu, options []Action, minWidth, fontSize, inset, check, gap float32) {
	const maxWidth = 280
	extra := 2*(1+inset+12) + check + gap
	width := minWidth
	font := s.Of(s.FontSize(fontSize), s.FontWeight(500))
	for _, option := range options {
		width = max(width, ui.ShapeText(option.Label, font, 0).Width+extra)
		if width >= maxWidth {
			break
		}
	}
	available := max(0, ui.Current().Size().Get().Width-32)
	width = min(float32(math.Ceil(float64(width))), maxWidth, available)
	m.Style(s.MinWidth(width), s.Width(width))
}

// Read options when the menu opens so refreshing data keeps the trigger mounted.
func Select(p theme.Palette, text func() string, label string, width float32, items func() ([]Action, int)) ui.Element {
	opts := MenuButtonMotion(p)
	opts.Panel = s.Of(opts.Panel, s.Radius(11), s.Padding(4), s.BorderColor(p.BorderSubtle))
	const rowHeight = 32
	opts.Item = s.Of(s.Height(rowHeight), s.Radius(6), s.Padding(0))
	opts.Open = ui.NewSignal(false)
	opts.Placement.Align = s.End
	build := func(m *ui.Menu) {
		options, current := items()
		SizeChoiceMenu(m, options, width, theme.ControlSize, 4, 14, 8)
		highlight := MenuHighlight(rowHeight, 6, s.Background(p.BGHover))
		for i, item := range options {
			m.Item(item.Label).Disabled(item.Disabled).OnClick(item.Run).Content(func(state ui.MenuItemContent) {
				selected := i == current
				fg, weight := p.TextPrimary, s.Weight(400)
				if selected {
					weight = 500
				}
				if state.Disabled {
					fg = p.TextMuted
				}
				ui.Row().Role(ui.RoleRadio).Checked(selected).Label(item.Label).Style(
					s.Width(s.Fill), s.Height(rowHeight), s.Padding(0, 12), s.Gap(8), s.Align(s.Center),
					s.Overflow(s.Clip), s.Background(p.BGSurface),
				).Children(func() {
					highlight(i, state)
					ui.Text(item.Label).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"),
						s.FontSize(theme.ControlSize), s.FontWeight(weight), s.TextColor(fg))
					if selected {
						Icon(Check, 14, p.GreenText)
					}
				})
			})
		}
	}
	b := buttonBase(p, label, controlSurface(p), p.ControlHover, p.ControlPressed, 8, false, nil)
	return outlined(b, p, false).Style(s.Width(width), s.Gap(6), s.Justify(s.SpaceBetween),
		s.Focused(s.BorderColor(p.BlueFocus)), s.When(opts.Open, s.Background(p.ControlHover), s.BorderColor(p.BlueFocus), s.Hover(s.BorderColor(p.BlueFocus)))).
		PopoverMenuButton(build, opts).Children(func() {
		ui.Text(text).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(theme.ControlSize), s.TextColor(p.TextPrimary))
		Icon(ChevronDown, 14, p.TextSecondary).Style(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 160 * time.Millisecond}, Pose: true}), s.When(opts.Open, s.Rotate(180)))
	})
}

func StorageBreakdown(p theme.Palette, values [3]int64) {
	total := values[0] + values[1] + values[2]
	ui.Column().Style(s.Width(s.Fill), s.Gap(7), s.Align(s.Stretch)).Children(func() {
		colors := [3]s.Color{p.Accent, p.TextMuted, p.AmberSolid}
		ui.Box().Style(s.Width(s.Fill), s.Height(7), s.Radius(4), s.Overflow(s.Clip), s.Background(p.BGHover)).
			Label("已下载文件、缩略图、临时暂存占比").Draw(func(painter *ui.Painter, rect ui.Rect) {
			if total <= 0 {
				return
			}
			var cumulative int64
			x := rect.X
			for i, value := range values {
				cumulative += value
				next := rect.X + float32(math.Round(float64(rect.W)*float64(cumulative)/float64(total)))
				if next > x {
					painter.Fill(ui.Rect{X: x, Y: rect.Y, W: next - x, H: rect.H}, colors[i], 0)
				}
				x = next
			}
		})
		for i, title := range []string{"已下载文件", "缩略图", "临时暂存"} {
			ui.Row().Key(title).Style(s.Gap(7), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(colors[i]))
				ui.Text(title).Style(s.Grow(1), s.FontSize(12), s.TextColor(p.TextSecondary))
				theme.Technical(ui.Text(Size(values[i]))).Style(s.FontSize(theme.MetadataSize), s.TextColor(p.TextSecondary))
			})
		}
	})
}

func SettingsActions(p theme.Palette, close, save func(), disabled func() bool) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(4, 0, 0, 0), s.Gap(8), s.Justify(s.End)).Children(func() {
		OutlinedButton(p, "取消", close).Style(s.MinWidth(74), s.Height(36))
		Button(p, "保存", true, false, save).Style(s.MinWidth(74), s.Height(36)).Disabled(disabled)
	})
}
