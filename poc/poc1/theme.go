package main

import "github.com/egoist/mygo/ui"

type palette struct {
	key                                string
	bgApp, bgSidebar, bgSurface        ui.Color
	bgHover, bgActive                  ui.Color
	borderSubtle, borderStrong         ui.Color
	textPrimary, textSecondary, muted  ui.Color
	accent, accentHover, accentFG      ui.Color
	accentSoft                         ui.Color
	blueBG, blueText, blueFocus        ui.Color
	greenSolid, greenBG, greenText     ui.Color
	amberBG, amberText, redBG, redText ui.Color
	dockBG, scrim                      ui.Color
	widgets                            *ui.Theme
}

var light = (palette{
	key:   "light",
	bgApp: ui.Hex("#fcfcfd"), bgSidebar: ui.Hex("#f9f9fb"), bgSurface: ui.Hex("#fff"),
	bgHover: ui.Hex("#f0f0f3"), bgActive: ui.Hex("#e8e8ec"),
	borderSubtle: ui.Hex("#d9d9e0"), borderStrong: ui.Hex("#cdcdd6"),
	textPrimary: ui.Hex("#1c2024"), textSecondary: ui.Hex("#60646c"), muted: ui.Hex("#8b8d98"),
	accent: ui.Hex("#1c2024"), accentHover: ui.Hex("#2b3036"), accentFG: ui.Hex("#fff"),
	accentSoft: ui.Hex("#f0f0f3"),
	blueBG:     ui.Hex("#e6f4fe"), blueText: ui.Hex("#0d74ce"), blueFocus: ui.Hex("#5eb1ef"),
	greenSolid: ui.Hex("#30a46c"), greenBG: ui.Hex("#e6f6eb"), greenText: ui.Hex("#218358"),
	amberBG: ui.Hex("#fff7c2"), amberText: ui.Hex("#ab6400"),
	redBG: ui.Hex("#feebec"), redText: ui.Hex("#ce2c31"),
	dockBG: ui.Hex("#fcfcfde6"), scrim: ui.Hex("#1c202452"),
}).withWidgets(ui.LightTheme())

var dark = (palette{
	key:   "dark",
	bgApp: ui.Hex("#111113"), bgSidebar: ui.Hex("#18191b"), bgSurface: ui.Hex("#18191b"),
	bgHover: ui.Hex("#212225"), bgActive: ui.Hex("#272a2d"),
	borderSubtle: ui.Hex("#363a3f"), borderStrong: ui.Hex("#43484e"),
	textPrimary: ui.Hex("#edeef0"), textSecondary: ui.Hex("#b0b4ba"), muted: ui.Hex("#696e77"),
	accent: ui.Hex("#edeef0"), accentHover: ui.Hex("#fff"), accentFG: ui.Hex("#111113"),
	accentSoft: ui.Hex("#212225"),
	blueBG:     ui.Hex("#0d2847"), blueText: ui.Hex("#70b8ff"), blueFocus: ui.Hex("#2870bd"),
	greenSolid: ui.Hex("#30a46c"), greenBG: ui.Hex("#132d21"), greenText: ui.Hex("#3dd68c"),
	amberBG: ui.Hex("#302008"), amberText: ui.Hex("#ffca16"),
	redBG: ui.Hex("#3b1219"), redText: ui.Hex("#ff9592"),
	dockBG: ui.Hex("#18191be6"), scrim: ui.Hex("#00000080"),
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

func chip(c *ui.Context, p *palette, label string, active bool, fn func()) ui.Element {
	bg, hover, pressed, fg := p.accentSoft, p.bgActive, p.borderSubtle, p.textSecondary
	if active {
		bg, hover, pressed, fg = p.accent, p.accentHover, p.accent, p.accentFG
	}
	b := ui.ButtonBase(c).Height(30).Shrink(0).Padding(0, 9).Radius(15).
		AlignItems(ui.Center).FocusRingColor(p.blueFocus).Label(label).OnClick(fn)
	switch {
	case b.Pressed():
		bg = pressed
	case b.Hovered():
		bg = hover
	}
	return b.Background(bg).Children(func() {
		ui.Text(c, label).SingleLine().FontSize(13).FontWeight(550).TextColor(fg)
	})
}
