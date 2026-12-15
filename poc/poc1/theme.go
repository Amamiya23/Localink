package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type palette struct {
	key                                string
	bgApp, bgSidebar, bgSurface        s.Color
	bgHover, bgActive                  s.Color
	borderSubtle, borderStrong         s.Color
	textPrimary, textSecondary, muted  s.Color
	accent, accentHover, accentFG      s.Color
	accentSoft                         s.Color
	blueBG, blueText, blueFocus        s.Color
	greenSolid, greenBG, greenText     s.Color
	amberBG, amberText, redBG, redText s.Color
	dockBG, scrim                      s.Color
	widgets                            *ui.Theme
}

var light = (palette{
	key:   "light",
	bgApp: s.Hex("#fcfcfd"), bgSidebar: s.Hex("#f9f9fb"), bgSurface: s.Hex("#fff"),
	bgHover: s.Hex("#f0f0f3"), bgActive: s.Hex("#e8e8ec"),
	borderSubtle: s.Hex("#d9d9e0"), borderStrong: s.Hex("#cdcdd6"),
	textPrimary: s.Hex("#1c2024"), textSecondary: s.Hex("#60646c"), muted: s.Hex("#8b8d98"),
	accent: s.Hex("#1c2024"), accentHover: s.Hex("#2b3036"), accentFG: s.Hex("#fff"),
	accentSoft: s.Hex("#f0f0f3"),
	blueBG:     s.Hex("#e6f4fe"), blueText: s.Hex("#0d74ce"), blueFocus: s.Hex("#5eb1ef"),
	greenSolid: s.Hex("#30a46c"), greenBG: s.Hex("#e6f6eb"), greenText: s.Hex("#218358"),
	amberBG: s.Hex("#fff7c2"), amberText: s.Hex("#ab6400"),
	redBG: s.Hex("#feebec"), redText: s.Hex("#ce2c31"),
	dockBG: s.Hex("#fcfcfde6"), scrim: s.Hex("#1c202452"),
}).withWidgets(ui.LightTheme())

var dark = (palette{
	key:   "dark",
	bgApp: s.Hex("#111113"), bgSidebar: s.Hex("#18191b"), bgSurface: s.Hex("#18191b"),
	bgHover: s.Hex("#212225"), bgActive: s.Hex("#272a2d"),
	borderSubtle: s.Hex("#363a3f"), borderStrong: s.Hex("#43484e"),
	textPrimary: s.Hex("#edeef0"), textSecondary: s.Hex("#b0b4ba"), muted: s.Hex("#696e77"),
	accent: s.Hex("#edeef0"), accentHover: s.Hex("#fff"), accentFG: s.Hex("#111113"),
	accentSoft: s.Hex("#212225"),
	blueBG:     s.Hex("#0d2847"), blueText: s.Hex("#70b8ff"), blueFocus: s.Hex("#2870bd"),
	greenSolid: s.Hex("#30a46c"), greenBG: s.Hex("#132d21"), greenText: s.Hex("#3dd68c"),
	amberBG: s.Hex("#302008"), amberText: s.Hex("#ffca16"),
	redBG: s.Hex("#3b1219"), redText: s.Hex("#ff9592"),
	dockBG: s.Hex("#18191be6"), scrim: s.Hex("#00000080"),
}).withWidgets(ui.DarkTheme())

func (p palette) withWidgets(t *ui.Theme) palette {
	t.Background = p.bgApp
	t.Surface, t.SurfaceHover, t.SurfacePressed = p.bgSidebar, p.bgHover, p.bgActive
	t.Border, t.Text, t.TextMuted = p.borderSubtle, p.textPrimary, p.muted
	t.Accent, t.AccentHover, t.AccentText = p.accent, p.accentHover, p.accentFG
	t.AccentPressed, t.InactiveAccent = p.accent, p.accent
	t.Success, t.Warning, t.Danger = p.greenSolid, p.amberText, p.redText
	t.Selection, t.Focus = p.blueBG, p.blueFocus
	t.Inverse, t.InverseText = p.accent, p.accentFG
	t.Scrollbar, t.FontSize, t.Radius = p.muted, 14, 8
	p.widgets = t
	return p
}

func chip(p *palette, label string, active bool, fn func()) ui.Element {
	bg, hover, pressed, fg := p.accentSoft, p.bgActive, p.borderSubtle, p.textSecondary
	if active {
		bg, hover, pressed, fg = p.accent, p.accentHover, p.accent, p.accentFG
	}
	b := ui.ButtonBase().Style(s.Height(30), s.NoShrink(true), s.Padding(0, 9), s.Radius(15), s.Align(s.Center)).FocusRingColor(p.blueFocus).Label(label).OnClick(fn)
	return b.Style(s.Background(bg), s.Hover(s.Background(hover)), s.Pressed(s.Background(pressed))).Children(func() {
		ui.Text(label).Style(s.SingleLine(true), s.FontSize(13), s.FontWeight(550), s.TextColor(fg))
	})
}
