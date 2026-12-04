package desktop

import (
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/storage"
	blob "localink/internal/core/transfer"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

func (a *App) drawCard(c *ui.Context, p theme.Palette, quiet bool, item card, chat bool, highlight *regexp.Regexp) {
	local := item.OriginDeviceID == a.identity.DeviceID
	file := item.MsgType != storage.MessageMediaGroup && len(item.files) > 0 && item.TextContent == ""
	width := bubbleWidth(c, item, chat, local, file)
	ui.Row(c).FillWidth().Padding(6, contentInset).Children(func() {
		bg := p.BGSurface
		if chat && local {
			ui.Spacer(c)
			bg = p.BGHover
		}
		if file {
			ui.Column(c).Width(width).MinWidth(0).Gap(8).AlignItems(ui.Stretch).Children(func() {
				for _, att := range item.files {
					a.fileCard(c.Key(att.AttID), p, quiet, item, att, chat, local, bg, highlight)
				}
			})
			return
		}
		if chat && item.MsgType == storage.MessageMediaGroup && item.TextContent == "" && len(item.files) > 0 {
			align := ui.Start
			if local {
				align = ui.End
			}
			ui.Column(c).Width(width).MinWidth(0).Gap(6).AlignItems(align).
				PopoverMenu(components.Actions(a.cardActions(item)), components.MenuMotion(p)).Children(func() {
				a.gallery(c, p, item, width+28, quiet, highlight, local)
				label := formatTime(item.CreatedAt)
				if local {
					label += " · " + delivery(item)
				}
				theme.Technical(ui.Text(c, label)).FontSize(theme.MetadataSize).TextColor(p.TextSecondary)
			})
			if !local {
				ui.Spacer(c)
			}
			return
		}
		if chat && item.MsgType == storage.MessageText && len(item.links) == 0 && item.ExtractedOTP == "" {
			textWidth, _ := c.MeasureText(0, ui.Span{Text: item.TextContent, Size: theme.BodySize})
			width = min(width, max(220, textWidth+28))
		}
		actions := a.cardActions(item)
		border, gap, vertical := p.Divider, float32(9), float32(11)
		if chat {
			gap = 7
			if local {
				border, gap, vertical = p.BorderSubtle, 6, 10
			}
		}
		bubble := ui.Column(c).Width(width).MinWidth(0).Padding(vertical, 14).Gap(gap).
			AlignItems(ui.Stretch).Background(bg).Border(1, border).Radius(12)
		bubble.PopoverMenu(components.Actions(actions), components.MenuMotion(p))
		if a.search.query != "" {
			bubble.OnClick(func() { a.navigate(peerID(item.Message), item.MsgID) })
		}
		bubble.Children(func() {
			if !chat || !local {
				a.cardHeader(c, p, quiet, item, chat, actions)
			}
			if item.TextContent != "" {
				body := ui.Column(c).MinWidth(0).AlignItems(ui.Stretch).Selectable().
					CopyData(func(parts []ui.SelectedText) transfer.Data {
						selected := make([]string, 0, len(parts))
						for _, part := range parts {
							selected = append(selected, string([]rune(part.Text)[part.Start:part.End]))
						}
						a.toast.Show("已复制")
						a.invalidate()
						return transfer.TextData(strings.Join(selected, "\n"))
					})
				body.PopoverMenu(func(menu *ui.Menu) {
					components.Actions(actions)(menu)
					menu.Separator()
					menu.EditItems()
				}, components.MenuMotion(p)).Children(func() {
					highlighted(c, p, item.TextContent, highlight).FontSize(theme.BodySize).LineHeight(1.5).
						Lang("zh-CN").TextColor(p.TextPrimary).SelectionColor(p.BlueBG)
				})
			}
			for _, raw := range item.links {
				address, err := url.Parse(raw)
				if err != nil || address.Host == "" || (address.Scheme != "http" && address.Scheme != "https") {
					continue
				}
				ui.Row(c.Key(raw)).Gap(6).MinWidth(0).AlignItems(ui.Center).Children(func() {
					components.Icon(c, components.ExternalLink, 13, p.BlueText)
					theme.Technical(ui.Link(c, raw, "")).FontSize(13).TextColor(p.BlueText).MinWidth(0).
						SingleLine().Ellipsis("…").FocusRingColor(p.BlueFocus).
						OnClick(func() { a.fail("打开链接", mygo.Shell.OpenExternal(raw)) })
				})
			}
			if item.ExtractedOTP != "" {
				ui.Row(c).Children(func() { components.OTPCapsule(c, p, item.ExtractedOTP, quiet, a.copyText) })
			}
			if item.MsgType == storage.MessageMediaGroup && len(item.files) > 0 {
				a.gallery(c, p, item, width, quiet, highlight, false)
			} else {
				for _, att := range item.files {
					a.fileCard(c.Key(att.AttID), p, quiet, item, att, chat, local, bg, highlight)
				}
			}
			if chat && local {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					theme.Technical(ui.Text(c, formatTime(item.CreatedAt))).SingleLine().Shrink(0).FontSize(theme.MetadataSize).TextColor(p.TextSecondary)
					ui.Text(c, "· "+delivery(item)).FontSize(theme.MetadataSize).TextColor(p.TextSecondary)
					ui.Spacer(c)
					components.IconButton(c, p, components.More, 26, "内容操作", false, quiet, nil).
						PopoverMenuButton(components.Actions(actions), components.MenuButtonMotion(p))
				})
			}
		})
		if chat && !local {
			ui.Spacer(c)
		}
	})
}

func bubbleWidth(c *ui.Context, item card, chat, local, file bool) float32 {
	width, _ := c.Size()
	width -= sidebarWidth + 2*contentInset
	if !chat {
		return max(0, width)
	}
	limit := float32(460)
	if local {
		switch {
		case file:
			limit = 410
		case item.MsgType == storage.MessageText:
			limit = 360
		}
	}
	return min(limit, max(0, width))
}

func (a *App) sourceName(item card) string {
	if item.OriginDeviceID == a.identity.DeviceID {
		return setting[string](a.settings, "device.display_name")
	}
	return a.device(item.OriginDeviceID).DisplayName
}

func delivery(item card) string {
	if item.delivered {
		return "已送达"
	}
	return "待送达"
}

func (a *App) cardHeader(c *ui.Context, p theme.Palette, quiet bool, item card, chat bool, actions []components.Action) {
	ui.Row(c).Height(26).Gap(7).AlignItems(ui.Center).Children(func() {
		if !chat {
			d := a.device(item.OriginDeviceID)
			dot := p.BorderStrong
			if d.online || item.OriginDeviceID == a.identity.DeviceID {
				dot = p.GreenSolid
			}
			ui.Box(c).Size(6, 6).Shrink(0).Radius(3).Background(dot)
			if name := a.sourceName(item); name != "" {
				ui.Text(c, name+" ·").MaxWidth(170).MinWidth(0).SingleLine().Ellipsis("…").
					FontSize(theme.MetadataSize).FontWeight(500).TextColor(p.TextSecondary)
			}
		}
		theme.Technical(ui.Text(c, formatTime(item.CreatedAt))).SingleLine().Shrink(0).FontSize(theme.MetadataSize).TextColor(p.TextSecondary)
		ui.Spacer(c)
		if a.search.query != "" {
			components.Button(c, p, "查看会话", false, quiet, func() { a.navigate(peerID(item.Message), item.MsgID) }).Height(26)
		}
		if item.TextContent != "" {
			components.Button(c, p, "复制", false, quiet, func() { a.copyText(item.TextContent) }).
				Label("复制全文").Height(26).Padding(0, 8).Radius(6)
		}
		if !chat && item.MsgType == storage.MessageMediaGroup && len(item.files) > 0 &&
			!slices.ContainsFunc(item.files, func(att storage.Attachment) bool { return att.Local.State != storage.Ready }) {
			components.StateBadge(c, p, components.Ready, "已就绪")
		}
		components.IconButton(c, p, components.More, 26, "内容操作", false, quiet, nil).
			PopoverMenuButton(components.Actions(actions), components.MenuButtonMotion(p))
	})
}

func highlighted(c *ui.Context, p theme.Palette, text string, matcher *regexp.Regexp) ui.Element {
	return components.HighlightedText(c, p, text, matcher)
}

func (a *App) cardActions(item card) []components.Action {
	switch {
	case item.MsgType == storage.MessageMediaGroup && len(item.files) > 0:
		return a.photoActions(item, 0)
	case len(item.files) > 0:
		return a.fileActions(item, item.files[0])
	default:
		return []components.Action{{Label: "复制全文", Run: func() { a.copyText(item.TextContent) }}, a.hideAction(item)}
	}
}

func (a *App) hideAction(item card) components.Action {
	return components.Action{Label: "仅本机隐藏", Run: func() {
		a.do("隐藏内容", func() error { return a.engine.HideMessage(a.ctx, item.MsgID) })
	}}
}

func available(att storage.Attachment) bool {
	return att.Local.Locator != "" &&
		(att.Local.State == storage.Ready || att.Local.State == storage.LocalRef || att.Local.State == storage.StagingTemp)
}

func (a *App) fileActions(item card, att storage.Attachment) []components.Action {
	isLocal := available(att)
	actions := []components.Action{
		{Label: "打开", Run: func() { a.openFile(att) }, Disabled: !isLocal},
		{Label: "在文件夹中显示", Run: func() { a.reveal(att) }, Disabled: !isLocal},
		{Label: "另存为", Run: func() { a.save(att) }, Disabled: !isLocal},
	}
	if att.Local.State == storage.SourceMissing {
		actions = append(actions, components.Action{Label: "重新关联", Run: func() { a.relink(att) }})
	}
	return append(actions, a.hideAction(item))
}

func (a *App) fileCard(c *ui.Context, p theme.Palette, quiet bool, item card, att storage.Attachment, chat, local bool, bg ui.Color, match *regexp.Regexp) {
	active, transferring := a.active[att.AttID]
	ready := available(att) && !transferring
	modified := att.Local.State == storage.SourceModified
	missing := att.Local.State == storage.SourceMissing
	compact := !transferring && (modified || missing)

	rowHeight, radius := float32(44), float32(12)
	border := p.Divider
	if chat || transferring {
		rowHeight = 42
	}
	if chat && local {
		border = p.BorderSubtle
	}
	if compact {
		rowHeight, radius = 38, 10
	}
	if missing {
		bg = p.BGHover
	}
	padding, gap := float32(10), float32(8)
	if chat {
		gap = 6
		if local {
			padding = 9
		}
	}

	b := ui.Column(c).MinWidth(0).Padding(padding, 14).Gap(gap).AlignItems(ui.Stretch).
		Background(bg).Border(1, border).Radius(radius).
		Label("打开文件 "+att.FileName).
		PopoverMenu(components.Actions(a.fileActions(item, att)), components.MenuMotion(p))
	if ready || (!transferring && att.Local.State == storage.RemoteOnly) {
		var action func()
		switch {
		case ready:
			action = func() { a.openFile(att) }
		case att.Local.State == storage.RemoteOnly:
			action = func() { a.pull(att) }
		}
		a.fileDrag(b.FocusRingColor(p.BlueFocus), att, action)
		fill := bg
		if b.Pressed() || (!quiet && b.Hovered()) {
			fill = p.BGSidebar
		}
		b.Background(b.AnimateColor("file-fill", fill, ui.Animation{Duration: 110 * time.Millisecond}))
	}
	b.Children(func() {
		ui.Row(c).MinHeight(rowHeight).Gap(10).AlignItems(ui.Center).Children(func() {
			if ready || (!transferring && att.Local.State == storage.RemoteOnly) {
				components.Icon(c, components.Grip, 15, p.TextMuted)
			}
			fileIcon(c, p, att, compact, rowHeight)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
					fg := p.TextPrimary
					if missing {
						fg = p.TextSecondary
					}
					highlighted(c, p, att.FileName, match).MinWidth(0).SingleLine().Ellipsis("…").
						FontSize(theme.BodySize).FontWeight(600).TextColor(fg)
					if transferring {
						components.StateBadge(c, p, components.Transfer, fmt.Sprintf("%.0f%%", percent(active)*100))
					} else {
						switch att.Local.State {
						case storage.Ready:
							components.StateBadge(c, p, components.Ready, "已就绪")
						case storage.LocalRef:
							components.StateBadge(c, p, components.Ready, "零副本")
						case storage.StagingTemp:
							components.StateBadge(c, p, components.Warning, "临时暂存")
						}
					}
				})
				parts := []string{components.Size(att.FileSize)}
				if transferring {
					parts = []string{components.Size(active.BytesDone) + " / " + components.Size(active.TotalBytes), components.Size(active.SpeedBPS) + "/s"}
				}
				if !chat {
					if name := a.sourceName(item); name != "" {
						parts = append(parts, name)
					}
				} else if local {
					parts = append(parts, delivery(item))
				}
				switch {
				case !transferring && modified:
					parts = append(parts, "源文件已修改")
				case !transferring && missing:
					parts = append(parts, "源文件不可用")
				default:
					parts = append(parts, formatTime(item.CreatedAt))
				}
				theme.Technical(ui.Text(c, strings.Join(parts, " · "))).MinWidth(0).SingleLine().Ellipsis("…").
					FontSize(theme.MetadataSize).TextColor(p.TextSecondary)
			})
			switch {
			case transferring:
				components.IconButton(c, p, components.Close, 28, "取消传输", true, quiet,
					func() { a.engine.CancelTransfer(att.AttID) })
			case ready:
				components.Button(c, p, "打开", true, quiet, func() { a.openFile(att) }).MinWidth(52).Radius(7)
				components.IconButton(c, p, components.Folder, 32, "在文件夹中显示", true, quiet, func() { a.reveal(att) })
			case modified:
				a.modifiedAction(c, p, quiet, item, att).Radius(7)
			case missing:
				components.Button(c, p, "重新关联", false, quiet, func() { a.relink(att) }).Radius(7)
			}
		})
		switch {
		case transferring:
			progressTrack(c, p, percent(active))
		case att.Local.State == storage.RemoteOnly:
			a.attachmentState(c, p, quiet, item, att)
		case att.Local.State == storage.StagingTemp:
			ui.Text(c, "待送达后自动释放").FontSize(theme.MetadataSize).TextColor(p.AmberText)
		}
		if a.search.query != "" {
			ui.Row(c).Justify(ui.End).Children(func() {
				components.Button(c, p, "查看会话", false, quiet, func() { a.navigate(peerID(item.Message), item.MsgID) })
			})
		}
	})
}

func fileIcon(c *ui.Context, p theme.Palette, att storage.Attachment, compact bool, size float32) {
	icon, bg, fg := components.File, p.BGHover, p.TextSecondary
	if compact {
		if att.Local.State == storage.SourceModified {
			components.Icon(c, components.WarningIcon, 15, p.AmberText)
		} else {
			components.Icon(c, components.MissingFile, 15, p.TextSecondary)
		}
		return
	}
	switch strings.ToLower(filepath.Ext(att.FileName)) {
	case ".pdf":
		bg, fg = p.RedBG, p.RedText
	case ".mp4", ".mov", ".mkv", ".avi", ".webm", ".m4v":
		icon, bg, fg = components.Film, p.BlueBG, p.BlueText
	case ".zip", ".7z", ".rar", ".tar", ".gz":
		icon, bg, fg = components.Archive, p.BGSurface, p.TextPrimary
	}
	ui.Row(c).Size(size, size).Shrink(0).Radius(9).Background(bg).AlignItems(ui.Center).Justify(ui.Center).
		Children(func() { components.Icon(c, icon, 18, fg) })
}

func percent(active blob.ActiveTransfer) float64 {
	if active.TotalBytes <= 0 {
		return 0
	}
	return min(1, max(0, float64(active.BytesDone)/float64(active.TotalBytes)))
}

func progressTrack(c *ui.Context, p theme.Palette, progress float64) {
	ui.Box(c).FillWidth().Height(5).Radius(3).Background(p.BGHover).Draw(func(painter *ui.Painter, r ui.Rect) {
		r.W *= float32(progress)
		painter.Fill(r, p.BlueText, 3)
	}).Label("传输进度")
}

func (a *App) modifiedAction(c *ui.Context, p theme.Palette, quiet bool, item card, att storage.Attachment) ui.Element {
	label, action := "拉取最新版", func() { a.pull(att) }
	if item.OriginDeviceID == a.identity.DeviceID && att.Local.Locator != "" {
		label = "发送最新版"
		action = func() {
			a.do("发送最新版", func() error {
				_, err := a.sendFilePaths(peerID(item.Message), []string{att.Local.Locator})
				return err
			})
		}
	}
	return components.TintedButton(c, p, label, p.AmberBG, p.AmberText, quiet, action)
}

func (a *App) attachmentState(c *ui.Context, p theme.Palette, quiet bool, item card, att storage.Attachment) {
	if active, ok := a.active[att.AttID]; ok {
		progress := percent(active)
		ui.Row(c).Gap(9).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Children(func() { progressTrack(c, p, progress) })
			theme.Technical(ui.Text(c, fmt.Sprintf("%.0f%% · %s/s", progress*100, components.Size(active.SpeedBPS)))).
				Shrink(0).FontSize(theme.MetadataSize).TextColor(p.BlueText)
			components.IconButton(c, p, components.Close, 28, "取消传输", true, quiet, func() { a.engine.CancelTransfer(att.AttID) })
		})
		return
	}
	switch att.Local.State {
	case storage.Ready:
		ui.Row(c).Children(func() { components.StateBadge(c, p, components.Ready, "已就绪") })
	case storage.LocalRef:
		ui.Row(c).Children(func() { components.StateBadge(c, p, components.Neutral, "LOCAL_REF") })
	case storage.StagingTemp:
		ui.Row(c).Children(func() { components.StateBadge(c, p, components.Warning, "临时暂存 · 待送达后自动释放") })
	case storage.RemoteOnly:
		if att.Local.PauseReason == blob.SafetyValve {
			ui.ButtonBase(c).FillWidth().MinHeight(31).Padding(5, 9).Radius(6).Background(p.AmberBG).
				Label("已触发磁盘空间保护 · 点击手动拉取").FocusRingColor(p.BlueFocus).
				OnClick(func() { a.pull(att) }).Children(func() {
				ui.Text(c, "已触发磁盘空间保护 · 点击手动拉取").TextColor(p.AmberText)
			})
			return
		}
		ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
			if a.failed[att.AttID] {
				components.Button(c, p, "传输未完成 · 点击从头重试", false, quiet, func() { a.pull(att) })
			} else {
				components.Button(c, p, "拉取文件", true, quiet, func() { a.pull(att) })
			}
			theme.Technical(ui.Text(c, components.Size(att.FileSize))).FontSize(theme.MetadataSize).TextColor(p.TextSecondary)
		})
	case storage.SourceModified:
		ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
			components.StateBadge(c, p, components.Warning, "源文件已修改")
			a.modifiedAction(c, p, quiet, item, att)
		})
	case storage.SourceMissing:
		ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
			components.StateBadge(c, p, components.Neutral, "源文件不可用")
			components.Button(c, p, "重新关联", false, quiet, func() { a.relink(att) })
		})
	}
}
