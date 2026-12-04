package mobile

import (
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/mobilebridge"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

func (a *App) composer(c *ui.Context, p theme.Palette, peer string) {
	draft := a.drafts[peer]
	if draft == nil {
		draft = new(string)
		a.drafts[peer] = draft
	}
	ui.Row(c.Key(peer)).Height(54).Shrink(0).Padding(5, 7, 5, 9).Gap(7).Radius(27).AlignItems(ui.Center).
		Border(1, p.BorderSubtle).Background(p.BGSurface).Children(func() {
		components.TintedButton(c, p, "粘贴", p.AccentSoft, p.TextPrimary, false, func() { a.paste(peer, draft) }).
			Height(34).Radius(17).Shrink(0)
		send := func() { a.sendText(peer, draft, false) }
		input := ui.TextInput(c, draft).Grow(1).MinWidth(0).Height(40).Padding(0).FontSize(15).
			Background(ui.Transparent).Border(0, ui.Transparent).Label("消息输入").Lang("zh-CN").
			Placeholder("发送给 " + a.peerName(peer) + "…").OnSubmit(send)
		label, icon, action := "添加附件", components.Paperclip, func() {
			a.picker = true
			a.sheetOffset = ui.Point{}
		}
		if strings.TrimSpace(*draft) != "" {
			label, icon, action = "发送", components.Send, send
		}
		circleAction(c, p, label, icon, 38, action).Disabled(input.Composing())
	})
}

func circleAction(c *ui.Context, p theme.Palette, label string, icon *ui.SVG, size float32, action func()) ui.Element {
	button := ui.ButtonBase(c.Key(label)).Size(size, size).Shrink(0).Radius(size / 2).Label(label).
		FocusRingColor(p.BlueFocus).AlignItems(ui.Center).Justify(ui.Center).OnClick(action)
	return components.ControlFeedback(button, p.Accent, p.AccentHover, p.AccentHover, false, .95).Children(func() {
		components.Icon(c, icon, 17, p.AccentFG)
	})
}

func (a *App) openQuick() {
	a.quick = true
	a.sheetOffset = ui.Point{}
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
	a.sheetOffset = ui.Point{}
	a.sheetDragging = false
}

func (a *App) drawSheet(c *ui.Context, p theme.Palette, bottom float32) {
	ui.Overlay(c, func() {
		layer := ui.Column(c).Absolute().Top(0).Left(0).Fill().Modal().Label("发送面板").
			Justify(ui.End).AlignItems(ui.Center).OnClick(a.closeSheet)
		escape := layer.OverlayShortcut(0, ui.KeyEscape)
		layer.Children(func() {
			panel := ui.Column(c).FillWidth().MaxWidth(430).Padding(6, 16, 16+bottom).Gap(11).Radius(28).
				Background(p.BGSurface).Border(1, p.BorderSubtle).Shadow(0, 4, 16, 0, p.Shadow).
				AlignItems(ui.Stretch).OnClick(func() {}).Transition(ui.ElementTransition{
				Duration: 180 * time.Millisecond, ExitDuration: 140 * time.Millisecond,
				Enter: &ui.Motion{Y: 28, Opacity: .1}, Exit: &ui.Motion{Y: 28, Opacity: .1},
			})
			panel.Draggable(&a.sheetOffset, ui.DraggableOptions{
				Axis: ui.Vertical, Bounds: &ui.Rect{H: 330},
				Snap: func(point ui.Point) ui.Point {
					if point.Y >= 75 {
						a.closeSheet()
						c.Invalidate()
					}
					return ui.Point{}
				},
			}).Children(func() {
				handle := ui.Row(c).Height(20).AlignItems(ui.Center).Justify(ui.Center).Label("下拉关闭")
				a.swipeSheet(c, handle)
				handle.Children(func() {
					ui.Box(c).Size(36, 4).Radius(2).Background(p.BorderStrong)
				})
				title, peer := "选择附件", a.peer
				if a.quick {
					title, peer = "快速发送", a.target
				}
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					ui.Text(c, title).FontSize(21).Bold().Grow(1)
					components.IconButton(c, p, components.Close, 32, "关闭"+title, true, false, a.closeSheet).Radius(16)
				})
				if a.quick {
					a.targets(c, p)
				}
				ui.Row(c).FillWidth().Gap(9).Children(func() {
					if a.quick {
						sheetAction(c, p, "粘贴发送", components.Copy, true, peer != "", func() { a.paste(peer, nil) })
					}
					sheetAction(c, p, "相册媒体", components.Picture, false, peer != "", func() { a.choose(peer, true) })
					sheetAction(c, p, "选择文件", components.File, false, peer != "", func() { a.choose(peer, false) })
				})
				if a.quick {
					ui.Row(c).Height(62).Padding(9, 12).Gap(8).Radius(16).Background(p.BGSidebar).AlignItems(ui.Center).Children(func() {
						send := func() { a.sendText(peer, &a.quickText, true) }
						ui.TextInput(c, &a.quickText).Grow(1).MinWidth(0).Padding(0).Height(40).Background(ui.Transparent).
							Border(0, ui.Transparent).Label("快捷文本").Placeholder("输入文本或链接…").Lang("zh-CN").OnSubmit(send)
						components.Button(c, p, "发送", true, false, send).Radius(18).
							Disabled(peer == "" || strings.TrimSpace(a.quickText) == "")
					})
					if len(a.pendingShares) != 0 {
						components.Button(c, p, "发送系统分享", true, false, func() { a.sendShare(peer) }).Disabled(peer == "")
					}
				}
			})
		})
		if escape {
			a.closeSheet()
			c.Invalidate()
		}
	})
}

func (a *App) swipeSheet(c *ui.Context, handle ui.Element) {
	for _, touch := range handle.Touches() {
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
					c.Invalidate()
				}
			}
		}
	}
}

func (a *App) targets(c *ui.Context, p theme.Palette) {
	ui.Text(c, "发送给").FontSize(12).TextColor(p.TextSecondary)
	if len(a.conversations) == 0 {
		ui.Text(c, "还没有已配对设备").FontSize(14).TextColor(p.TextSecondary)
		return
	}
	ui.ScrollHorizontal(c).FillWidth().Height(40).Scrollbars(false).Children(func() {
		ui.Row(c).Height(38).Gap(8).AlignItems(ui.Center).Children(func() {
			for _, row := range a.conversations {
				peer := row.PeerDeviceID
				button := ui.ButtonBase(c.Key(peer)).Height(34).Padding(0, 10).Gap(6).Radius(17).Shrink(0).
					Label("发送给 " + row.PeerDisplayName).AlignItems(ui.Center).FocusRingColor(p.BlueFocus).OnClick(func() { a.target = peer })
				bg, fg := p.BGSidebar, p.TextPrimary
				if peer == a.target {
					bg, fg = p.Accent, p.AccentFG
				}
				button.Background(bg).Children(func() {
					statusDot(c, p, a.online[peer])
					components.Icon(c, components.DeviceIcon(row.PeerDeviceType), 13, fg)
					ui.Text(c, row.PeerDisplayName).FontSize(13).TextColor(fg)
				})
			}
		})
	})
}

func sheetAction(c *ui.Context, p theme.Palette, label string, icon *ui.SVG, accent, enabled bool, action func()) {
	bg, fg := p.BGSidebar, p.TextPrimary
	if accent {
		bg, fg = p.AccentSoft, p.TextPrimary
	}
	button := ui.ButtonBase(c.Key(label)).Grow(1).MinWidth(0).Height(76).Radius(16).Disabled(!enabled).
		Label(label).AlignItems(ui.Center).Justify(ui.Center).FocusRingColor(p.BlueFocus).OnClick(action)
	components.ControlFeedback(button, bg, p.BGHover, p.BGActive, false, .97).Children(func() {
		ui.Column(c).AlignItems(ui.Center).Gap(6).Children(func() {
			components.Icon(c, icon, 20, fg)
			ui.Text(c, label).FontSize(13).FontWeight(600).TextColor(fg)
		})
	})
}

func (a *App) sendText(peer string, draft *string, quick bool) {
	text := *draft
	if peer == "" || strings.TrimSpace(text) == "" || a.engine == nil {
		return
	}
	*draft = ""
	a.work("发送消息", func() error {
		_, err := a.engine.SendText(a.ctx, peer, text)
		a.post(func() {
			if err != nil && *draft == "" {
				*draft = text
			}
			if err == nil && quick && a.quick && a.target == peer && *draft == "" {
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

func (a *App) paste(peer string, draft *string) {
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
		switch {
		case len(payload.Files) != 0:
			_, err = a.engine.SendNativeFiles(a.ctx, peer, payload.Files)
		case len(image) != 0:
			_, err = a.engine.SendClipboardImage(a.ctx, peer, image)
		case strings.TrimSpace(payload.Text) != "" && draft != nil:
			a.post(func() { *draft += payload.Text })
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
