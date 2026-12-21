package mobile

import (
	"bufio"
	"bytes"
	"errors"

	"image"
	"image/png"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	native "github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/mobilebridge"
	"localink/internal/core/photo"
	"localink/internal/core/storage"
	blob "localink/internal/core/transfer"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

func (a *App) chat(p theme.Palette) {
	peer := a.peer
	band := func() float32 { a.revision.Get(); return headerBand(a.searchOpen) }
	ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		a.timeline(p, band)
		a.chatTopBar(p, band)
		topLayer(func() {
			type heading struct{ name, endpoint string }
			ui.DynamicOn(func() heading {
				a.revision.Get()
				endpoint := ""
				if !a.online[peer] {
					endpoint = "离线"
					if seen := a.deviceInfo[peer].LastSeenAt; seen > 0 {
						endpoint += " · 上次活跃 " + time.UnixMilli(seen).Format("01-02 15:04")
					}
				}
				return heading{a.peerName(peer), endpoint}
			}, func(h heading) {
				a.header(p, h.name, h.endpoint, func() { a.navigate(a.returnTab) }, func() {
					a.searchButton(p, "搜索此会话")
					components.IconButton(p, components.More, 36, "更多设备操作", true, false, func() { a.deviceMenu(peer) }).Style(s.Radius(18))
				})
			})
			a.searchField(p)
		})
	})
	a.composer(p, peer)
}

func (a *App) timeline(p theme.Palette, band func() float32) {
	type state struct{ empty, error, chat bool }
	ui.DynamicOn(func() state {
		a.revision.Get()
		return state{len(a.feed) == 0, a.feedErr != nil, a.page == chatScreen && a.searched == ""}
	}, func(state) {
		chat := a.page == chatScreen && a.searched == ""
		if a.feedErr != nil {
			a.empty(p, "读取内容失败", false, func() {
				components.Button(p, "重试", false, false, a.refreshFeed)
			})
			return
		}
		if len(a.feed) == 0 {
			ui.Dynamic(func() {
				a.revision.Get()
				text := "暂无内容"
				switch {
				case a.query != "" && (a.searched != a.wanted || !a.searchDue.IsZero()):
					text = "正在搜索…"
				case a.query != "":
					text = "没有匹配的内容"
				case chat:
					text = "粘贴内容或选择文件发送给 " + a.peerName(a.peer)
				}
				a.empty(p, text, false, nil)
			})
			return
		}
		container := ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch))
		container.Children(func() {
			more := func() bool { a.revision.Get(); return a.feedMore }
			if chat {
				ui.Show(more, func() { a.loadMore(p, "加载更早的内容") })
			}
			scroll := a.scroll
			quiet := ui.NewSignal(false)
			components.BindScrollQuiet(scroll, quiet)
			items := ui.NewMemoFunc(func() []feedCard { a.revision.Get(); return a.feed }, components.SameSnapshot[feedCard])
			c := ui.Current()
			width := ui.NewMemo(func() float32 { return min(430, c.Size().Get().Width-32) })
			list := ui.List(items, func(card feedCard) string { return card.MsgID }, func(card feedCard, row ui.ListRow) {
				ui.Dynamic(func() {
					a.card(p, card, chat, quiet, width.Get())
				})
				if a.page <= settingsScreen {
					ui.Show(func() bool { a.revision.Get(); return row.Index() == len(a.feed)-1 }, func() {
						ui.Show(more, func() { a.loadMore(p, "加载更多") })
						ui.Box().Style(s.Height(dockClearance))
					})
				}
			})
			a.list = list
			if chat {
				list.FollowEnd().FollowAnimation(components.ChatFollow)
			}
			safe := ui.Current().SafeArea()
			list.Scrollbars(false).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill),
				s.Dynamic(func() s.Attr {
					return s.Padding(contentTopInset(safe.Get().Top, band())+6, 0, 6, 0)
				})).TrackScroll(scroll).Label("内容列表")
			ui.Effect(func() {
				a.revision.Get()
				if a.scrollTo >= 0 {
					list.ScrollTo(a.scrollTo, a.scrollAlign)
					a.scrollTo = -1
				}
			})
			if !chat && a.page == chatScreen {
				ui.Show(more, func() { a.loadMore(p, "加载更多") })
			}
		})
	})
}

func (a *App) loadMore(p theme.Palette, label string) {
	components.Button(p, label, false, false, func() {
		a.feedLimit += 60
		a.list.HoldPlace()
		a.refreshFeed()
	}).Style(s.AlignSelf(s.Center))
}

func (a *App) card(p theme.Palette, card feedCard, chat bool, quiet *ui.Signal[bool], width float32) {
	local := card.OriginDeviceID == a.self
	if a.engine != nil {
		var unverified []string
		for _, att := range card.files {
			if att.Local.Locator != "" && !a.verified[att.AttID] {
				a.verified[att.AttID] = true
				unverified = append(unverified, att.AttID)
			}
		}
		a.engine.VerifyAttachmentsAsync(unverified)
	}
	align, bg, inset := s.Start, p.BGSurface, float32(0)
	if chat {
		inset = 32
		if local {
			align, bg = s.End, p.BGHover
		}
	}
	width = max(0, width-inset)
	if chat && card.MsgType == storage.MessageMediaGroup && card.TextContent == "" && len(card.files) > 0 {
		ui.Column().Style(s.Width(s.Fill), s.Padding(4, 0), s.Align(align)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(width), s.Gap(6), s.Align(align)).
				PopoverMenu(components.Actions(a.messageActions(card))).Children(func() {
				a.gallery(p, card.files, width, local)
				for _, att := range card.files {
					if !canOpenFile(att) {
						ui.Column().Key("attachment-"+att.AttID).Style(s.Width(s.Fill), s.Padding(11, 13), s.Gap(8), s.Radius(18), s.Background(bg), s.Align(s.Stretch)).Children(func() {
							a.fileCard(p, att, local, card.delivered, quiet)
						})
					}
				}
				label := clockLabel(card.CreatedAt)
				if local {
					state := "待送达"
					if card.delivered {
						state = "已送达"
					}
					label += " · " + state
				}
				theme.Technical(ui.Text(label)).Style(s.FontSize(11)).Style(s.TextColor(p.TextSecondary))
			})
		})
		return
	}
	if chat && card.MsgType == storage.MessageText && card.ExtractedOTP == "" && len(card.links) == 0 {
		textWidth := ui.ShapeText(card.TextContent, s.FontSize(theme.GroupSize), 0).Width
		width = min(width, max(190, textWidth+26))
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(4, 0), s.Align(align)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(width), s.Padding(11, 13), s.Gap(8), s.Radius(18), s.Background(bg), s.Align(s.Stretch)).PopoverMenu(components.Actions(a.messageActions(card))).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(7)).Children(func() {
				if !chat {
					peer := peerOf(card.Message)
					d := a.deviceInfo[peer]
					components.DevicePill(p, a.peerName(peer), d.DeviceType, a.online[peer])
				}
				theme.Technical(ui.Text(clockLabel(card.CreatedAt))).Style(s.FontSize(11)).Style(s.TextColor(p.TextSecondary))
				ui.Spacer()
				if chat && local {
					state := "待送达"
					if card.delivered {
						state = "已送达"
					}
					ui.Text(state).Style(s.FontSize(11), s.TextColor(p.TextSecondary))
				}
				if card.TextContent != "" {
					components.IconButton(p, components.Copy, 28, "复制全文", false, false, func() { a.copyText(card.TextContent) })
				}
			})
			if a.searched != "" {
				components.Button(p, "跳转到会话", false, false, func() { a.openChat(peerOf(card.Message), card.MsgID) }).Style(s.AlignSelf(s.Start)).Disabled(quiet)
			}
			a.messageText(p, card, quiet)
			if card.MsgType == storage.MessageMediaGroup && len(card.files) != 0 {
				a.gallery(p, card.files, max(0, width-26), false)
			}
			for _, att := range card.files {
				if card.MsgType != storage.MessageMediaGroup || !canOpenFile(att) {
					a.fileCard(p, att, local, card.delivered, quiet)
				}
			}
		})
	})
}

func canOpenFile(att storage.Attachment) bool {
	return att.Local.State == storage.Ready || att.Local.State == storage.LocalRef || att.Local.State == storage.StagingTemp
}

func (a *App) messageActions(card feedCard) []components.Action {
	items := make([]components.Action, 0, 4)
	if card.TextContent != "" {
		items = append(items, components.Action{Label: "复制全文", Run: func() { a.copyText(card.TextContent) }})
	}
	if len(card.files) != 0 {
		att := card.files[0]
		if card.MsgType == storage.MessageMediaGroup {
			items = append(items, components.Action{Label: "灯箱预览", Run: func() { a.openPreview(card.files, 0) }})
		} else if canOpenFile(att) {
			items = append(items, components.Action{Label: "打开", Run: func() { a.openFile(att) }})
			if !mobilebridge.IsNativeLocator(att.Local.Locator) {
				items = append(items, components.Action{Label: "另存为", Run: func() {
					a.work("另存为", func() error {
						_, err := mygo.Dialog.SaveCopy(att.Local.Locator, att.FileName)
						return err
					})
				}})
			}
		}
	}
	return append(items, components.Action{Label: "仅在本机隐藏", Run: func() {
		if a.engine != nil {
			a.work("隐藏消息", func() error { return a.engine.HideMessage(a.ctx, card.MsgID) })
		}
	}})
}

func (a *App) messageText(p theme.Palette, card feedCard, quiet *ui.Signal[bool]) {
	if card.TextContent == "" {
		return
	}
	if len(card.links) != 1 || strings.TrimSpace(card.TextContent) != card.links[0] {
		components.HighlightedText(p, card.TextContent, a.searchMatch).Style(s.FontSize(theme.GroupSize)).
			Style(s.TextColor(p.TextPrimary)).Style(s.LineHeight(1.45)).Selectable()
	}
	for _, url := range card.links {
		theme.Technical(ui.Link(url, "").Key(url)).Style(s.MinWidth(0)).Style(s.FontSize(theme.ControlSize)).Style(s.TextColor(p.BlueText)).
			OnClick(func() { a.work("打开链接", func() error { return mygo.Shell.OpenExternal(url) }) })
	}
	if card.ExtractedOTP != "" {
		ui.Dynamic(func() { components.OTPCapsule(p, card.ExtractedOTP, quiet.Get(), a.copyText) })
	}
}

func (a *App) fileCard(p theme.Palette, att storage.Attachment, local, delivered bool, quiet *ui.Signal[bool]) {
	type status struct {
		active *ui.Signal[blob.ActiveTransfer]
		failed bool
	}
	ui.DynamicOn(func() status {
		a.revision.Get()
		return status{a.active[att.AttID], a.failed[att.AttID]}
	}, func(st status) {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			icon, fg := components.File, p.TextPrimary
			switch {
			case att.Local.State == storage.SourceMissing:
				icon, fg = components.MissingFile, p.TextMuted
			case strings.HasPrefix(att.MIMEType, "video/"):
				icon = components.Film
			}
			ui.Row().Style(s.Width(40), s.Height(40), s.NoShrink(true), s.Radius(12), s.Align(s.Center), s.Justify(s.Center), s.Background(p.BGHover)).Children(func() {
				components.Icon(icon, 18, fg)
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				components.HighlightedText(p, att.FileName, a.searchMatch).Style(s.FontSize(theme.BodySize), s.FontWeight(s.Bold), s.TextColor(fg))
				theme.Technical(ui.Text(components.Size(att.FileSize))).Style(s.FontSize(11)).Style(s.TextColor(p.TextSecondary))
			})
		})
		if active := st.active; active != nil {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				components.TransferTrack(p, p.BlueBG, active).Style(s.Grow(1))
				components.TransferLabel(active).Style(s.FontSize(11))
				components.IconButton(p, components.Close, 30, "取消传输", false, false, func() {
					a.engine.CancelTransfer(att.AttID)
				})
			})
			return
		}
		switch att.Local.State {
		case storage.RemoteOnly:
			action := "下载"
			if st.failed {
				action = "重新下载"
				ui.Text("下载失败").Style(s.FontSize(12), s.TextColor(p.RedText))
			}
			components.Button(p, action+"（"+components.Size(att.FileSize)+"）", true, false, func() { a.pull(att) }).
				Style(s.Width(s.Fill)).Disabled(quiet)
		case storage.SourceModified:
			components.StateBadge(p, components.Warning, "源文件已更新")
			if att.Local.Locator == "" {
				components.Button(p, "下载最新版", true, false, func() { a.pull(att) }).Style(s.Width(s.Fill))
			}
		case storage.SourceMissing:
			label := "原文件已移动或删除"
			if att.Local.Tier == storage.TierSystemAlbum {
				label = "已在系统相册中删除"
			} else if delivered && att.EphemeralSource {
				label = "暂存已释放"
			}
			ui.Text(label).Style(s.FontSize(12), s.TextColor(p.TextSecondary))
			if a.bridge != nil && att.Local.Tier != storage.TierSystemAlbum && (local || att.FullBlake3 != "") {
				components.Button(p, "重新关联", false, false, func() { a.relink(att) }).Style(s.AlignSelf(s.Start))
			}
		case storage.Ready, storage.LocalRef, storage.StagingTemp:
			if att.Local.Tier == storage.TierSystemAlbum {
				components.StateBadge(p, components.Ready, "系统相册")
			}
			components.Button(p, "打开", true, false, func() { a.openFile(att) }).Style(s.AlignSelf(s.Start))
		}
	})
}

func (a *App) pull(att storage.Attachment) {
	a.work("下载文件", func() error { return a.engine.DownloadAttachment(att.AttID) })
}

func (a *App) openFile(att storage.Attachment) {
	a.work("打开文件", func() error {
		if !mobilebridge.IsNativeLocator(att.Local.Locator) {
			if bridge, ok := a.bridge.(mobilebridge.OpenLocalFile); ok {
				return bridge.OpenLocalFile(a.ctx, att.Local.Locator, att.MIMEType)
			}
			return mygo.Shell.OpenPath(att.Local.Locator)
		}
		if bridge, ok := a.bridge.(mobilebridge.OpenFile); ok {
			return bridge.OpenFile(a.ctx, att.Local.Locator, att.MIMEType)
		}
		return mobilebridge.ErrUnsupported
	})
}

func (a *App) relink(att storage.Attachment) {
	a.work("重新关联", func() error {
		refs, err := a.bridge.PickDocuments(a.ctx)
		if err != nil || len(refs) == 0 {
			return err
		}
		return a.engine.RelinkNativeAttachment(a.ctx, att.AttID, refs[0])
	})
}

func (a *App) gallery(p theme.Palette, files []storage.Attachment, width float32, rightAligned bool) {
	for _, att := range files {
		if att.Local.Tier == storage.TierSystemAlbum {
			components.StateBadge(p, components.Ready, "系统相册")
			break
		}
	}
	justify := s.Start
	if rightAligned {
		justify = s.End
	}
	for index := 0; index < min(4, len(files)); index++ {
		att := files[index]
		ui.Row().Key("photo-row-"+att.AttID).Style(s.Width(s.Fill), s.NoShrink(true), s.Justify(justify)).Children(func() {
			image := a.galleryImage(att, components.GalleryPixels(att, width))
			ui.Dynamic(func() {
				thumb := image.Get()
				cell := ui.ButtonBase().Key(att.AttID).Style(s.Radius(12), s.Overflow(s.Clip), s.Background(p.BGHover), s.Align(s.Center), s.Justify(s.Center)).Label(att.FileName).FocusRingColor(p.BlueFocus).
					OnClick(func() { a.openPreview(files, index) })
				imageWidth, imageHeight := components.PhotoSize(att, thumb, width, components.GalleryPhotoHeight)
				cell.Style(s.Width(imageWidth), s.Height(imageHeight), s.NoShrink(true))
				if thumb != nil {
					cell.Draw(func(painter *ui.Painter, r ui.Rect) {
						painter.Clip(r, 12, func() { painter.Image(thumb, r, ui.Contain) })
					})
				}
				cell.Children(func() {
					if thumb == nil {
						components.Icon(components.Picture, 24, p.TextMuted)
					}
					if index == 3 && len(files) > 4 {
						ui.Textf("+%d", len(files)-4).Style(s.Position(s.Absolute), s.Right(5), s.Bottom(5), s.Padding(3, 7), s.Radius(10), s.TextColor(p.AccentFG), s.Background(p.Accent))
					}
				})
			})
		})
	}
}

func (a *App) galleryImage(att storage.Attachment, pixels int) *ui.Signal[*ui.Bitmap] {
	image := ui.NewSignal[*ui.Bitmap](nil)
	a.run(func() {
		var bitmap *ui.Bitmap
		if bridge, ok := a.bridge.(mobilebridge.ImagePreviewer); ok && att.Local.Locator != "" {
			if img, err := bridge.DecodeImagePreview(a.ctx, att.Local.Locator, max(pixels, components.GalleryBitmapEdge)); err == nil {
				bitmap = ui.NewBitmap(img)
			}
		}
		if bitmap == nil {
			bitmap = a.cachedThumbnail(att.ThumbHash)
		}
		if bitmap != nil {
			a.dispatch(func() {
				if a.ctx.Err() == nil {
					image.Set(bitmap)
				}
			})
		}
	})
	return image
}

func (a *App) openPreview(files []storage.Attachment, index int) {
	photos := make([]components.Photo, 0, len(files))
	a.photos = make(map[string]storage.Attachment, len(files))
	for _, att := range files {
		photos = append(photos, components.Photo{ID: att.AttID, Name: att.FileName})
		a.photos[att.AttID] = att
	}
	a.fullKey, a.fullPhoto = photoKey{}, components.PhotoFrame{}
	a.preview.Open(photos, index)
	a.invalidate()
}

func (a *App) photo(photo components.Photo) storage.Attachment {
	for _, card := range a.feed {
		for _, att := range card.files {
			if att.AttID == photo.ID {
				return att
			}
		}
	}
	return a.photos[photo.ID]
}

type photoKey struct {
	id, locator, thumb string
	state              storage.LocalState
	thumbnailRevision  uint64
}

func (a *App) photoKey(att storage.Attachment) photoKey {
	return photoKey{att.AttID, att.Local.Locator, att.ThumbHash, att.Local.State, a.thumbRevision}
}

func (a *App) cachedThumbnail(hash string) *ui.Bitmap {
	if hash == "" || a.engine == nil {
		return nil
	}
	data, err := a.engine.Thumbnail(hash)
	if err != nil {
		return nil
	}
	return components.ThumbnailBitmap(data)
}

func (a *App) previewFrame(att storage.Attachment) components.PhotoFrame {
	key := a.photoKey(att)
	if a.fullKey != key {
		a.fullKey, a.fullPhoto = key, components.PhotoFrame{Status: "正在加载图片…"}
		a.run(func() {
			frame := components.PhotoFrame{}
			if att.Local.Locator != "" {
				if img, err := a.readPreviewPhoto(att); err == nil {
					frame.Bitmap = components.PhotoBitmap(img, components.PreviewBitmapEdge)
				}
			}
			if frame.Bitmap == nil {
				frame.Status = "图片预览不可用"
				if bitmap := a.cachedThumbnail(att.ThumbHash); bitmap != nil {
					frame = components.PhotoFrame{Bitmap: bitmap, Status: "缩略图"}
				}
			}
			a.post(func() {
				if a.fullKey == key && a.preview.Active() {
					a.fullPhoto = frame
				}
			})
		})
	}
	frame := a.fullPhoto
	if _, pulling := a.active[att.AttID]; pulling && att.Local.Locator == "" {
		frame.Status = "正在下载原图…"
	}
	return frame
}

func (a *App) drawPreview() {
	a.preview.Draw(components.PhotoActions{
		Compact: true,
		Changed: a.invalidate,
		Image: func(photo components.Photo) components.PhotoFrame {
			return a.previewFrame(a.photo(photo))
		},
		CanLoad: func(photo components.Photo) bool {
			att := a.photo(photo)
			_, active := a.active[att.AttID]
			return !active && (att.Local.State == storage.RemoteOnly || att.Local.State == storage.SourceModified && att.Local.Locator == "")
		},
		Load: func(photo components.Photo) { a.pull(a.photo(photo)) },
		CanCopy: func(photo components.Photo) bool {
			return a.photo(photo).Local.Locator != ""
		},
		Copy: func(photo components.Photo) {
			att := a.photo(photo)
			a.work("复制图片", func() error {
				img, err := a.readPhoto(att)
				if err != nil {
					img, err = a.readPreviewPhoto(att)
				}
				if err != nil {
					return err
				}
				var out bytes.Buffer
				if err := png.Encode(&out, img); err != nil {
					return err
				}
				return mygo.Clipboard.Write(native.New(native.NewItem(native.Bytes(native.PNG, out.Bytes()))))
			})
		},
	})
}

func (a *App) readPreviewPhoto(att storage.Attachment) (image.Image, error) {
	if bridge, ok := a.bridge.(mobilebridge.ImagePreviewer); ok && att.Local.Locator != "" {
		return bridge.DecodeImagePreview(a.ctx, att.Local.Locator, components.PreviewBitmapEdge)
	}
	return a.readPhoto(att)
}

func (a *App) readPhoto(att storage.Attachment) (image.Image, error) {
	path := att.Local.Locator
	if path == "" {
		return nil, errors.New("请先下载原图")
	}
	var open func() (io.Reader, func(), error)
	if mobilebridge.IsNativeLocator(path) {
		if a.bridge == nil {
			return nil, mobilebridge.ErrUnsupported
		}
		open = func() (io.Reader, func(), error) {
			source := &mobilebridge.ChunkReader{Context: a.ctx, Bridge: a.bridge, Locator: path}
			return bufio.NewReaderSize(source, 256<<10), func() {}, nil
		}
	} else {
		open = func() (io.Reader, func(), error) {
			f, err := os.Open(path)
			return f, func() { _ = f.Close() }, err
		}
	}
	r, closeReader, err := open()
	if err != nil {
		return nil, err
	}
	cfg, _, err := image.DecodeConfig(r)
	closeReader()
	if err != nil {
		return nil, err
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > (32<<20)/cfg.Height {
		return nil, errors.New("图片超出预览尺寸上限")
	}
	r, closeReader, err = open()
	if err != nil {
		return nil, err
	}
	defer closeReader()
	return photo.Decode(r)
}

func (a *App) deviceMenu(peer string) {
	defer a.updateDialog()
	d := a.deviceInfo[peer]
	a.modal = func() {
		p := a.palette()
		components.Modal(p, a.peerName(peer), 360, a.closeModal, func() {
			components.Button(p, "设备详情", false, false, func() {
				defer a.updateDialog()
				a.modal = func() {
					p := a.palette()
					components.Modal(p, "设备详情", 360, a.closeModal, func() {
						ui.Text(d.DisplayName).Style(s.FontSize(17), s.FontWeight(600), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
						if d.LastKnownIP != "" {
							theme.Technical(ui.Text(net.JoinHostPort(d.LastKnownIP, strconv.Itoa(d.LastKnownPort)))).Selectable()
						}
						if d.LastSeenAt > 0 {
							ui.Text("上次活跃 " + time.UnixMilli(d.LastSeenAt).Format("01-02 15:04")).Style(s.TextColor(p.TextSecondary))
						}
						theme.Technical(ui.Text(d.DeviceID)).Style(s.FontSize(12)).Selectable()
					})
				}
			})
			components.Button(p, "重命名", false, false, func() {
				a.editName("重命名设备", d.DisplayName, func(name string) error { return a.engine.RenameDevice(a.ctx, peer, name) })
			})
			components.DangerButton(p, "解除信任", func() {
				defer a.updateDialog()
				a.modal = func() {
					components.ConfirmModal(a.palette(), "解除信任", "断开连接并停止接收。日后可重新配对。", "解除信任", true, a.closeModal, func() {
						a.closeModal()
						a.work("解除信任", func() error { return a.engine.UnpairDevice(a.ctx, peer) })
					})
				}
			})
		})
	}
}
