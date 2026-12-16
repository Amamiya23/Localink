package components

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/transfer"
	"localink/internal/ui/theme"
)

// Transfers keeps bindings stable while bytes and speed change. Only changes
// to the set of attachments require switching between actions and progress.
type Transfers map[string]*ui.Signal[transfer.ActiveTransfer]

func (t *Transfers) Sync(snapshot []transfer.ActiveTransfer) bool {
	next := make(Transfers, len(snapshot))
	changed := false
	for _, tr := range snapshot {
		value := (*t)[tr.AttID]
		if value == nil {
			value = ui.NewSignal(tr)
			changed = true
		} else {
			value.Set(tr)
		}
		next[tr.AttID] = value
	}
	changed = changed || len(next) != len(*t)
	*t = next
	return changed
}

func TransferFraction(tr transfer.ActiveTransfer) float32 {
	if tr.TotalBytes <= 0 {
		return 0
	}
	return min(1, max(0, float32(tr.BytesDone)/float32(tr.TotalBytes)))
}

func TransferLabel(active *ui.Signal[transfer.ActiveTransfer]) ui.Element {
	return theme.Technical(ui.Text(func() string {
		tr := active.Get()
		return fmt.Sprintf("%.0f%% · %s/s", TransferFraction(tr)*100, Size(tr.SpeedBPS))
	}))
}

func TransferTrack(p theme.Palette, bg s.Color, active *ui.Signal[transfer.ActiveTransfer]) ui.Element {
	bar := ui.Box().Style(s.Height(5), s.Radius(3), s.Background(bg)).Label("传输进度")
	ratio := ui.AnimateTo(func() float32 { return TransferFraction(active.Get()) },
		ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut})
	ui.Watch(ratio.Get, func(_, _ float32) { bar.Repaint() })
	return bar.Draw(func(painter *ui.Painter, r ui.Rect) {
		r.W *= ratio.Peek()
		painter.Fill(r, p.BlueText, 3)
	})
}
