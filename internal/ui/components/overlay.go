package components

import (
	"fmt"
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/identity"
	"localink/internal/ui/theme"
)

// BindBackdrop keeps the tint and dialog outside the blurred page.
func BindBackdrop(page ui.Element, p theme.Palette, open func() bool, changed func(bool)) {
	const radius = 5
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
	ModalWithIcon(p, nil, title, width, close, body)
}

func ModalWithIcon(p theme.Palette, icon *ui.SVG, title string, width float32, close func(), body func()) {
	modal(p, icon, title, "", width, close, body, nil)
}

// ModalWithFooter keeps the header and actions visible while the body scrolls.
func ModalWithFooter(p theme.Palette, title, detail string, width float32, close, body, footer func()) {
	modal(p, nil, title, detail, width, close, body, footer)
}

func modal(p theme.Palette, icon *ui.SVG, title, detail string, width float32, close, body, footer func()) {
	c := ui.Current()
	size := c.Size()
	ui.Overlay(func() {
		layer := ui.Column().Key(title).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Modal().Label(title).
			OnClick(close).Style(dialogTransition)
		layer.OverlayShortcut(0, ui.KeyEscape, close)
		layer.OverlayShortcut(0, ui.KeyBack, close)
		layer.Children(func() {
			ui.Column().Style(s.Width(width), s.MaxWidth(func() float32 { return max(0, size.Get().Width-48) }), s.MaxHeight(func() float32 { return max(0, size.Get().Height-48) }), s.Padding(18), s.Gap(14), s.Align(s.Stretch), s.Radius(16), s.BorderWidth(1), s.BorderColor(p.BorderSubtle), s.Background(p.BGSurface), s.Shadow(s.BoxShadow{Y: 16, Blur: 36, Color: p.Shadow})).
				OnClick(func() {}).Children(func() {
				ui.Row().Style(s.Height(32), s.NoShrink(true), s.Gap(8), s.Align(s.Center)).Children(func() {
					if icon != nil {
						ui.Box().Style(s.Width(32), s.Height(32), s.Radius(10), s.Background(p.BGHover), s.Align(s.Center), s.Justify(s.Center)).Children(func() { Icon(icon, 18, p.TextPrimary) })
					}
					ui.Text(title).Style(s.FontSize(16), s.FontWeight(600), s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
					if detail != "" {
						ui.Text(detail).Style(s.FontSize(theme.MetadataSize), s.TextColor(p.TextSecondary), s.NoShrink(true))
					}
					IconButton(p, Close, 32, "关闭"+title, false, false, close)
				})
				ui.ScrollView().Style(s.MinHeight(0), s.Width(s.Fill)).ScrollbarInsets(s.Pad(2, 2, 2, 0)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.FontSize(theme.BodySize), s.Gap(14), s.Align(s.Stretch)).Children(body)
				})
				if footer != nil {
					ui.Row().Style(s.NoShrink(true), s.Gap(8), s.Justify(s.End)).Children(footer)
				}
			})
		})
	})
}

func ConnectionInfo(p theme.Palette, deviceID string, port int, copyText func(string), close func()) {
	ModalWithIcon(p, Info, "本机连接信息", 360, close, func() {
		field := func(label, display, value string) {
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(label).Style(s.TextColor(p.TextSecondary), s.FontSize(theme.MetadataSize))
					theme.Technical(ui.Text(display)).Selectable()
				})
				IconButton(p, Copy, 32, "复制"+label, false, false, func() { copyText(value) })
			})
		}
		number := fmt.Sprint(port)
		field("监听端口", number, number)
		field("设备指纹", identity.ShortFingerprint(deviceID), deviceID)
	})
}

func ConfirmModal(p theme.Palette, title, text, confirm string, danger bool, close, accept func()) {
	Modal(p, title, 400, close, func() {
		ui.Text(text).Style(s.FontSize(theme.BodySize), s.LineHeight(1.4), s.TextColor(p.TextSecondary))
		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			Button(p, "取消", false, false, close)
			if danger {
				DangerButton(p, confirm, accept)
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
	diagnosticModal(p, kind, close, retry, nil)
}

func DiscoveryModal(p theme.Palette, close, retry, manual func()) {
	diagnosticModal(p, DiscoveryHelp, close, retry, manual)
}

func diagnosticModal(p theme.Palette, kind Diagnostic, close, retry, manual func()) {
	title, action := "找不到设备", "重新搜索"
	switch kind {
	case AllTimeout:
		title, action = "连接全部超时", "重试"
	case ConnectionRefused:
		title, action = "对方拒绝连接", "重试"
	}
	Modal(p, title, 430, close, func() {
		step := func(text string) {
			ui.Text(text).Style(s.FontSize(theme.BodySize), s.LineHeight(1.4), s.TextColor(p.TextSecondary))
		}
		step("1. 确认两台设备连到同一 Wi-Fi 或局域网。")
		step("2. 在另一台设备上打开 Localink，进入「添加设备」。")
		more := ui.NewSignal(false)
		ToolButton(p, ChevronDown, "更多排查方法", func() { more.Set(!more.Peek()) }).Style(s.AlignSelf(s.Start))
		ui.Show(more.Get, func() {
			step("避开访客 Wi-Fi，检查路由器是否启用了 AP 隔离或客户端隔离。")
			step("检查电脑防火墙是否允许 Localink 在专用网络接收入站连接。可在「设置 → 关于 → 连接信息」核对监听端口。")
		})
		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			if manual != nil {
				Button(p, "手动输入 IP", false, false, manual)
			}
			Button(p, action, true, false, retry)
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

func photoToolbarColor(p theme.Palette) s.Color {
	if p.Widgets().Dark {
		return p.BGHover
	}
	return p.BGSurface
}

func photoButton(p theme.Palette, icon *ui.SVG, label string, size float32, run func()) ui.Element {
	b := ui.ButtonBase().Label(label).FocusRingColor(p.BlueFocus).OnClick(run).
		Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Radius(size/2), s.Align(s.Center), s.Justify(s.Center))
	b.Tooltip(label)
	bg, hover := s.Transparent, p.BGActive
	if size > 36 {
		bg, hover = photoToolbarColor(p).Alpha(.9), p.BGActive
		b.Style(s.BorderWidth(1), s.BorderColor(p.Divider))
	}
	return ControlFeedback(b, bg, hover, p.ControlPressed, false, .94).Children(func() {
		Icon(icon, size/2, p.TextPrimary)
	})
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
	p := theme.Resolve(theme.System, c.Theme().Dark)
	toolbar := photoToolbarColor(p)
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
		layer := ui.Column().Key("lightbox").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill), s.Background(p.Canvas()), s.Padding(top, right, bottom, left), s.Align(s.Stretch)).Modal().Label("图片预览").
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
			if n < 2 {
				return
			}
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
			ui.Row().Style(s.Height(headerHeight), s.NoShrink(true), s.Background(toolbar), s.Padding(0, title.Right+margin, 0, title.Left+margin), s.Gap(8), s.Align(s.Center)).Children(func() {
				if !actions.Compact {
					photoButton(p, Back, "关闭", 36, dismiss)
				}
				name := ui.Text(photo.Name).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(theme.BodySize), s.TextColor(p.TextPrimary))
				if actions.Compact {
					name.Style(s.Grow(1))
					if actions.Copy != nil {
						IconButton(p, Copy, 44, "复制图片", true, copyDisabled, func() { actions.Copy(photo) })
					}
					IconButton(p, Close, 44, "关闭", true, false, dismiss)
					return
				}
				name.DragWindow()
				if len(l.Photos) > 1 {
					theme.Technical(ui.Textf("%d / %d", l.Index+1, len(l.Photos))).Style(s.NoShrink(true), s.FontSize(12), s.TextColor(p.TextSecondary))
				}
				ui.Box().Style(s.Grow(1), s.Height(s.Fill)).DragWindow()
				if actions.Copy != nil {
					photoButton(p, Copy, "复制图片", 36, func() { actions.Copy(photo) }).Disabled(copyDisabled)
				}
				if actions.Reveal != nil {
					photoButton(p, Folder, "在文件夹中显示", 36, func() { actions.Reveal(photo) }).Disabled(copyDisabled)
				}
				if title.Right > 0 {
					ui.Box().Style(s.Width(1), s.Height(18), s.Background(p.BorderSubtle))
				}
			})
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Margin(0, margin), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center)).
				OnClick(dismiss).Children(func() {
				if frame.Bitmap != nil {
					iw, ih := ui.ImageSize(frame.Bitmap)
					fitWidth := stageWidth
					if !actions.Compact && len(l.Photos) > 1 {
						fitWidth = max(1, stageWidth-2*(44+8))
					}
					fit := min(max(1, fitWidth-16)/iw, max(1, stageHeight-20)/ih)
					bounds := func(inset float32) s.Attr {
						return s.Dynamic(func() s.Attr {
							z := zoom.Get() * fit
							dw, dh := iw*z+2*inset, ih*z+2*inset
							return s.Of(s.Left((stageWidth-dw)/2), s.Top((stageHeight-dh)/2), s.Width(dw), s.Height(dh))
						})
					}
					// Draw the edge behind the bitmap so its pixels stay untouched.
					edge := ui.Box().Style(s.Position(s.Absolute), s.BorderWidth(1), s.BorderColor(p.BorderSubtle), bounds(1))
					if !p.Widgets().Dark {
						edge.Style(s.Shadow(s.BoxShadow{Y: 2, Blur: 7, Color: p.Shadow.Alpha(.08)}))
					}
					// Lay out at the actual zoomed size so the renderer samples
					// the source at that resolution.
					ui.Image(frame.Bitmap).Fit(ui.Contain).Key(photo.ID).Style(s.Position(s.Absolute), bounds(0)).OnClick(func() {})
				} else {
					ui.Text(frame.Status).Style(s.TextColor(p.TextSecondary)).OnClick(func() {})
				}
				if !actions.Compact && len(l.Photos) > 1 {
					photoButton(p, ChevronLeft, "上一张", 44, func() { step(-1) }).Style(s.Position(s.Absolute), s.Left(0), s.Top(stageHeight/2-22))
					photoButton(p, ChevronRight, "下一张", 44, func() { step(1) }).Style(s.Position(s.Absolute), s.Right(0), s.Top(stageHeight/2-22))
				}
			})
			if showStatus {
				ui.Row().Style(s.Height(statusHeight), s.NoShrink(true), s.Gap(12), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					if frame.Bitmap != nil {
						ui.Text(frame.Status).Style(s.FontSize(12), s.TextColor(p.TextSecondary))
					}
					if canLoad {
						Button(p, "下载原图", false, false, func() { actions.Load(photo) }).Style(s.Height(40))
					}
				})
			}
			ui.Row().Style(s.Height(footerHeight), s.NoShrink(true), s.Gap(10), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				if !actions.Compact {
					ui.Row().Style(s.Padding(2), s.Radius(20), s.Background(toolbar), s.BorderWidth(1), s.BorderColor(p.Divider), s.Align(s.Center)).Children(func() {
						photoButton(p, Minus, "缩小", 32, func() { scale(.8) }).Disabled(func() bool { return zoom.Get() <= .35 })
						reset := ui.ButtonBase().Label("适应窗口").OnClick(func() { l.Zoom = 1; zoom.Set(1) }).FocusRingColor(p.BlueFocus)
						reset.Tooltip("适应窗口")
						reset.Style(s.Width(58), s.Height(30), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Hover(s.Background(p.BGActive))).Children(func() {
							theme.Technical(ui.Text(func() string { return fmt.Sprintf("%.0f%%", 100*zoom.Get()) })).Style(s.FontSize(12), s.TextColor(p.TextPrimary))
						})
						photoButton(p, Plus, "放大", 32, func() { scale(1.25) }).Disabled(func() bool { return zoom.Get() >= 5 })
					})
					return
				}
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
