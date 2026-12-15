package mobile

import (
	"bytes"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	native "github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/mobilebridge"
	"localink/internal/core/photo"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

func (a *App) composer(p theme.Palette, peer string) {
	draft := a.drafts[peer]
	if draft == nil {
		draft = ui.NewSignal("")
		a.drafts[peer] = draft
	}
	ui.Row().Key(peer).Style(s.Height(54), s.NoShrink(true), s.Padding(5, 7, 5, 9), s.Gap(7), s.Radius(27), s.Align(s.Center), components.FieldFrame(p)).Children(func() {
		components.Button(p, "粘贴", false, false, func() { a.paste(peer, draft) }).
			Style(s.Height(34), s.Radius(17), s.NoShrink(true))
		send := func() { a.sendText(peer, draft, false) }
		input := ui.TextInput(draft)
		input.
			Placeholder("发送给 "+a.peerName(peer)+"…").OnSubmit(send).Style(s.Grow(1), s.MinWidth(0), s.Height(40), s.Padding(0), s.FontSize(theme.GroupSize), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent)).Label("消息输入").Lang("zh-CN")

		ui.DynamicOn(func() bool { return strings.TrimSpace(draft.Get()) != "" }, func(hasText bool) {
			label, icon, action := "添加附件", components.Paperclip, func() {
				a.picker = true
				a.invalidate()
			}
			if hasText {
				label, icon, action = "发送", components.Send, send
			}
			circleAction(p, label, icon, 38, action).Disabled(input.Composing)
		})
	})
}

func circleAction(p theme.Palette, label string, icon *ui.SVG, size float32, action func()) ui.Element {
	button := ui.ButtonBase().Key(label).Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Radius(size/2), s.Align(s.Center), s.Justify(s.Center)).Label(label).
		FocusRingColor(p.BlueFocus).OnClick(action)
	return components.ControlFeedback(button, p.Accent, p.AccentHover, p.AccentHover, false, .95).Children(func() {
		components.Icon(icon, 17, p.AccentFG)
	})
}

func (a *App) openQuick() {
	a.quick = true
	defer a.invalidate()
	a.target = ""
	best := int64(-1)
	for _, row := range a.conversations {
		peer := row.PeerDeviceID
		lastSeen := a.deviceInfo[peer].LastSeenAt
		if row.PeerDeviceType == "desktop" && a.online[peer] && lastSeen > best {
			a.target, best = peer, lastSeen
		}
	}
	if a.target == "" {
		for _, row := range a.conversations {
			if a.online[row.PeerDeviceID] {
				a.target = row.PeerDeviceID
				break
			}
		}
	}
	if a.target == "" && len(a.conversations) > 0 {
		a.target = a.conversations[0].PeerDeviceID
	}
}

func (a *App) closeSheet() {
	a.quick, a.picker = false, false
	a.sheetDragging = false
	a.invalidate()
}

func (a *App) drawSheet(p theme.Palette) {
	c := ui.Current()
	ui.Overlay(func() {
		layer := ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.End), s.Align(s.Center),
			s.Enter(s.Y(92), s.Scale(.96), s.Opacity(0)), s.Exit(s.Y(72), s.Scale(.98), s.Opacity(0)),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 240 * time.Millisecond, Ease: ui.EaseOut}, ExitDuration: 160 * time.Millisecond, Pose: true, Opacity: true})).Modal().Label("发送面板").
			OnClick(a.closeSheet)
		layer.OverlayShortcut(0, ui.KeyEscape, a.closeSheet).OverlayShortcut(0, ui.KeyBack, a.closeSheet)
		layer.Children(func() {
			panel := ui.Column().Style(s.Width(s.Fill), s.MaxWidth(430), s.Gap(11), s.Radius(28), s.Background(p.BGSurface), s.BorderWidth(1), s.BorderColor(p.BorderSubtle), s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: p.Shadow}), s.Align(s.Stretch),
				s.Padding(6, 16, 16, 16), s.PaddingBottom(func() float32 { return 16 + c.SafeArea().Get().Bottom })).OnClick(func() {})
			panel.Draggable(ui.NewSignal(ui.Point{}), ui.DraggableOptions{
				Axis: s.Vertical, Bounds: &ui.Rect{H: 330},
				Snap: func(point ui.Point) ui.Point {
					if point.Y >= 75 {
						a.closeSheet()
					}
					return ui.Point{}
				},
			}).Children(func() {
				handle := ui.Row().Style(s.Height(20), s.Align(s.Center), s.Justify(s.Center)).Label("下拉关闭")
				a.swipeSheet(handle)
				handle.Children(func() {
					ui.Box().Style(s.Width(36), s.Height(4), s.Radius(2), s.Background(p.BorderStrong))
				})
				type content struct {
					quick   bool
					target  string
					shares  int
					devices uint64
				}
				ui.DynamicOn(func() content {
					a.revision.Get()
					return content{a.quick, a.target, len(a.pendingShares), a.devicesLoaded}
				}, func(content) { a.sheetContent(p) })
			})
		})
	})
}

func (a *App) sheetContent(p theme.Palette) {
	title, peer := "选择附件", a.peer
	if a.quick {
		title, peer = "快速发送", a.target
	}
	ui.Row().Style(s.Align(s.Center)).Children(func() {
		ui.Text(title).Style(s.FontSize(20), s.FontWeight(600), s.Grow(1))
		components.IconButton(p, components.Close, 32, "关闭"+title, true, false, a.closeSheet).Style(s.Radius(16))
	})
	if a.quick {
		a.targets(p)
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(9)).Children(func() {
		if a.quick {
			sheetAction(p, "粘贴发送", components.Copy, true, peer != "", func() { a.paste(peer, nil) })
		}
		sheetAction(p, "相册媒体", components.Picture, false, peer != "", func() { a.choose(peer, true) })
		sheetAction(p, "选择文件", components.File, false, peer != "", func() { a.choose(peer, false) })
	})
	if a.quick {
		ui.Row().Style(s.Height(62), s.Padding(9, 12), s.Gap(8), s.Radius(16), s.Background(p.BGSidebar), s.Align(s.Center)).Children(func() {
			send := func() { a.sendText(peer, a.quickText, true) }
			ui.TextInput(a.quickText).
				Placeholder("输入文本或链接…").OnSubmit(send).Style(s.Grow(1), s.MinWidth(0), s.Padding(0), s.Height(40), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent)).Label("快捷文本").Lang("zh-CN")
			components.Button(p, "发送", true, false, send).Style(s.Radius(18)).
				Disabled(func() bool { return peer == "" || strings.TrimSpace(a.quickText.Get()) == "" })
		})
		if len(a.pendingShares) != 0 {
			components.Button(p, "发送系统分享", true, false, func() { a.sendShare(peer) }).Disabled(peer == "")
		}
	}
}

func (a *App) swipeSheet(handle ui.Element) {
	handle.OnTouch(func(touch ui.Touch) {
		switch touch.Phase {
		case ui.TouchBegan:
			if !a.sheetDragging {
				a.sheetTouch, a.sheetDragging = touch, true
			}
		case ui.TouchEnded, ui.TouchCanceled:
			if a.sheetDragging && touch.ID == a.sheetTouch.ID {
				a.sheetDragging = false
				if touch.Phase == ui.TouchEnded && touch.Y-a.sheetTouch.Y >= 60 {
					a.closeSheet()
				}
			}
		}
	})
}

func (a *App) targets(p theme.Palette) {
	ui.Text("发送给").Style(s.FontSize(12), s.TextColor(p.TextSecondary))
	if len(a.conversations) == 0 {
		ui.Text("还没有已配对设备").Style(s.FontSize(theme.BodySize), s.TextColor(p.TextSecondary))
		return
	}
	ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill), s.Height(40)).Scrollbars(false).Children(func() {
		ui.Row().Style(s.Height(38), s.Gap(8), s.Align(s.Center)).Children(func() {
			for _, row := range a.conversations {
				peer := row.PeerDeviceID
				button := ui.ButtonBase().Key(peer).Style(s.Height(34), s.Padding(0, 10), s.Gap(6), s.Radius(17), s.NoShrink(true), s.Align(s.Center)).Label("发送给 " + row.PeerDisplayName).FocusRingColor(p.BlueFocus).OnClick(func() { a.target = peer; a.invalidate() })
				bg, fg := p.BGSidebar, p.TextPrimary
				if peer == a.target {
					bg, fg = p.Accent, p.AccentFG
				}
				button.Style(s.Background(bg)).Children(func() {
					statusDot(p, a.online[peer])
					components.Icon(components.DeviceIcon(row.PeerDeviceType), 13, fg)
					ui.Text(row.PeerDisplayName).Style(s.FontSize(theme.ControlSize), s.TextColor(fg))
				})
			}
		})
	})
}

func sheetAction(p theme.Palette, label string, icon *ui.SVG, accent, enabled bool, action func()) {
	bg, fg := p.BGSidebar, p.TextPrimary
	if accent {
		bg, fg = p.AccentSoft, p.TextPrimary
	}
	button := ui.ButtonBase().Key(label).Style(s.Grow(1), s.MinWidth(0), s.Height(76), s.Radius(16), s.Align(s.Center), s.Justify(s.Center)).Disabled(!enabled).
		Label(label).FocusRingColor(p.BlueFocus).OnClick(action)
	components.ControlFeedback(button, bg, p.BGHover, p.BGActive, false, .97).Children(func() {
		ui.Column().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			components.Icon(icon, 20, fg)
			ui.Text(label).Style(s.FontSize(theme.ControlSize), s.FontWeight(600), s.TextColor(fg))
		})
	})
}

func (a *App) sendText(peer string, draft *ui.Signal[string], quick bool) {
	text := draft.Peek()
	if peer == "" || strings.TrimSpace(text) == "" || a.engine == nil {
		return
	}
	draft.Set("")
	a.work("发送消息", func() error {
		_, err := a.engine.SendText(a.ctx, peer, text)
		a.post(func() {
			if err != nil && draft.Peek() == "" {
				draft.Set(text)
			}
			if err == nil && quick && a.quick && a.target == peer && draft.Peek() == "" {
				a.closeSheet()
				a.notify("已发送给 " + a.peerName(peer))
			}
		})
		return err
	})
}

func (a *App) choose(peer string, media bool) {
	if peer == "" {
		return
	}
	if a.bridge == nil {
		a.notify("系统文件选择器不可用")
		return
	}
	pick := a.bridge.PickDocuments
	if media {
		pick = a.bridge.PickMedia
	}
	a.work("发送文件", func() error {
		files, err := pick(a.ctx)
		if err != nil || len(files) == 0 {
			return err
		}
		_, err = a.engine.SendNativeFiles(a.ctx, peer, files)
		if err == nil {
			a.post(func() {
				a.closeSheet()
				a.notify("已发送给 " + a.peerName(peer))
			})
		}
		return err
	})
}

func (a *App) paste(peer string, draft *ui.Signal[string]) {
	if peer == "" || a.engine == nil {
		return
	}
	a.work("粘贴", func() error {
		var payload mobilebridge.SharePayload
		var image []byte
		var err error
		if paste, ok := a.bridge.(mobilebridge.PasteControl); ok && a.bridge.HasNativePasteControl() {
			payload, err = paste.Paste(a.ctx)
			if err != nil && !errors.Is(err, mobilebridge.ErrUnsupported) {
				return err
			}
		}
		if payload.Text == "" && len(payload.Files) == 0 {
			data, err := mygo.Clipboard.Read(native.Text, native.PNG, native.FileList)
			if err != nil {
				return err
			}
			text, _ := data.Read(native.Text)
			payload.Text = string(text)
			if paths, err := data.Files(); err == nil {
				for _, path := range paths {
					payload.Files = append(payload.Files, mobilebridge.NativeFileRef{Locator: path})
				}
			}
			image, _ = data.Read(native.PNG)
		}
		if draft != nil && (len(payload.Files) > 0 || len(image) > 0) {
			var preview *ui.Bitmap
			if len(payload.Files) == 0 {
				img, decodeErr := png.Decode(bytes.NewReader(image))
				if decodeErr != nil {
					return errors.New("无法预览剪贴板图片")
				}
				preview = components.PhotoBitmap(img, components.GalleryBitmapEdge)
			} else if len(payload.Files) == 1 {
				preview = a.pastedImage(payload.Files[0])
			}
			a.post(func() {
				if a.page == chatScreen && a.peer == peer {
					a.previewPaste(peer, payload.Files, preview, func(files []mobilebridge.NativeFileRef) {
						a.work("发送附件", func() error { return a.sendPaste(peer, files, image) })
					})
				}
			})
			return nil
		}
		switch {
		case len(payload.Files) != 0 || len(image) != 0:
			err = a.sendPaste(peer, payload.Files, image)
		case strings.TrimSpace(payload.Text) != "" && draft != nil:
			a.post(func() { draft.Set(draft.Peek() + payload.Text) })
			return nil
		case strings.TrimSpace(payload.Text) != "":
			_, err = a.engine.SendText(a.ctx, peer, payload.Text)
		default:
			return errors.New("剪贴板没有可发送的内容")
		}
		if err == nil && draft == nil {
			a.post(a.closeSheet)
		}
		return err
	})
}

func (a *App) pastedImage(file mobilebridge.NativeFileRef) *ui.Bitmap {
	if !strings.HasPrefix(file.MIME, "image/") {
		return nil
	}
	if bridge, ok := a.bridge.(mobilebridge.ImagePreviewer); ok {
		if img, err := bridge.DecodeImagePreview(a.ctx, file.Locator, components.GalleryBitmapEdge); err == nil {
			return ui.NewBitmap(img)
		}
	}
	if file.Temporary {
		if f, err := os.Open(file.Locator); err == nil {
			defer f.Close()
			if img, err := photo.Decode(f); err == nil {
				return components.PhotoBitmap(img, components.GalleryBitmapEdge)
			}
		}
	}
	return nil
}

func (a *App) sendPaste(peer string, files []mobilebridge.NativeFileRef, image []byte) error {
	if len(files) > 0 {
		_, err := a.engine.SendNativeFiles(a.ctx, peer, files)
		return err
	}
	_, err := a.engine.SendClipboardImage(a.ctx, peer, image)
	return err
}

func (a *App) previewPaste(peer string, files []mobilebridge.NativeFileRef, preview *ui.Bitmap, send func([]mobilebridge.NativeFileRef)) {
	a.modal = func() {
		p := a.palette()
		components.Modal(p, "发送给 "+a.peerName(peer), 360, a.closeModal, func() {
			if preview != nil {
				ui.Image(preview).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(180))
			}
			for i, file := range files {
				name := file.Name
				if name == "" {
					name = filepath.Base(file.Locator)
				}
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					components.Icon(components.File, 18, p.TextSecondary)
					ui.Text(name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
					if len(files) > 1 {
						components.IconButton(p, components.Close, 36, "移除"+name, false, false, func() {
							files = slices.Delete(files, i, i+1)
							a.updateDialog()
						})
					}
				})
			}
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				components.Button(p, "取消", false, false, a.closeModal)
				components.Button(p, "发送", true, false, func() {
					a.closeModal()
					send(files)
				}).Label("发送附件")
			})
		})
	}
	a.updateDialog()
}

func (a *App) copyText(value string) {
	if value == "" {
		return
	}
	if err := mygo.Clipboard.Write(native.TextData(value)); err != nil {
		a.notify("复制失败")
		return
	}
	a.notify("已复制")
}

func (a *App) consumeShares() {
	if a.bridge == nil || a.consumingShares {
		return
	}
	a.consumingShares = true
	a.work("读取系统分享", func() error {
		payloads, err := a.bridge.ConsumePendingShares(a.ctx)
		a.post(func() {
			a.consumingShares = false
			if len(payloads) > 0 {
				a.pendingShares = append(a.pendingShares, payloads...)
				a.openQuick()
			}
		})
		return err
	})
}

func (a *App) sendShare(peer string) {
	if peer == "" || len(a.pendingShares) == 0 {
		return
	}
	payload := a.pendingShares[0]
	a.pendingShares = a.pendingShares[1:]
	a.work("发送系统分享", func() error {
		if strings.TrimSpace(payload.Text) != "" {
			if _, err := a.engine.SendText(a.ctx, peer, payload.Text); err != nil {
				a.post(func() { a.pendingShares = append([]mobilebridge.SharePayload{payload}, a.pendingShares...) })
				return err
			}
		}
		if len(payload.Files) != 0 {
			_, err := a.engine.SendNativeFiles(a.ctx, peer, payload.Files)
			if err != nil {
				return err
			}
		}
		a.post(func() {
			if len(a.pendingShares) == 0 {
				a.closeSheet()
			}
			a.notify("已发送给 " + a.peerName(peer))
		})
		return nil
	})
}
