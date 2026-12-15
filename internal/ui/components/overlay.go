package components

import (
	"fmt"
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/ui/theme"
)

// BindBackdrop keeps the tint and dialog outside the blurred page.
func BindBackdrop(page ui.Element, p theme.Palette, open func() bool, changed func(bool)) {
	const radius = 8
	// Keep the scrim below the dialog when unrelated app state changes.
	visible := ui.NewMemo(open)
	sigma := ui.AnimateTo(func() float32 {
		if visible.Get() {
			return radius
		}
		return 0
	}, ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseInOut})
	page.Style(s.Blur(sigma.Get))
	blurred := ui.NewMemo(func() bool { return sigma.Get() > .05 })
	if changed != nil {
		ui.Effect(func() { changed(blurred.Get()) })
	}
	ui.Overlay(func() {
		ui.Dynamic(func() {
			active := visible.Get()
			if !active && !blurred.Get() {
				return
			}
			ui.Box().Key("modal-scrim").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill), s.Background(func() s.Color {
				tint := p.Scrim
				tint.A = uint8(math.Round(float64(float32(tint.A) * sigma.Get() / radius)))
				return tint
			})).KeepFocus().OnClick(func() {})
		})
	})
}

func Modal(p theme.Palette, title string, width float32, close func(), body func()) {
	c := ui.Current()
	size := c.Size()
	ui.Overlay(func() {
		layer := ui.Column().Key(title).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Modal().Label(title).
			OnClick(close).Style(dialogTransition)
		layer.OverlayShortcut(0, ui.KeyEscape, close)
		layer.Children(func() {
			ui.Column().Style(s.Width(width), s.MaxWidth(func() float32 { return max(0, size.Get().Width-48) }), s.MaxHeight(func() float32 { return max(0, size.Get().Height-48) }), s.Padding(18), s.Gap(14), s.Align(s.Stretch), s.Radius(16), s.BorderWidth(1), s.BorderColor(p.BorderSubtle), s.Background(p.BGSurface), s.Shadow(s.BoxShadow{X: 0, Y: 12, Blur: 32, Spread: 0, Color: p.Shadow})).
				OnClick(func() {}).Children(func() {
				ui.Row().Style(s.Height(32), s.NoShrink(true), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(title).Style(s.FontSize(18), s.FontWeight(s.Bold), s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
					IconButton(p, Close, 32, "关闭"+title, false, false, close)
				})
				ui.ScrollView().Style(s.MinHeight(0), s.Width(s.Fill)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.FontSize(14), s.Gap(14), s.Align(s.Stretch)).Children(body)
				})
			})
		})
	})
}

func ConfirmModal(p theme.Palette, title, text, confirm string, danger bool, close, accept func()) {
	Modal(p, title, 400, close, func() {
		ui.Text(text).Style(s.FontSize(14), s.LineHeight(1.4), s.TextColor(p.TextSecondary))
		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			Button(p, "取消", false, false, close)
			if danger {
				button(p, confirm, p.RedBG, p.RedText, p.BGActive, p.BorderSubtle, 8, false, accept)
			} else {
				Button(p, confirm, true, false, accept)
			}
		})
	})
}

type Diagnostic int

const (
	DiscoveryHelp Diagnostic = iota
	AllTimeout
	ConnectionRefused
)

func DiagnosticModal(p theme.Palette, kind Diagnostic, close, retry func()) {
	title := "局域网连接排障"
	var steps []string
	switch kind {
	case AllTimeout:
		title = "连接全部超时"
		steps = []string{"确认两台设备连接同一个局域网，避开访客 Wi-Fi。", "在路由器设置中关闭 AP 隔离或客户端隔离。", "确认防火墙允许对方访问 Localink 当前监听端口。"}
	case ConnectionRefused:
		title = "对方拒绝连接"
		steps = []string{"确认对方已启动 Localink，并打开添加设备弹窗。", "核对对方监听端口，在电脑防火墙中允许 Localink 的专用网络入站连接。"}
	default:
		steps = []string{"两台设备需连接同一个局域网。访客 Wi-Fi 或 AP 隔离可能阻止设备互访。", "在电脑防火墙中允许 Localink 的专用网络入站连接，再刷新附近设备。"}
	}
	Modal(p, title, 430, close, func() {
		for i, step := range steps {
			ui.Textf("%d. %s", i+1, step).Style(s.FontSize(14), s.LineHeight(1.4), s.TextColor(p.TextSecondary))
		}
		ui.Row().Style(s.Justify(s.End)).Children(func() {
			Button(p, "重试", true, false, retry)
		})
	})
}

type Photo struct {
	ID, Name string
}

type Lightbox struct {
	Photos []Photo
	Index  int
	Zoom   float32
}

func (l *Lightbox) Open(photos []Photo, index int) {
	*l = Lightbox{Photos: photos, Index: index, Zoom: 1}
}

func (l *Lightbox) Close()         { *l = Lightbox{} }
func (l *Lightbox) Active() bool   { return len(l.Photos) > 0 }
func (l *Lightbox) Current() Photo { return l.Photos[l.Index] }

type PhotoActions struct {
	Image              func(Photo) PhotoFrame
	Copy, Reveal, Load func(Photo)
	CanCopy, CanLoad   func(Photo) bool
	Compact            bool
	Changed            func()
}

type PhotoFrame struct {
	Bitmap *ui.Bitmap
	Status string
}

func (l *Lightbox) Draw(actions PhotoActions) {
	revision := ui.NewSignal(0)
	changed := func() {
		revision.Set(revision.Peek() + 1)
		if actions.Changed != nil {
			actions.Changed()
		}
	}
	ui.Dynamic(func() { revision.Get(); l.draw(actions, changed) })
}

func (l *Lightbox) draw(actions PhotoActions, changed func()) {
	dismiss := func() { l.Close(); changed() }
	c := ui.Current()
	if !l.Active() {
		return
	}
	p := theme.Resolve(theme.Dark, true)
	w, h := c.Size().Get().Width, c.Size().Get().Height
	title := c.TitleBar().Get()
	safe := c.SafeArea().Get()
	top, right, bottom, left := safe.Top, safe.Right, safe.Bottom, safe.Left
	margin := float32(24)
	if actions.Compact {
		margin = 12
	}
	zoom := ui.NewSignal(l.Zoom)
	scale := func(factor float32) {
		l.Zoom = min(5, max(.35, l.Zoom*factor))
		zoom.Set(l.Zoom)
	}
	const headerHeight, footerHeight, statusHeight = 52, 54, 44
	ui.Overlay(func() {
		layer := ui.Column().Key("lightbox").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill), s.Background(p.BGApp), s.Padding(top, right+margin, bottom, left+margin), s.Align(s.Stretch)).Modal().Label("图片预览").
			OnScroll(func(ev ui.ScrollEvent) bool {
				distance := float64(ev.DY)
				if ev.Precise {
					distance /= 1.6
				}
				scale(float32(math.Exp(-distance / 240)))
				return true
			}).OnPinch(func(ev ui.Pinch) {
			scale(ev.Scale)
		})
		layer.OverlayShortcut(0, ui.KeyEscape, dismiss)
		layer.OverlayShortcut(0, ui.KeyBack, dismiss)
		step := func(delta int) {
			n := len(l.Photos)
			l.Index = (l.Index + delta + n) % n
			l.Zoom = 1
			changed()
		}
		layer.OverlayShortcut(0, ui.KeyLeft, func() {
			step(-1)
		})
		layer.OverlayShortcut(0, ui.KeyRight, func() {
			step(1)
		})
		photo := l.Current()
		frame := actions.Image(photo)
		canLoad := actions.Load != nil && (actions.CanLoad == nil || actions.CanLoad(photo))
		copyDisabled := actions.CanCopy != nil && !actions.CanCopy(photo)
		showStatus := canLoad || frame.Bitmap != nil && frame.Status != ""
		stageWidth := max(0, w-left-right-2*margin)
		stageHeight := max(0, h-top-bottom-headerHeight-footerHeight)
		if showStatus {
			stageHeight = max(0, stageHeight-statusHeight)
		}
		layer.Children(func() {
			ui.Row().Style(s.Height(headerHeight), s.NoShrink(true), s.Padding(0, title.Right, 0, title.Left), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(photo.Name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(14), s.TextColor(p.TextPrimary))
				if actions.Compact {
					if actions.Copy != nil {
						IconButton(p, Copy, 44, "复制图片", true, copyDisabled, func() { actions.Copy(photo) })
					}
					IconButton(p, Close, 44, "关闭", true, false, dismiss)
					return
				}
				if actions.Copy != nil {
					Button(p, "复制图片", false, copyDisabled, func() { actions.Copy(photo) })
				}
				if actions.Reveal != nil {
					Button(p, "在文件夹中显示", false, false, func() { actions.Reveal(photo) })
				}
				Button(p, "关闭", false, false, dismiss)
			})
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center)).
				OnClick(dismiss).Children(func() {
				if frame.Bitmap != nil {
					iw, ih := ui.ImageSize(frame.Bitmap)
					fit := min(stageWidth/iw, stageHeight/ih)
					// Lay out at the actual zoomed size so the renderer samples
					// the source at that resolution.
					ui.Image(frame.Bitmap).
						Fit(ui.Contain).Key(photo.ID).Style(s.Position(s.Absolute), s.Dynamic(func() s.Attr {
						z := zoom.Get() * fit
						dw, dh := iw*z, ih*z
						return s.Of(s.Left((stageWidth-dw)/2), s.Top((stageHeight-dh)/2), s.Width(dw), s.Height(dh))
					})).OnClick(func() {})
				} else {
					ui.Text(frame.Status).Style(s.TextColor(p.TextSecondary)).OnClick(func() {})
				}
			})
			if showStatus {
				ui.Row().Style(s.Height(statusHeight), s.NoShrink(true), s.Gap(12), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					if frame.Bitmap != nil {
						ui.Text(frame.Status).Style(s.FontSize(12), s.TextColor(p.TextSecondary))
					}
					if canLoad {
						Button(p, "拉取原图", false, false, func() { actions.Load(photo) }).Style(s.Height(40))
					}
				})
			}
			ui.Row().Style(s.Height(footerHeight), s.NoShrink(true), s.Gap(10), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				if len(l.Photos) > 1 {
					IconButton(p, ChevronLeft, 44, "上一张", true, false, func() { step(-1) })
				}
				prefix := ""
				if len(l.Photos) > 1 {
					prefix = fmt.Sprintf("%d / %d  ·  ", l.Index+1, len(l.Photos))
				}
				theme.Technical(ui.Text(func() string { return fmt.Sprintf("%s%.0f%%", prefix, 100*zoom.Get()) })).Style(s.FontSize(12), s.TextColor(p.TextSecondary))
				if len(l.Photos) > 1 {
					IconButton(p, ChevronRight, 44, "下一张", true, false, func() { step(1) })
				}
			})
		})
	})
}
