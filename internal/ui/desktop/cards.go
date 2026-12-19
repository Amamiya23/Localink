package desktop

import (
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/storage"
	blob "localink/internal/core/transfer"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

func (a *App) cardRow(p theme.Palette, quiet *ui.Signal[bool], item card, chat bool, highlight *regexp.Regexp) {
	local := item.OriginDeviceID == a.identity.DeviceID
	file := item.MsgType != storage.MessageMediaGroup && len(item.files) > 0 && item.TextContent == ""
	width := ui.NewMemo(func() float32 { return bubbleWidth(item, chat, local, file) })
	type source struct {
		name   string
		online bool
	}
	peer := ui.NewMemo(func() source {
		a.changed.Get()
		return source{a.sourceName(item), a.device(item.OriginDeviceID).online}
	})
	type state struct {
		local  storage.AttachmentLocal
		active *ui.Signal[blob.ActiveTransfer]
		failed bool
	}
	var files []*ui.Memo[state]
	for i := range item.files {
		files = append(files, ui.NewMemo(func() state {
			a.changed.Get()
			att := item.files[i]
			return state{att.Local, a.active[att.AttID], a.failed[att.AttID]}
		}))
	}
	ui.Dynamic(func() {
		peer.Get()
		for _, file := range files {
			file.Get()
		}
		a.drawCard(p, quiet, item, chat, local, file, width.Get(), highlight)
	})
}

func (a *App) drawCard(p theme.Palette, quiet *ui.Signal[bool], item card, chat, local, file bool, width float32, highlight *regexp.Regexp) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(6, contentInset)).Children(func() {
		bg := p.BGSurface
		if chat && local {
			ui.Spacer()
			bg = p.BGHover
		}
		// Scroll feedback belongs to the controls, not the photo or text subtree.
		drawFiles := func() {
			for _, att := range item.files {
				ui.Dynamic(func() { a.fileCard(p, quiet.Get(), item, att, chat, local, bg, highlight) })
			}
		}
		if file {
			ui.Column().Style(s.Width(width), s.MinWidth(0), s.Gap(8), s.Align(s.Stretch)).Children(drawFiles)
			return
		}
		if chat && item.MsgType == storage.MessageMediaGroup && item.TextContent == "" && len(item.files) > 0 {
			align := s.Start
			if local {
				align = s.End
			}
			ui.Column().Style(s.Width(width), s.MinWidth(0), s.Gap(6), s.Align(align)).
				PopoverMenu(components.Actions(a.cardActions(item))).Children(func() {
				a.gallery(p, item, width+28, quiet, highlight, local)
				label := formatTime(item.CreatedAt)
				if local {
					label += " · " + delivery(item)
				}
				theme.Technical(ui.Text(label)).Style(s.FontSize(theme.MetadataSize), s.TextColor(p.TextSecondary))
			})
			if !local {
				ui.Spacer()
			}
			return
		}
		if chat && item.MsgType == storage.MessageText && len(item.links) == 0 && item.ExtractedOTP == "" {
			textWidth := ui.ShapeText(item.TextContent, s.FontSize(theme.BodySize), 0).Width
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
		bubble := ui.Column().Style(s.Width(width), s.MinWidth(0), s.Padding(vertical, 14), s.Gap(gap), s.Align(s.Stretch), s.Background(bg), s.BorderWidth(1), s.BorderColor(border), s.Radius(12))
		bubble.PopoverMenu(components.Actions(actions))
		if a.search.query != "" {
			bubble.OnClick(func() { a.navigate(peerID(item.Message), item.MsgID) })
		}
		bubble.Children(func() {
			if !chat || !local {
				ui.Dynamic(func() { a.cardHeader(p, quiet.Get(), item, chat, actions) })
			}
			if item.TextContent != "" {
				body := ui.Column().Style(s.MinWidth(0), s.Align(s.Stretch)).Selectable().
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
				}).Children(func() {
					highlighted(p, item.TextContent, highlight).Style(s.FontSize(theme.BodySize), s.LineHeight(1.5), s.TextColor(p.TextPrimary), s.SelectionColor(p.BlueBG)).Lang("zh-CN")
				})
			}
			for _, raw := range item.links {
				address, err := url.Parse(raw)
				if err != nil || address.Host == "" || (address.Scheme != "http" && address.Scheme != "https") {
					continue
				}
				ui.Row().Key(raw).Style(s.Gap(6), s.MinWidth(0), s.Align(s.Center)).Children(func() {
					components.Icon(components.ExternalLink, 13, p.BlueText)
					theme.Technical(ui.Link(raw, "")).Style(s.FontSize(theme.ControlSize), s.TextColor(p.BlueText), s.MinWidth(0),
						s.SingleLine(true), s.Ellipsis("…")).FocusRingColor(p.BlueFocus).
						OnClick(func() { a.fail("打开链接", mygo.Shell.OpenExternal(raw)) })
				})
			}
			if item.ExtractedOTP != "" {
				ui.Row().Children(func() {
					ui.Dynamic(func() { components.OTPCapsule(p, item.ExtractedOTP, quiet.Get(), a.copyText) })
				})
			}
			if item.MsgType == storage.MessageMediaGroup && len(item.files) > 0 {
				a.gallery(p, item, width, quiet, highlight, false)
			} else {
				drawFiles()
			}
			if chat && local {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					theme.Technical(ui.Text(formatTime(item.CreatedAt))).Style(s.SingleLine(true), s.NoShrink(true), s.FontSize(theme.MetadataSize), s.TextColor(p.TextSecondary))
					ui.Text("· "+delivery(item)).Style(s.FontSize(theme.MetadataSize), s.TextColor(p.TextSecondary))
					ui.Spacer()
					ui.Dynamic(func() {
						components.IconButton(p, components.More, 26, "内容操作", false, quiet.Get(), nil).
							PopoverMenuButton(components.Actions(actions), components.MenuButtonMotion(p))
					})
				})
			}
		})
		if chat && !local {
			ui.Spacer()
		}
	})
}

func bubbleWidth(item card, chat, local, file bool) float32 {
	c := ui.Current()
	width := c.Size().Get().Width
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

func (a *App) cardHeader(p theme.Palette, quiet bool, item card, chat bool, actions []components.Action) {
	ui.Row().Style(s.Height(26), s.Gap(7), s.Align(s.Center)).Children(func() {
		if !chat {
			d := a.device(item.OriginDeviceID)
			dot := p.BorderStrong
			if d.online || item.OriginDeviceID == a.identity.DeviceID {
				dot = p.GreenSolid
			}
			ui.Box().Style(s.Width(6), s.Height(6), s.NoShrink(true), s.Radius(3), s.Background(dot))
			if name := a.sourceName(item); name != "" {
				ui.Text(name+" ·").Style(s.MaxWidth(170), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(theme.MetadataSize), s.FontWeight(500), s.TextColor(p.TextSecondary))
			}
		}
		theme.Technical(ui.Text(formatTime(item.CreatedAt))).Style(s.SingleLine(true), s.NoShrink(true), s.FontSize(theme.MetadataSize), s.TextColor(p.TextSecondary))
		ui.Spacer()
		if a.search.query != "" {
			components.Button(p, "查看会话", false, quiet, func() { a.navigate(peerID(item.Message), item.MsgID) }).Style(s.Height(26))
		}
		if item.TextContent != "" {
			components.Button(p, "复制", false, quiet, func() { a.copyText(item.TextContent) }).
				Label("复制全文").Style(s.Height(26), s.Padding(0, 8), s.Radius(6))
		}
		if !chat && item.MsgType == storage.MessageMediaGroup && len(item.files) > 0 &&
			!slices.ContainsFunc(item.files, func(att storage.Attachment) bool { return att.Local.State != storage.Ready }) {
			components.StateBadge(p, components.Ready, "已就绪")
		}
		components.IconButton(p, components.More, 26, "内容操作", false, quiet, nil).
			PopoverMenuButton(components.Actions(actions), components.MenuButtonMotion(p))
	})
}

func highlighted(p theme.Palette, text string, matcher *regexp.Regexp) ui.Element {
	return components.HighlightedText(p, text, matcher)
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

func (a *App) fileCard(p theme.Palette, quiet bool, item card, att storage.Attachment, chat, local bool, bg s.Color, match *regexp.Regexp) {
	active, transferring := a.active[att.AttID]
	if transferring && a.isBatchedFile(att.AttID) {
		active, transferring = nil, false
	}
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
	b := ui.Column().Style(s.MinWidth(0), s.Padding(padding, 14), s.Gap(gap), s.Align(s.Stretch), s.Background(bg), s.BorderWidth(1), s.BorderColor(border), s.Radius(radius)).
		Label("打开文件 " + att.FileName).
		PopoverMenu(components.Actions(a.fileActions(item, att)))
	if ready || (!transferring && att.Local.State == storage.RemoteOnly) {
		var action func()
		switch {
		case ready:
			action = func() { a.openFile(att) }
		case att.Local.State == storage.RemoteOnly:
			action = func() { a.pull(att) }
		}
		a.fileDrag(b.FocusRingColor(p.BlueFocus), att, action)
		hover, pressed := p.BGHover, p.BGActive
		if bg == p.BGHover {
			hover, pressed = p.BGActive, p.BorderSubtle
		}
		components.ControlFeedback(b, bg, hover, pressed, quiet, 1)
	}
	b.Children(func() {
		ui.Row().Style(s.MinHeight(rowHeight), s.Gap(10), s.Align(s.Center)).Children(func() {
			if ready || (!transferring && att.Local.State == storage.RemoteOnly) {
				components.Icon(components.Grip, 15, p.TextMuted)
			}
			fileIcon(p, att, compact, rowHeight)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Row().Style(s.MinWidth(0), s.Gap(8), s.Align(s.Center)).Children(func() {
					fg := p.TextPrimary
					if missing {
						fg = p.TextSecondary
					}
					highlighted(p, att.FileName, match).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(theme.BodySize), s.FontWeight(600), s.TextColor(fg))
					if transferring {
						components.StateBadge(p, components.Transfer, func() string {
							return fmt.Sprintf("%.0f%%", components.TransferFraction(active.Get())*100)
						})
					} else {
						switch att.Local.State {
						case storage.Ready:
							components.StateBadge(p, components.Ready, "已就绪")
						case storage.LocalRef:
							components.StateBadge(p, components.Ready, "零副本")
						case storage.StagingTemp:
							components.StateBadge(p, components.Warning, "临时暂存")
						}
					}
				})
				var parts []string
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
				suffix := " · " + strings.Join(parts, " · ")
				theme.Technical(ui.Text(func() string {
					if !transferring {
						return components.Size(att.FileSize) + suffix
					}
					tr := active.Get()
					return components.Size(tr.BytesDone) + " / " + components.Size(tr.TotalBytes) + " · " + components.Size(tr.SpeedBPS) + "/s" + suffix
				})).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(theme.MetadataSize), s.TextColor(p.TextSecondary))
			})
			switch {
			case transferring:
				components.IconButton(p, components.Close, 28, "取消传输", true, quiet,
					func() { a.engine.CancelTransfer(att.AttID) })
			case ready:
				components.Button(p, "打开", true, quiet, func() { a.openFile(att) }).Style(s.MinWidth(52))
				components.IconButton(p, components.Folder, 32, "打开所在文件夹", true, quiet, func() {
					a.fail("打开所在文件夹", a.openPath(filepath.Dir(att.Local.Locator)))
				})
			case modified:
				a.modifiedAction(p, quiet, item, att)
			case missing:
				components.Button(p, "重新关联", false, quiet, func() { a.relink(att) })
			}
		})
		switch {
		case transferring:
			components.TransferTrack(p, p.BGHover, active).Style(s.Width(s.Fill))
		case att.Local.State == storage.RemoteOnly:
			a.attachmentState(p, quiet, item, att)
		case att.Local.State == storage.StagingTemp:
			ui.Text("待送达后自动释放").Style(s.FontSize(theme.MetadataSize), s.TextColor(p.AmberText))
		}
		if a.search.query != "" {
			ui.Row().Style(s.Justify(s.End)).Children(func() {
				components.Button(p, "查看会话", false, quiet, func() { a.navigate(peerID(item.Message), item.MsgID) })
			})
		}
	})
}

func fileIcon(p theme.Palette, att storage.Attachment, compact bool, size float32) {
	icon, bg, fg := components.File, p.BGHover, p.TextSecondary
	if compact {
		if att.Local.State == storage.SourceModified {
			components.Icon(components.WarningIcon, 15, p.AmberText)
		} else {
			components.Icon(components.MissingFile, 15, p.TextSecondary)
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
	ui.Row().Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Radius(9), s.Background(bg), s.Align(s.Center), s.Justify(s.Center)).
		Children(func() { components.Icon(icon, 18, fg) })
}

func (a *App) modifiedAction(p theme.Palette, quiet bool, item card, att storage.Attachment) ui.Element {
	label, action := "下载最新版", func() { a.pull(att) }
	if item.OriginDeviceID == a.identity.DeviceID && att.Local.Locator != "" {
		label = "发送最新版"
		action = func() {
			a.do("发送最新版", func() error {
				_, err := a.sendFilePaths(peerID(item.Message), []string{att.Local.Locator})
				return err
			})
		}
	}
	return components.WarningButton(p, label, quiet, action)
}

func (a *App) attachmentState(p theme.Palette, quiet bool, item card, att storage.Attachment) {
	if active, ok := a.active[att.AttID]; ok {
		ui.Row().Style(s.Gap(9), s.Align(s.Center)).Children(func() {
			components.TransferTrack(p, p.BGHover, active).Style(s.Grow(1), s.MinWidth(0))
			components.TransferLabel(active).
				Style(s.NoShrink(true), s.FontSize(theme.MetadataSize), s.TextColor(p.BlueText))
			components.IconButton(p, components.Close, 28, "取消传输", true, quiet, func() { a.engine.CancelTransfer(att.AttID) })
		})
		return
	}
	switch att.Local.State {
	case storage.Ready:
		ui.Row().Children(func() { components.StateBadge(p, components.Ready, "已就绪") })
	case storage.LocalRef:
		ui.Row().Children(func() { components.StateBadge(p, components.Neutral, "本机文件") })
	case storage.StagingTemp:
		ui.Row().Children(func() { components.StateBadge(p, components.Warning, "临时暂存 · 待送达后自动释放") })
	case storage.RemoteOnly:
		ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
			action := "下载"
			switch {
			case a.failed[att.AttID]:
				action = "重新下载"
				ui.Text("下载失败").Style(s.TextColor(p.RedText))
			case att.Local.PauseReason == blob.SafetyValve:
				reason := "剩余空间不足"
				if limit := setting[int64](a.settings, "storage.safety_valve_max_file_gb"); limit > 0 && (att.FileSize-1)>>30 >= limit {
					reason = "超过自动下载上限"
				}
				ui.Text(reason).Style(s.TextColor(p.AmberText))
			}
			components.Button(p, action, true, quiet, func() { a.pull(att) })
			theme.Technical(ui.Text(components.Size(att.FileSize))).Style(s.FontSize(theme.MetadataSize), s.TextColor(p.TextSecondary))
		})
	case storage.SourceModified:
		ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
			components.StateBadge(p, components.Warning, "源文件已修改")
			a.modifiedAction(p, quiet, item, att)
		})
	case storage.SourceMissing:
		ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
			components.StateBadge(p, components.Neutral, "源文件不可用")
			components.Button(p, "重新关联", false, quiet, func() { a.relink(att) })
		})
	}
}
