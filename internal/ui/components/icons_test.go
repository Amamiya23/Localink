package components

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/ui/theme"
)

// A valid SVG can still render blank if the renderer skips its shapes.
func TestLucideIconsRender(t *testing.T) {
	p := theme.Resolve(theme.Light, false)
	for name, icon := range map[string]*ui.SVG{
		"Inbox":        Inbox,
		"Plus":         Plus,
		"Settings":     Settings,
		"Search":       Search,
		"More":         More,
		"Close":        Close,
		"ChevronDown":  ChevronDown,
		"ChevronLeft":  ChevronLeft,
		"ChevronRight": ChevronRight,
		"Check":        Check,
		"Laptop":       Laptop,
		"Monitor":      Monitor,
		"Phone":        Phone,
		"Key":          Key,
		"ExternalLink": ExternalLink,
		"Grip":         Grip,
		"File":         File,
		"Archive":      Archive,
		"MissingFile":  MissingFile,
		"Folder":       Folder,
		"Film":         Film,
		"WarningIcon":  WarningIcon,
		"Info":         Info,
		"Paperclip":    Paperclip,
		"Picture":      Picture,
		"Refresh":      Refresh,
		"Copy":         Copy,
		"Back":         Back,
		"Send":         Send,
		"Scan":         Scan,
	} {
		t.Run(name, func(t *testing.T) {
			for _, size := range []int{14, 16, 20} {
				v := ui.NewTester(func() {
					ui.Row().Style(s.Background(p.BGApp), s.Padding(2)).Children(func() {
						Icon(icon, float32(size), p.TextPrimary)
					})
				}, float32(size+4), float32(size+4))
				img := v.Image()
				bg := img.RGBAAt(1, 1)
				ink := 0
				for y := 2; y < size+2; y++ {
					for x := 2; x < size+2; x++ {
						if img.RGBAAt(x, y) != bg {
							ink++
						}
					}
				}
				if ink == 0 {
					t.Errorf("blank icon at %d DIP", size)
				}
			}
		})
	}
}
