// Package theme maps the Localink Radix palette to native MyGo controls.
package theme

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	System       = "system"
	Light        = "light"
	Dark         = "dark"
	Mono         = "JetBrains Mono, ui-monospace, Cascadia Mono, Consolas, monospace"
	Sans         = "Inter, PingFang SC, Microsoft YaHei UI, Noto Sans CJK SC, system-ui, sans-serif"
	TitleSize    = 15
	GroupSize    = 14
	BodySize     = 13.5
	ControlSize  = 12.5
	MetadataSize = 11.5
)

type Palette struct {
	Touch                                                            bool
	BGSettings                                                       s.Color
	BGApp, BGSidebar, BGSurface, BGHover, BGActive                   s.Color
	BorderSubtle, BorderStrong                                       s.Color
	Divider, ControlBorder, Paper, Shadow                            s.Color
	ControlBG, ControlHover, ControlPressed, SegmentSelected         s.Color
	SwitchOff, SwitchOffHover, SwitchThumbOff                        s.Color
	NavHover, NavSelected, NavPressed                                s.Color
	TextPrimary, TextSecondary, TextMuted                            s.Color
	Accent, AccentHover, AccentFG, AccentSoft                        s.Color
	BlueBG, BlueHover, BluePressed, BlueText, BlueInk, BlueFocus     s.Color
	GreenSolid, GreenHover, GreenBG, GreenText                       s.Color
	AmberBG, AmberText, AmberSolid, RedBG, RedText                   s.Color
	AmberHover, AmberPressed, AmberInk, RedHover, RedPressed, RedInk s.Color
	DockBG, Scrim                                                    s.Color
	widgets                                                          *ui.Theme
}

var light = (Palette{
	// Neutral Radix Gray 2–3 beneath white cards.
	BGSettings: s.Hex("#f9f9f9").MixOklab(s.Hex("#f0f0f0"), .4),
	BGApp:      s.Hex("#fcfcfd"), BGSidebar: s.Hex("#f9f9fb"), BGSurface: s.Hex("#ffffff"),
	BGHover: s.Hex("#f0f0f3"), BGActive: s.Hex("#e8e8ec"),
	BorderSubtle: s.Hex("#d9d9e0"), BorderStrong: s.Hex("#cdced6"),
	Divider: s.Hex("#e8e8ec"), ControlBorder: s.Hex("#b9bbc6"),
	Paper: s.Hex("#ffffff"), Shadow: s.Hex("#00000033"),
	TextPrimary: s.Hex("#1c2024"), TextSecondary: s.Hex("#60646c"), TextMuted: s.Hex("#8b8d98"),
	Accent: s.Hex("#1c2024"), AccentHover: s.Hex("#2b3036"), AccentFG: s.Hex("#ffffff"), AccentSoft: s.Hex("#f0f0f3"),
	BlueBG: s.Hex("#e6f4fe"), BlueHover: s.Hex("#d5efff"), BluePressed: s.Hex("#c2e5ff"),
	BlueText: s.Hex("#0d74ce"), BlueInk: s.Hex("#113264"), BlueFocus: s.Hex("#5eb1ef"),
	GreenSolid: s.Hex("#30a46c"), GreenHover: s.Hex("#2b9a66"), GreenBG: s.Hex("#e6f6eb"), GreenText: s.Hex("#218358"),
	AmberBG: s.Hex("#fff7c2"), AmberText: s.Hex("#ab6400"), AmberSolid: s.Hex("#ffc53d"), RedBG: s.Hex("#feebec"), RedText: s.Hex("#ce2c31"),
	AmberHover: s.Hex("#ffee9c"), AmberPressed: s.Hex("#fbe577"), AmberInk: s.Hex("#4f3422"),
	RedHover: s.Hex("#ffdbdc"), RedPressed: s.Hex("#ffcdce"), RedInk: s.Hex("#641723"),
	DockBG: s.Hex("#fcfcfde6"), Scrim: s.Hex("#fcfcfd70"),
}).withWidgets(ui.LightTheme())

var dark = (Palette{
	BGSettings: s.Hex("#111113"),
	BGApp:      s.Hex("#111113"), BGSidebar: s.Hex("#18191b"), BGSurface: s.Hex("#18191b"),
	BGHover: s.Hex("#212225"), BGActive: s.Hex("#272a2d"),
	BorderSubtle: s.Hex("#363a3f"), BorderStrong: s.Hex("#43484e"),
	Divider: s.Hex("#272a2d"), ControlBorder: s.Hex("#5a6169"),
	Paper: s.Hex("#ffffff"), Shadow: s.Hex("#0000004d"),
	TextPrimary: s.Hex("#edeef0"), TextSecondary: s.Hex("#b0b4ba"), TextMuted: s.Hex("#696e77"),
	Accent: s.Hex("#edeef0"), AccentHover: s.Hex("#ffffff"), AccentFG: s.Hex("#111113"), AccentSoft: s.Hex("#212225"),
	BlueBG: s.Hex("#0d2847"), BlueHover: s.Hex("#003362"), BluePressed: s.Hex("#004074"),
	BlueText: s.Hex("#70b8ff"), BlueInk: s.Hex("#c2e6ff"), BlueFocus: s.Hex("#2870bd"),
	GreenSolid: s.Hex("#30a46c"), GreenHover: s.Hex("#33b074"), GreenBG: s.Hex("#132d21"), GreenText: s.Hex("#3dd68c"),
	AmberBG: s.Hex("#302008"), AmberText: s.Hex("#ffca16"), AmberSolid: s.Hex("#ffc53d"), RedBG: s.Hex("#3b1219"), RedText: s.Hex("#ff9592"),
	AmberHover: s.Hex("#3f2700"), AmberPressed: s.Hex("#4d3000"), AmberInk: s.Hex("#ffe7b3"),
	RedHover: s.Hex("#500f1c"), RedPressed: s.Hex("#611623"), RedInk: s.Hex("#ffd1d9"),
	DockBG: s.Hex("#18191be6"), Scrim: s.Hex("#11111370"),
}).withWidgets(ui.DarkTheme())

func Resolve(mode string, systemDark bool) Palette {
	if mode == Dark || (mode != Light && systemDark) {
		return dark
	}
	return light
}

func (p Palette) Widgets() *ui.Theme { return p.widgets }

// AcrylicSidebar layers Radix Gray 2 and neutral controls over the native blur.
func (p Palette) AcrylicSidebar() Palette {
	if p.widgets.Dark {
		p.BGSidebar = s.Hex("#191919").Alpha(.5)
		p.NavHover, p.NavSelected = p.Paper.Alpha(.075), p.Paper.Alpha(.125)
	} else {
		ink := s.Hex("#000000")
		p.BGSidebar = s.Hex("#f9f9f9").Alpha(.5)
		p.NavHover, p.NavSelected = ink.Alpha(.065), ink.Alpha(.11)
	}
	return p
}

// Canvas sits one step below cards in dark mode.
func (p Palette) Canvas() s.Color {
	if p.widgets.Dark {
		return p.BGApp
	}
	return p.BGSidebar
}

func (p Palette) withWidgets(t *ui.Theme) Palette {
	// Translucent Slate overlays preserve the native backdrop's hue.
	p.NavHover, p.NavSelected, p.NavPressed = p.TextPrimary.Alpha(.045), p.TextPrimary.Alpha(.08), p.TextPrimary.Alpha(.12)
	p.ControlBG, p.ControlHover, p.ControlPressed = p.BGSidebar, p.BGHover, p.BGActive
	p.SegmentSelected = p.BGHover.MixOklab(p.BGActive, .35)
	p.SwitchOff, p.SwitchOffHover, p.SwitchThumbOff = p.ControlBorder, p.TextMuted, p.Paper
	if t.Dark {
		p.NavHover, p.NavSelected, p.NavPressed = p.TextPrimary.Alpha(.06), p.TextPrimary.Alpha(.11), p.TextPrimary.Alpha(.15)
		// On Slate Dark 2 cards, use steps 3–5 for interactive backgrounds.
		p.ControlBG, p.ControlHover, p.ControlPressed = p.BGHover, p.BGActive, s.Hex("#2e3135")
		p.SegmentSelected = p.ControlPressed
		p.SwitchOff, p.SwitchOffHover, p.SwitchThumbOff = p.BorderStrong, p.ControlBorder, p.TextPrimary
	}
	t.Background = p.BGApp
	t.Surface, t.SurfaceHover, t.SurfacePressed = p.BGSidebar, p.BGHover, p.BGActive
	t.Border, t.Text, t.TextMuted = p.BorderSubtle, p.TextPrimary, p.TextMuted
	t.Accent, t.AccentHover, t.AccentText = p.Accent, p.AccentHover, p.AccentFG
	t.AccentPressed, t.InactiveAccent = p.Accent, p.Accent
	t.Success, t.Warning, t.Danger = p.GreenSolid, p.AmberText, p.RedText
	t.Selection, t.Focus = p.BlueBG, p.BlueFocus
	t.Inverse, t.InverseText = p.Accent, p.AccentFG
	thumb, hover, active := p.TextPrimary.Alpha(.16), p.TextPrimary.Alpha(.32), p.TextPrimary.Alpha(.46)
	if t.Dark {
		thumb, hover, active = p.TextPrimary.Alpha(.20), p.TextPrimary.Alpha(.38), p.TextPrimary.Alpha(.54)
	}
	t.Scrollbar, t.ScrollbarWidth = thumb, 5
	t.ScrollbarStyle = ui.ScrollbarStyle{
		TrackWidth: 11, ThumbWidth: 5, MinLength: 36,
		Thumb: thumb, Hover: hover, Active: active,
	}
	t.FontSize, t.Radius = BodySize, 8
	t.Font = Sans
	p.widgets = t
	return p
}

func Technical(e ui.Element) ui.Element {
	return e.Style(s.Font(Mono), s.FontFeatures("tnum"))
}
