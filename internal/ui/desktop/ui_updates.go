package desktop

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

const (
	updateHoverDelay   = 450 * time.Millisecond
	updateButtonWidth  = 54
	updateButtonHeight = 24
	readingHoverGrace  = 180 * time.Millisecond
	updateButtonRadius = 6
)

func (a *App) sidebarUpdateButton(p theme.Palette) {
	type status struct {
		state   updateState
		release *updateRelease
	}
	ui.DynamicOn(func() status {
		a.update.changed.Get()
		return status{a.update.state, a.update.release}
	}, func(st status) {
		if st.state == updateIdle || st.release == nil {
			return
		}
		a.updateButton(p, st.state, st.release)
	})
}

func (a *App) updateButton(p theme.Palette, state updateState, release *updateRelease) {
	c := ui.Current()
	version := updateVersion(release.Version)
	label, hint := "更新", "点击立即更新"
	text := func() string { return label }
	tabular := false
	fg := p.Accent
	bg, bgHover := p.AccentSoft, p.BGActive
	border, borderHover := p.BorderSubtle, p.ControlBorder
	switch state {
	case updateDownloading:
		label, hint, tabular = "更新中", "正在下载更新", true
		text = func() string {
			a.update.changed.Get()
			if a.update.total <= 0 {
				return "更新中"
			}
			return fmt.Sprintf("%d%%", min(99, int(a.update.progress*100+0.5)))
		}
	case updateInstalling:
		label, hint = "安装中", "正在安装更新"
	case updateReady:
		label, hint = "重启", "点击重启完成更新"
		fg, bg, bgHover = p.AccentFG, p.Accent, p.AccentHover
		border, borderHover = bg, bgHover
	case updateFailed:
		label, hint = "重试", "点击重试"
		red := p.RedText
		fg = red
		bg = red.Alpha(0.10)
		bgHover = red.Alpha(0.16)
		border = red.Alpha(0.32)
		borderHover = red.Alpha(0.44)
	}
	b := ui.ButtonBase().Key("sidebar-update").Label(label).
		Style(style.Width(updateButtonWidth), style.Height(updateButtonHeight), style.NoShrink(true), style.Padding(0, 6), style.Radius(updateButtonRadius),
			style.Align(style.Center), style.Justify(style.Center),
			style.Background(bg), style.BorderWidth(1), style.BorderColor(border),
			style.Hover(style.Background(bgHover), style.BorderColor(borderHover)))
	a.drawUpdateWave(p, b, state)
	b.Children(func() {
		t := ui.Text(text).Style(style.FontSize(12), style.FontWeight(500), style.SingleLine(true), style.TextColor(fg))
		if tabular {
			t.Style(style.FontFeatures("tnum"))
		}
	})
	notes := components.PlainUpdateNotes(release.Notes)
	open := a.updatePopover(b, func(panel ui.Element) {
		const size, leading = 13, 1.55
		width := func() float32 { return min(float32(316), max(64, c.Size().Get().Width-32)) }
		panel.Label("更新说明").Style(style.Width(func() style.Length { return style.Px(width()) }),
			style.Padding(16, 4, 16, 16), style.Gap(9), style.Radius(12), style.Background(p.BGSurface),
			style.BorderWidth(1), style.BorderColor(p.BorderSubtle),
			style.Shadow(style.BoxShadow{Y: 8, Blur: 28, Spread: -6, Color: p.Shadow}))
		ui.Column().Style(style.Padding(0, 12, 0, 0), style.Gap(4)).Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				ui.Text(Name+" "+version).Style(style.Grow(1), style.FontSize(15), style.FontWeight(650), style.TextColor(p.TextPrimary))
				if !release.Date.IsZero() {
					ui.Text(release.Date.Format("2006-01-02")).Style(style.FontSize(11.5), style.TextColor(p.TextSecondary))
				}
			})
			ui.Text(hint).Style(style.FontSize(11.5), style.TextColor(p.TextSecondary))
		})
		ui.ScrollView().Key("update-notes-scroll").Style(style.Height(func() style.Length {
			font := style.Of(style.Font(c.Theme().Font), style.FontSize(size), style.LineHeight(leading))
			height := ui.ShapeText(notes, font, width()-34).Height
			return style.Px(min(height+1, 240, max(40, c.Size().Get().Height-112)))
		}), style.Padding(0, 12, 0, 0)).Focusable().Label("更新说明内容").Children(func() {
			ui.Text(notes).Style(style.FontSize(size), style.LineHeight(leading), style.TextColor(p.TextPrimary))
		})
	})
	b.OnClick(func() {
		open.Set(false)
		a.activateUpdate()
	})
}

func (a *App) drawUpdateWave(p theme.Palette, button ui.Element, state updateState) {
	c := ui.Current()
	dark := p.Widgets().Dark
	accent, crest := p.Accent, p.AccentHover
	red := p.RedText

	switch state {
	case updateReady:
		return
	case updateFailed:
		button.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Clip(r, updateButtonRadius, func() {
				p.Fill(ui.Rect{X: r.X, Y: r.Y, W: 2, H: r.H}, red.Alpha(0.5), 0)
			})
		})
		return
	case updateAvailable:
		button.Draw(func(p *ui.Painter, r ui.Rect) {
			p.Clip(r, updateButtonRadius, func() {
				baseX := r.X + r.W*0.18
				p.FillPath(updateHorizontalWavePath(r, baseX+1.4, 1.5, 0.22, 1.3), accent.Alpha(0.08))
				p.FillPath(updateHorizontalWavePath(r, baseX, 1.8, 0.25, 0.2), crest.Alpha(0.14))
			})
		})
		return
	}

	progress := func() float32 {
		a.update.changed.Get()
		if state == updateInstalling {
			return 1
		}
		if a.update.total <= 0 {
			return 0.42
		}
		return clamp01(a.update.progress)
	}
	motion := func() bool { return !c.Preferences().ReduceMotion }
	animated := ui.AnimateTo(progress, ui.Animation{Duration: 240 * time.Millisecond, Ease: ui.EaseOut})
	type drawState struct {
		ratio                        float32
		motion, hasTotal, installing bool
	}
	ui.Watch(func() drawState {
		a.update.changed.Get()
		st := drawState{ratio: progress(), motion: motion(), hasTotal: a.update.total > 0, installing: state == updateInstalling}
		if st.motion {
			st.ratio = animated.Get()
		}
		return st
	}, func(_, _ drawState) { button.Repaint() })

	button.Draw(func(p *ui.Painter, r ui.Rect) {
		moving := motion()
		if state == updateInstalling {
			p.Clip(r, updateButtonRadius, func() {
				if !moving {
					p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1.5, W: r.W, H: 1.5}, crest.Alpha(0.45), 0)
					return
				}
				const period = 1400 * time.Millisecond
				phase := float32(p.Now().Sub(time.Unix(0, 0))%period) / float32(period)
				width := r.W * 0.72
				sweep := ui.Rect{X: r.X - width + phase*(r.W+width), Y: r.Y, W: width, H: r.H}
				peak := float32(0.24)
				if dark {
					peak = 0.30
				}
				p.FillGradient(sweep, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
					{Color: crest.Alpha(0), At: 0},
					{Color: crest.Alpha(peak), At: 0.5},
					{Color: crest.Alpha(0), At: 1},
				}}, 0)
				p.FillGradient(ui.Rect{X: sweep.X, Y: r.Y + r.H - 1.5, W: sweep.W, H: 1.5}, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
					{Color: crest.Alpha(0), At: 0},
					{Color: crest.Alpha(0.8), At: 0.5},
					{Color: crest.Alpha(0), At: 1},
				}}, 0)
			})
			if moving {
				p.RepaintNext()
			}
			return
		}

		level := progress()
		if moving {
			level = clamp01(animated.Peek())
		}
		if level <= 0.01 {
			return
		}
		phase := float32(0.45)
		if moving {
			const period = 1600 * time.Millisecond
			t := float32(p.Now().Sub(time.Unix(0, 0))%period) / float32(period)
			phase = t * 2 * math.Pi
		}
		baseX := r.X + r.W*level
		amp := float32(2.6)
		backAlpha, frontAlpha := float32(0.08), float32(0.18)
		if dark {
			backAlpha, frontAlpha = 0.07, 0.15
		}
		p.Clip(r, updateButtonRadius, func() {
			p.FillPath(updateHorizontalWavePath(r, baseX+1.6, amp*0.8, 0.22, -phase*0.85+1.1), accent.Alpha(backAlpha))
			p.FillPath(updateHorizontalWavePath(r, baseX, amp, 0.26, phase), crest.Alpha(frontAlpha))
			p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1.5, W: r.W * level, H: 1.5}, crest.Alpha(0.65), 0)
		})
		if moving {
			p.RepaintNext()
		}
	})
}

func updateHorizontalWavePath(r ui.Rect, baseX, amp, freq, phase float32) *ui.Path {
	path := &ui.Path{}
	path.MoveTo(r.X, r.Y)
	const step = float32(2)
	for y := float32(0); y < r.H; y += step {
		x := baseX + amp*float32(math.Sin(float64(y*freq+phase)))
		path.LineTo(x, r.Y+y)
	}
	xEnd := baseX + amp*float32(math.Sin(float64(r.H*freq+phase)))
	path.LineTo(xEnd, r.Y+r.H)
	path.LineTo(r.X, r.Y+r.H)
	path.Close()
	return path
}

func updateVersion(version string) string {
	return "v" + strings.TrimPrefix(version, "v")
}

func (a *App) updatePopover(anchor ui.Element, content func(ui.Element)) *ui.Signal[bool] {
	c := ui.Current()
	open := ui.NewSignal(false)
	var allowed, anchorHover, anchorFocus, panelHover, panelFocus, dismissed bool
	var openTimer, closeTimer func()
	cancel := func(timer *func()) {
		if *timer != nil {
			(*timer)()
			*timer = nil
		}
	}
	update := func() {
		if !anchorHover && !anchorFocus {
			dismissed = false
		}
		if !allowed {
			cancel(&openTimer)
			cancel(&closeTimer)
			open.Set(false)
			return
		}
		switch {
		case !dismissed && !open.Peek() && anchorFocus:
			cancel(&openTimer)
			open.Set(true)
		case !dismissed && !open.Peek() && anchorHover:
			if openTimer == nil {
				openTimer = c.After(updateHoverDelay, func() {
					openTimer = nil
					open.Set(true)
				})
			}
		default:
			cancel(&openTimer)
		}
		if open.Peek() && !anchorHover && !anchorFocus && !panelHover && !panelFocus {
			if closeTimer == nil {
				closeTimer = c.After(readingHoverGrace, func() {
					closeTimer = nil
					open.Set(false)
				})
			}
		} else {
			cancel(&closeTimer)
		}
	}
	ui.Watch(func() bool {
		a.changed.Get()
		return !a.modalOpen()
	}, func(value, _ bool) { allowed = value; update() })
	anchor.OnHover(func(in bool) { anchorHover = in; update() })
	ui.Watch(anchor.FocusVisible, func(value, _ bool) { anchorFocus = value; update() })
	ui.Watch(open.Get, func(value, prev bool) {
		if !value && prev {
			dismissed = anchorHover || anchorFocus
			panelHover, panelFocus = false, false
		}
		update()
	})
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		panel.OnHover(func(in bool) { panelHover = in; update() })
		ui.Watch(panel.FocusWithin, func(value, _ bool) { panelFocus = value; update() })
		content(panel)
	}, ui.Placement{Offset: 8})
	ui.OnCleanup(func() { cancel(&openTimer); cancel(&closeTimer) })
	return open
}
