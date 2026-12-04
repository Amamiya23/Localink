package components

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"localink/internal/ui/theme"
)

// ModalBackdrop blurs only the page. The scrim is an overlay so its tint
// and the dialog itself are drawn after the blurred subtree.
func ModalBackdrop(c *ui.Context, page ui.Element, p theme.Palette, open bool) bool {
	const radius = 8
	target := float32(0)
	if open {
		target = radius
	}
	sigma := page.AnimateTo("modal-blur", target, ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseInOut})
	blurred := sigma > .05
	if blurred {
		page.Blur(sigma)
	}
	if open || blurred {
		tint := p.Scrim
		tint.A = uint8(math.Round(float64(float32(tint.A) * sigma / radius)))
		ui.Overlay(c, func() {
			scrim := ui.Box(c.Key("modal-scrim")).Absolute().Left(0).Top(0).Fill().Background(tint).OnClick(func() {})
			if !open {
				// Transition copies are visual only. Hold the modal scope
				// until the backdrop finishes clearing.
				scrim.Modal()
			}
		})
	}
	return blurred
}

func Modal(c *ui.Context, p theme.Palette, title string, width float32, close func(), body func()) {
	w, h := c.Size()
	ui.Overlay(c, func() {
		layer := ui.Column(c.Key(title)).Absolute().Left(0).Top(0).Fill().Modal().Label(title).
			AlignItems(ui.Center).Justify(ui.Center).OnClick(close).Transition(dialogTransition)
		escape := layer.OverlayShortcut(0, ui.KeyEscape)
		layer.Children(func() {
			ui.Column(c).Width(width).MaxWidth(max(0, w-48)).MaxHeight(max(0, h-48)).Padding(18).Gap(14).
				AlignItems(ui.Stretch).Radius(16).Border(1, p.BorderSubtle).Background(p.BGSurface).
				Shadow(0, 12, 32, 0, p.Shadow).
				OnClick(func() {}).Children(func() {
				ui.Row(c).Height(32).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, title).FontSize(18).Bold().Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
					IconButton(c, p, Close, 32, "关闭"+title, false, false, close)
				})
				ui.Scroll(c).MinHeight(0).FillWidth().Children(func() {
					ui.Column(c).FillWidth().FontSize(14).Gap(14).AlignItems(ui.Stretch).Children(body)
				})
			})
		})
		if escape {
			close()
			c.Invalidate()
		}
	})
}

func ConfirmModal(c *ui.Context, p theme.Palette, title, text, confirm string, danger bool, close, accept func()) {
	Modal(c, p, title, 400, close, func() {
		ui.Text(c, text).FontSize(14).LineHeight(1.4).TextColor(p.TextSecondary)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			Button(c, p, "取消", false, false, close)
			if danger {
				button(c, p, confirm, p.RedBG, p.RedText, p.BGActive, p.BorderSubtle, 8, false, accept)
			} else {
				Button(c, p, confirm, true, false, accept)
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

func DiagnosticModal(c *ui.Context, p theme.Palette, kind Diagnostic, close, retry func()) {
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
	Modal(c, p, title, 430, close, func() {
		for i, step := range steps {
			ui.Text(c, fmt.Sprintf("%d. %s", i+1, step)).FontSize(14).LineHeight(1.4).TextColor(p.TextSecondary)
		}
		ui.Row(c).Justify(ui.End).Children(func() {
			Button(c, p, "重试", true, false, retry)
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
}

type PhotoFrame struct {
	Bitmap *ui.Bitmap
	Status string
}

func (l *Lightbox) Draw(c *ui.Context, actions PhotoActions) {
	if !l.Active() {
		return
	}
	p := theme.Resolve(theme.Dark, true)
	w, h := c.Size()
	title := c.TitleBar()
	top, right, bottom, left := c.SafeArea()
	margin := float32(24)
	if actions.Compact {
		margin = 12
	}
	const headerHeight, footerHeight, statusHeight = 52, 54, 44
	ui.Overlay(c, func() {
		layer := ui.Column(c.Key("lightbox")).Absolute().Left(0).Top(0).Fill().Background(p.PreviewScrim).Modal().Label("图片预览").
			Transition(dialogTransition).Padding(top, right+margin, bottom, left+margin).
			AlignItems(ui.Stretch).HandleInput(func(ev ui.InputEvent) bool {
			switch ev.Kind {
			case ui.InputScroll:
				distance := float64(ev.DY)
				if ev.Precise {
					distance /= 1.6
				}
				l.Zoom = min(5, max(.35, l.Zoom*float32(math.Exp(-distance/240))))
			case ui.InputZoom:
				l.Zoom = min(5, max(.35, l.Zoom*ev.Scale))
			default:
				return false
			}
			return true
		})
		escape := layer.OverlayShortcut(0, ui.KeyEscape)
		back := layer.OverlayShortcut(0, ui.KeyBack)
		step := func(delta int) {
			n := len(l.Photos)
			l.Index = (l.Index + delta + n) % n
			l.Zoom = 1
		}
		if layer.OverlayShortcut(0, ui.KeyLeft) {
			step(-1)
		}
		if layer.OverlayShortcut(0, ui.KeyRight) {
			step(1)
		}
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
			ui.Row(c).Height(headerHeight).Shrink(0).Padding(0, title.Right, 0, title.Left).
				Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, photo.Name).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").FontSize(14).
					TextColor(p.TextPrimary)
				if actions.Compact {
					if actions.Copy != nil {
						IconButton(c, p, Copy, 44, "复制图片", true, copyDisabled, func() { actions.Copy(photo) })
					}
					IconButton(c, p, Close, 44, "关闭", true, false, l.Close)
					return
				}
				if actions.Copy != nil {
					Button(c, p, "复制图片", false, copyDisabled, func() { actions.Copy(photo) })
				}
				if actions.Reveal != nil {
					Button(c, p, "在文件夹中显示", false, false, func() { actions.Reveal(photo) })
				}
				Button(c, p, "关闭", false, false, l.Close)
			})
			ui.Column(c).Grow(1).MinHeight(0).Clip().AlignItems(ui.Center).Justify(ui.Center).
				OnClick(l.Close).Children(func() {
				if frame.Bitmap != nil {
					iw, ih := ui.ImageSize(frame.Bitmap)
					fit := min(stageWidth/iw, stageHeight/ih) * l.Zoom
					dw, dh := iw*fit, ih*fit
					// Lay out at the actual zoomed size so the renderer samples
					// the source at that resolution.
					ui.Image(c.Key(photo.ID), frame.Bitmap).Absolute().Left((stageWidth-dw)/2).
						Top((stageHeight-dh)/2).Size(dw, dh).Fit(ui.Contain).OnClick(func() {})
				} else {
					ui.Text(c, frame.Status).TextColor(p.TextSecondary).OnClick(func() {})
				}
			})
			if showStatus {
				ui.Row(c).Height(statusHeight).Shrink(0).Gap(12).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					if frame.Bitmap != nil {
						ui.Text(c, frame.Status).FontSize(12).TextColor(p.TextSecondary)
					}
					if canLoad {
						Button(c, p, "拉取原图", false, false, func() { actions.Load(photo) }).Height(40)
					}
				})
			}
			ui.Row(c).Height(footerHeight).Shrink(0).Gap(10).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				if len(l.Photos) > 1 {
					IconButton(c, p, ChevronLeft, 44, "上一张", true, false, func() { step(-1) })
				}
				indicator := fmt.Sprintf("%.0f%%", 100*l.Zoom)
				if len(l.Photos) > 1 {
					indicator = fmt.Sprintf("%d / %d  ·  %s", l.Index+1, len(l.Photos), indicator)
				}
				theme.Technical(ui.Text(c, indicator)).FontSize(12).TextColor(p.TextSecondary)
				if len(l.Photos) > 1 {
					IconButton(c, p, ChevronRight, 44, "下一张", true, false, func() { step(1) })
				}
			})
		})
		if escape || back {
			l.Close()
			c.Invalidate()
		}
	})
}
