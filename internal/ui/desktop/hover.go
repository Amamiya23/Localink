package desktop

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/ui/components"
)

// Mount before the buttons, inside their scroll container. The highlight moves
// in local coordinates, so scrolling and window movement need no extra frames.
func hoverTrack(group ui.Element, color s.Color, height, radius float32) func(ui.Element) {
	motion := components.HighlightMotion()
	x, y, width := ui.NewAnimated(0, motion), ui.NewAnimated(0, motion), ui.NewAnimated(0, motion)
	alpha := ui.NewAnimated(0, motion)
	var current ui.Element
	group.OnHover(func(in bool) {
		if !in {
			alpha.Set(0)
		}
	})
	ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Height(height), s.Radius(radius), s.Background(color),
		s.Dynamic(func() s.Attr {
			return s.Of(s.X(x.Get()), s.Y(y.Get()), s.Width(width.Get()), s.Opacity(alpha.Get()))
		}))
	return func(button ui.Element) {
		button.OnHover(func(in bool) {
			if !in {
				if current == button {
					alpha.Set(0)
				}
				return
			}
			current = button
			r, parent := button.LayoutBounds(), group.LayoutBounds()
			if alpha.Peek() == 0 {
				x.Jump(r.X - parent.X)
				y.Jump(r.Y - parent.Y)
				width.Jump(r.W)
				alpha.Jump(1)
				return
			}
			alpha.Set(1)
			x.Set(r.X - parent.X)
			y.Set(r.Y - parent.Y)
			width.Set(r.W)
		})
	}
}
