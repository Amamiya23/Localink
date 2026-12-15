package components

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/ui/theme"
)

func lineIcon(shapes string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">` + shapes + `</svg>`))
}

var (
	Inbox        = lineIcon(`<path d="M22 12h-6l-2 3h-4l-2-3H2l3-7h14l3 7v5a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2v-5"/>`)
	Plus         = lineIcon(`<path d="M12 5v14M5 12h14"/>`)
	Settings     = lineIcon(`<path d="M10 3h4l.6 2.7 2 .9L19 5l2 3.5-1.9 2v3l1.9 2-2 3.5-2.4-1.6-2 .9L14 21h-4l-.6-2.7-2-.9L5 19l-2-3.5 1.9-2v-3L3 8.5 5 5l2.4 1.6 2-.9z"/><circle cx="12" cy="12" r="3"/>`)
	Search       = lineIcon(`<circle cx="11" cy="11" r="7"/><path d="m16 16 4 4"/>`)
	More         = lineIcon(`<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>`)
	Close        = lineIcon(`<path d="m6 6 12 12M18 6 6 18"/>`)
	ChevronDown  = lineIcon(`<path d="m6 9 6 6 6-6"/>`)
	ChevronLeft  = lineIcon(`<path d="m15 6-6 6 6 6"/>`)
	ChevronRight = lineIcon(`<path d="m9 6 6 6-6 6"/>`)
	Laptop       = lineIcon(`<rect x="4" y="4" width="16" height="12" rx="2"/><path d="m4 16-2 4h20l-2-4"/>`)
	Monitor      = lineIcon(`<rect x="2" y="3" width="20" height="14" rx="2"/><path d="M12 17v4m-4 0h8"/>`)
	Phone        = lineIcon(`<rect x="7" y="2" width="10" height="20" rx="2"/><path d="M11 18h2"/>`)
	Key          = lineIcon(`<path d="M14 14a5 5 0 1 0-4-4l-7 7v4h4v-3h3v-3z"/><path d="M16 8h.01"/>`)
	ExternalLink = lineIcon(`<path d="M13 5h6v6m0-6-9 9m8-1v6H5V6h6"/>`)
	Grip         = lineIcon(`<circle cx="9" cy="5" r="1"/><circle cx="15" cy="5" r="1"/><circle cx="9" cy="12" r="1"/><circle cx="15" cy="12" r="1"/><circle cx="9" cy="19" r="1"/><circle cx="15" cy="19" r="1"/>`)
	File         = lineIcon(`<path d="M13 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9zM13 2v7h7m-4 4h-8m8 4h-8"/>`)
	Archive      = lineIcon(`<path d="M13 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9zM13 2v7h7M10 3v2m0 3v2m0 3v2m-1 4h2"/>`)
	MissingFile  = lineIcon(`<path d="M13 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V9zM13 2v7h7M9 13l6 5m0-5-6 5"/>`)
	Folder       = lineIcon(`<path d="M3 18V5a2 2 0 0 1 2-2h4l2 2h7a2 2 0 0 1 2 2v2M3 18a2 2 0 0 0 2 2h13a2 2 0 0 0 2-1.5l2-7a2 2 0 0 0-2-2.5H7a2 2 0 0 0-2 1.5z"/>`)
	Film         = lineIcon(`<rect x="3" y="3" width="18" height="18" rx="2"/><path d="M7 3v18M17 3v18M3 8h4m-4 8h4m10-8h4m-4 8h4M7 12h10"/>`)
	WarningIcon  = lineIcon(`<path d="m10.3 4-8 14a2 2 0 0 0 1.7 3h16a2 2 0 0 0 1.7-3l-8-14a2 2 0 0 0-3.4 0zM12 9v4m0 4h.01"/>`)
	Info         = lineIcon(`<circle cx="12" cy="12" r="9"/><path d="M12 11v5m0-8h.01"/>`)
	Paperclip    = lineIcon(`<path d="m20 11-8.5 8.5a4 4 0 0 1-5.7-5.7L15 4.6a2.7 2.7 0 0 1 3.8 3.8l-9 9a1.4 1.4 0 0 1-2-2l8-8"/>`)
	Picture      = lineIcon(`<rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="8.5" cy="8.5" r="1.5"/><path d="m21 16-5-5-8 10"/>`)
	Refresh      = lineIcon(`<path d="M20 7v5h-5m5 0a8 8 0 1 0-2 5"/>`)
	Copy         = lineIcon(`<rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 4H6a2 2 0 0 0-2 2v10"/>`)
	Back         = lineIcon(`<path d="m12 5-7 7 7 7m-7-7h14"/>`)
	Send         = lineIcon(`<path d="m22 2-7 20-4-9-9-4 20-7Zm0 0L11 13"/>`)
	Scan         = lineIcon(`<path d="M4 9V4h5m6 0h5v5m0 6v5h-5m-6 0H4v-5m0-3h16"/>`)
)

func Icon(icon *ui.SVG, size float32, color s.Color) ui.Element {
	return ui.Icon(icon).Style(s.Width(size), s.Height(size), s.NoShrink(true), s.TextColor(color))
}

func DeviceIcon(kind string) *ui.SVG {
	if kind == "mobile" {
		return Phone
	}
	return Monitor
}

func IconButton(p theme.Palette, icon *ui.SVG, size float32, label string, subtle, quiet bool, action func()) ui.Element {
	b := ui.ButtonBase().Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Radius(7), s.Align(s.Center), s.Justify(s.Center)).
		Label(label).FocusRingColor(p.BlueFocus)
	if action != nil {
		b.OnClick(action)
	}
	bg, hover := s.Transparent, p.BGHover
	if subtle {
		bg, hover = p.BGHover, p.BGActive
	}
	return ControlFeedback(b, bg, hover, p.BorderSubtle, quiet, .91).
		Children(func() { Icon(icon, 14, p.TextSecondary) })
}
