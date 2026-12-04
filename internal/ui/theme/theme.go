// Package theme maps the Localink Radix palette to native MyGo controls.
package theme

import "github.com/egoist/mygo/ui"

const (
	System       = "system"
	Light        = "light"
	Dark         = "dark"
	Mono         = "JetBrains Mono, ui-monospace, Cascadia Mono, Consolas, monospace"
	Sans         = "Inter, PingFang SC, Microsoft YaHei UI, Noto Sans CJK SC, system-ui, sans-serif"
	BodySize     = 14.5
	ControlSize  = 13.5
	MetadataSize = 12.5
)

type Palette struct {
	BGApp, BGSidebar, BGSurface, BGHover, BGActive               ui.Color
	BorderSubtle, BorderStrong                                   ui.Color
	Divider, ControlBorder, Paper, Shadow                        ui.Color
	TextPrimary, TextSecondary, TextMuted                        ui.Color
	Accent, AccentHover, AccentFG, AccentSoft                    ui.Color
	BlueBG, BlueHover, BluePressed, BlueText, BlueInk, BlueFocus ui.Color
	GreenSolid, GreenBG, GreenText                               ui.Color
	AmberBG, AmberText, AmberSolid, RedBG, RedText               ui.Color
	DockBG, Scrim, PreviewScrim                                  ui.Color
	widgets                                                      *ui.Theme
}

var light = (Palette{
	BGApp: ui.Hex("#fcfcfd"), BGSidebar: ui.Hex("#f9f9fb"), BGSurface: ui.Hex("#ffffff"),
	BGHover: ui.Hex("#f0f0f3"), BGActive: ui.Hex("#e8e8ec"),
	BorderSubtle: ui.Hex("#d9d9e0"), BorderStrong: ui.Hex("#cdced6"),
	Divider: ui.Hex("#e8e8ec"), ControlBorder: ui.Hex("#b9bbc6"),
	Paper: ui.Hex("#ffffff"), Shadow: ui.Hex("#00000033"),
	TextPrimary: ui.Hex("#1c2024"), TextSecondary: ui.Hex("#60646c"), TextMuted: ui.Hex("#8b8d98"),
	Accent: ui.Hex("#1c2024"), AccentHover: ui.Hex("#2b3036"), AccentFG: ui.Hex("#ffffff"), AccentSoft: ui.Hex("#f0f0f3"),
	BlueBG: ui.Hex("#e6f4fe"), BlueHover: ui.Hex("#d5efff"), BluePressed: ui.Hex("#c2e5ff"),
	BlueText: ui.Hex("#0d74ce"), BlueInk: ui.Hex("#113264"), BlueFocus: ui.Hex("#5eb1ef"),
	GreenSolid: ui.Hex("#30a46c"), GreenBG: ui.Hex("#e6f6eb"), GreenText: ui.Hex("#218358"),
	AmberBG: ui.Hex("#fff7c2"), AmberText: ui.Hex("#ab6400"), AmberSolid: ui.Hex("#ffc53d"), RedBG: ui.Hex("#feebec"), RedText: ui.Hex("#ce2c31"),
	DockBG: ui.Hex("#fcfcfde6"), Scrim: ui.Hex("#b9bbc680"),
}).withWidgets(ui.LightTheme())

var dark = (Palette{
	BGApp: ui.Hex("#111113"), BGSidebar: ui.Hex("#18191b"), BGSurface: ui.Hex("#18191b"),
	BGHover: ui.Hex("#212225"), BGActive: ui.Hex("#272a2d"),
	BorderSubtle: ui.Hex("#363a3f"), BorderStrong: ui.Hex("#43484e"),
	Divider: ui.Hex("#272a2d"), ControlBorder: ui.Hex("#5a6169"),
	Paper: ui.Hex("#ffffff"), Shadow: ui.Hex("#0000004d"),
	TextPrimary: ui.Hex("#edeef0"), TextSecondary: ui.Hex("#b0b4ba"), TextMuted: ui.Hex("#696e77"),
	Accent: ui.Hex("#edeef0"), AccentHover: ui.Hex("#ffffff"), AccentFG: ui.Hex("#111113"), AccentSoft: ui.Hex("#212225"),
	BlueBG: ui.Hex("#0d2847"), BlueHover: ui.Hex("#003362"), BluePressed: ui.Hex("#004074"),
	BlueText: ui.Hex("#70b8ff"), BlueInk: ui.Hex("#c2e6ff"), BlueFocus: ui.Hex("#2870bd"),
	GreenSolid: ui.Hex("#30a46c"), GreenBG: ui.Hex("#132d21"), GreenText: ui.Hex("#3dd68c"),
	AmberBG: ui.Hex("#302008"), AmberText: ui.Hex("#ffca16"), AmberSolid: ui.Hex("#ffc53d"), RedBG: ui.Hex("#3b1219"), RedText: ui.Hex("#ff9592"),
	DockBG: ui.Hex("#18191be6"), Scrim: ui.Hex("#11111399"), PreviewScrim: ui.Hex("#111113db"),
}).withWidgets(ui.DarkTheme())

func Resolve(mode string, systemDark bool) Palette {
	if mode == Dark || (mode != Light && systemDark) {
		return dark
	}
	return light
}

func (p Palette) Widgets() *ui.Theme { return p.widgets }

func (p Palette) withWidgets(t *ui.Theme) Palette {
	t.Background = p.BGApp
	t.Surface, t.SurfaceHover, t.SurfacePressed = p.BGSidebar, p.BGHover, p.BGActive
	t.Border, t.Text, t.TextMuted = p.BorderSubtle, p.TextPrimary, p.TextMuted
	t.Accent, t.AccentHover, t.AccentText = p.Accent, p.AccentHover, p.AccentFG
	t.AccentPressed, t.InactiveAccent = p.Accent, p.Accent
	t.Success, t.Warning, t.Danger = p.GreenSolid, p.AmberText, p.RedText
	t.Selection, t.Focus = p.BlueBG, p.BlueFocus
	t.Inverse, t.InverseText = p.Accent, p.AccentFG
	t.Scrollbar, t.FontSize, t.Radius = p.TextMuted, BodySize, 8
	t.Font = Sans
	p.widgets = t
	return p
}

func Technical(e ui.Element) ui.Element { return e.Font(Mono).FontFeatures("tnum") }
