package mobile

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/mobilebridge"
	"localink/internal/core/storage"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

func (a *App) chat(c *ui.Context, p theme.Palette) {
	peer := a.peer
	d := a.deviceInfo[peer]
	endpoint := "离线"
	if a.online[peer] {
		endpoint = "在线"
		if d.LastKnownIP != "" {
			endpoint += " · " + net.JoinHostPort(d.LastKnownIP, strconv.Itoa(d.LastKnownPort))
		}
	}
	a.header(c, p, a.peerName(peer), endpoint, func() { a.navigate(a.returnTab) }, func() {
		a.searchButton(c, p, "搜索此会话")
		components.IconButton(c, p, components.More, 36, "更多设备操作", true, false, func() { a.deviceMenu(peer) }).Radius(18)
	})
	a.searchField(c, p)
	a.timeline(c, p)
	a.composer(c, p, peer)
}

func (a *App) timeline(c *ui.Context, p theme.Palette) {
	if math.Abs(float64(a.scroll.Y-a.lastY)) > .5 {
		a.lastY, a.quietUntil = a.scroll.Y, c.Now().Add(160*time.Millisecond)
	}
	a.quiet = c.Now().Before(a.quietUntil)
	if a.quiet {
		c.After(a.quietUntil.Sub(c.Now()))
	}
	chat := a.page == chatScreen && a.searched == ""
	if a.feedErr != nil {
		a.empty(c, p, "读取内容失败", false, func() {
			components.Button(c, p, "重试", false, false, a.refreshFeed)
		})
		return
	}
	if len(a.feed) == 0 {
		text := "暂无内容"
		switch {
		case a.query != "" && (a.searched != a.wanted || !a.searchDue.IsZero()):
			text = "正在搜索…"
		case a.query != "":
			text = "没有匹配的内容"
		case chat:
			text = "粘贴内容或选择文件发送给 " + a.peerName(a.peer)
		}
		a.empty(c, p, text, false, nil)
		return
	}
	container := ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch)
	container.Children(func() {
		if a.feedMore && chat {
			a.loadMore(c, p, "加载更早的内容")
		}
		ui.List(c, &a.list, len(a.feed)).Grow(1).MinHeight(0).FillWidth().Padding(6, 0).TrackScroll(&a.scroll).
			Label("内容列表").ItemKey(func(i int) any { return a.feed[i].MsgID }).Rows(func(row ui.ListRow) {
			a.card(row.Context, p, a.feed[row.Index], chat)
		})
		if a.feedMore && !chat {
			a.loadMore(c, p, "加载更多")
		}
	})
}

func (a *App) loadMore(c *ui.Context, p theme.Palette, label string) {
	components.Button(c, p, label, false, false, func() {
		a.feedLimit += 60
		a.list.HoldPlace()
		a.refreshFeed()
	}).AlignSelf(ui.Center)
}

func (a *App) card(c *ui.Context, p theme.Palette, card feedCard, chat bool) {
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
	align, bg, inset := ui.Start, p.BGSurface, float32(0)
	if chat {
		inset = 32
		if local {
			align, bg = ui.End, p.BGHover
		}
	}
	width, _ := c.Size()
	width = max(0, min(430, width-32)-inset)
	if chat && card.MsgType == storage.MessageMediaGroup && card.TextContent == "" && len(card.files) > 0 {
		ui.Column(c).FillWidth().Padding(4, 0).AlignItems(align).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(width).Gap(6).AlignItems(align).
				PopoverMenu(components.Actions(a.messageActions(card)), components.MenuMotion(p)).Children(func() {
				a.gallery(c, p, card.files, width, local)
				for _, att := range card.files {
					if att.Local.State != storage.Ready && att.Local.State != storage.LocalRef {
						ui.Column(c.Key("attachment-"+att.AttID)).FillWidth().Padding(11, 13).Gap(8).
							Radius(18).Background(bg).AlignItems(ui.Stretch).Children(func() {
							a.fileCard(c.Key(att.AttID), p, att, true, local, card.delivered)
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
				theme.Technical(ui.Text(c, label)).FontSize(11).TextColor(p.TextSecondary)
			})
		})
		return
	}
	if chat && card.MsgType == storage.MessageText && card.ExtractedOTP == "" && (card.ExtractedURLsJSON == "" || card.ExtractedURLsJSON == "[]" || card.ExtractedURLsJSON == "null") {
		textWidth, _ := c.MeasureText(0, ui.Span{Text: card.TextContent, Size: 15})
		width = min(width, max(190, textWidth+26))
	}
	ui.Column(c).FillWidth().Padding(4, 0).AlignItems(align).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(width).Padding(11, 13).Gap(8).Radius(18).Background(bg).
			AlignItems(ui.Stretch).PopoverMenu(components.Actions(a.messageActions(card)), components.MenuMotion(p)).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(7).Children(func() {
				if !chat {
					peer := peerOf(card.Message)
					d := a.deviceInfo[peer]
					components.DevicePill(c, p, a.peerName(peer), d.DeviceType, a.online[peer])
				}
				theme.Technical(ui.Text(c, clockLabel(card.CreatedAt))).FontSize(11).TextColor(p.TextSecondary)
				ui.Spacer(c)
				if chat && local {
					state := "待送达"
					if card.delivered {
						state = "已送达"
					}
					ui.Text(c, state).FontSize(11).TextColor(p.TextSecondary)
				}
				if card.TextContent != "" {
					components.IconButton(c, p, components.Copy, 28, "复制全文", false, false, func() { a.copyText(card.TextContent) })
				}
			})
			if a.searched != "" {
				components.Button(c, p, "跳转到会话", false, a.quiet, func() { a.openChat(peerOf(card.Message), card.MsgID) }).AlignSelf(ui.Start)
			}
			a.messageText(c, p, card)
			if card.MsgType == storage.MessageMediaGroup && len(card.files) != 0 {
				a.gallery(c, p, card.files, max(0, width-26), false)
			}
			for _, att := range card.files {
				if card.MsgType != storage.MessageMediaGroup || att.Local.State != storage.Ready && att.Local.State != storage.LocalRef {
					a.fileCard(c.Key(att.AttID), p, att, card.MsgType == storage.MessageMediaGroup, local, card.delivered)
				}
			}
		})
	})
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
		} else if att.Local.State == storage.Ready || att.Local.State == storage.LocalRef || att.Local.State == storage.StagingTemp {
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

func (a *App) messageText(c *ui.Context, p theme.Palette, card feedCard) {
	if card.TextContent == "" {
		return
	}
	var urls []string
	_ = json.Unmarshal([]byte(card.ExtractedURLsJSON), &urls)
	if len(urls) != 1 || strings.TrimSpace(card.TextContent) != urls[0] {
		components.HighlightedText(c, p, card.TextContent, a.searchMatch).FontSize(15).
			TextColor(p.TextPrimary).LineHeight(1.45).Selectable()
	}
	for _, url := range urls {
		theme.Technical(ui.Link(c.Key(url), url, "")).MinWidth(0).FontSize(13).TextColor(p.BlueText).
			OnClick(func() { a.work("打开链接", func() error { return mygo.Shell.OpenExternal(url) }) })
	}
	if card.ExtractedOTP != "" {
		components.OTPCapsule(c, p, card.ExtractedOTP, a.quiet, a.copyText)
	}
}

func (a *App) fileCard(c *ui.Context, p theme.Palette, att storage.Attachment, compact, local, delivered bool) {
	active, transferring := a.active[att.AttID]
	if !compact || att.Local.State != storage.StagingTemp {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			icon, fg := components.File, p.TextPrimary
			switch {
			case att.Local.State == storage.SourceMissing:
				icon, fg = components.MissingFile, p.TextMuted
			case strings.HasPrefix(att.MIMEType, "video/"):
				icon = components.Film
			}
			ui.Row(c).Size(40, 40).Shrink(0).Radius(12).AlignItems(ui.Center).Justify(ui.Center).Background(p.BGHover).Children(func() {
				components.Icon(c, icon, 18, fg)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				components.HighlightedText(c, p, att.FileName, a.searchMatch).FontSize(14).Bold().TextColor(fg)
				theme.Technical(ui.Text(c, components.Size(att.FileSize))).FontSize(11).TextColor(p.TextSecondary)
			})
		})
	}
	if transferring {
		progress := float32(active.BytesDone) / float32(max(1, active.TotalBytes))
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Grow(1).Height(5).Radius(3).Background(p.BlueBG).Draw(func(painter *ui.Painter, r ui.Rect) {
				r.W *= min(1, progress)
				painter.Fill(r, p.BlueText, 3)
			})
			theme.Technical(ui.Text(c, fmt.Sprintf("%.0f%% · %s/s", progress*100, components.Size(active.SpeedBPS)))).FontSize(11)
			components.IconButton(c, p, components.Close, 30, "取消传输", false, false, func() {
				a.engine.CancelTransfer(att.AttID)
			})
		})
		return
	}
	switch att.Local.State {
	case storage.RemoteOnly:
		if a.failed[att.AttID] {
			ui.Text(c, "传输未完成 · 点击从头重试").FontSize(12).TextColor(p.TextSecondary)
		}
		components.Button(c, p, "拉取文件（"+components.Size(att.FileSize)+"）", true, a.quiet, func() { a.pull(att) }).
			FillWidth().Height(40).Radius(20)
	case storage.SourceModified:
		components.StateBadge(c, p, components.Warning, "源文件已更新")
		if att.Local.Locator == "" {
			components.Button(c, p, "拉取最新版", true, false, func() { a.pull(att) }).FillWidth().Height(40).Radius(20)
		}
	case storage.SourceMissing:
		label := "原文件已移动或删除"
		if att.Local.Tier == storage.TierSystemAlbum {
			label = "已在系统相册中删除"
		} else if delivered && att.EphemeralSource {
			label = "暂存已释放"
		}
		ui.Text(c, label).FontSize(12).TextColor(p.TextSecondary)
		if a.bridge != nil && att.Local.Tier != storage.TierSystemAlbum && (local || att.FullBlake3 != "") {
			components.Button(c, p, "重新关联", false, false, func() { a.relink(att) }).AlignSelf(ui.Start)
		}
	case storage.StagingTemp:
		components.StateBadge(c, p, components.Warning, "临时暂存 · 待送达后自动释放")
	case storage.Ready, storage.LocalRef:
		if att.Local.Tier == storage.TierSystemAlbum {
			components.StateBadge(c, p, components.Ready, "系统相册")
		}
		components.Button(c, p, "打开", false, false, func() { a.openFile(att) }).Radius(18).AlignSelf(ui.Start)
	}
}

func (a *App) pull(att storage.Attachment) {
	a.work("拉取文件", func() error { return a.engine.DownloadAttachment(att.AttID) })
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

func (a *App) gallery(c *ui.Context, p theme.Palette, files []storage.Attachment, width float32, rightAligned bool) {
	for _, att := range files {
		if att.Local.Tier == storage.TierSystemAlbum {
			components.StateBadge(c, p, components.Ready, "系统相册")
			break
		}
	}
	justify := ui.Start
	if rightAligned {
		justify = ui.End
	}
	for index := 0; index < min(4, len(files)); index++ {
		att := files[index]
		ui.Row(c.Key("photo-row-" + att.AttID)).FillWidth().Shrink(0).Justify(justify).Children(func() {
			cell := ui.ButtonBase(c.Key(att.AttID)).Radius(12).Clip().Background(p.BGHover).
				AlignItems(ui.Center).Justify(ui.Center).Label(att.FileName).FocusRingColor(p.BlueFocus).
				OnClick(func() { a.openPreview(files, index) })
			thumb := a.galleryImage(cell, att)
			imageWidth, imageHeight := components.PhotoSize(att, thumb, width, 240)
			cell.Size(imageWidth, imageHeight).Shrink(0)
			if thumb != nil {
				cell.Draw(func(painter *ui.Painter, r ui.Rect) {
					painter.Clip(r, 12, func() { painter.Image(thumb, r, ui.Contain) })
				})
			}
			cell.Children(func() {
				if thumb == nil {
					components.Icon(c, components.Picture, 24, p.TextMuted)
				}
				if index == 3 && len(files) > 4 {
					ui.Text(c, fmt.Sprintf("+%d", len(files)-4)).Absolute().Right(5).Bottom(5).Padding(3, 7).
						Radius(10).TextColor(p.AccentFG).Background(p.Accent)
				}
			})
		})
	}
}

type thumbState struct {
	key   photoKey
	image *ui.Bitmap
}

func (a *App) galleryImage(element ui.Element, att storage.Attachment) *ui.Bitmap {
	state := ui.Local(element, "thumb", func() thumbState { return thumbState{} })
	key := a.photoKey(att)
	if state.key != key {
		*state = thumbState{key: key}
		show := func(bitmap *ui.Bitmap) {
			a.post(func() {
				if state.key == key {
					state.image = bitmap
				}
			})
		}
		a.run(func() {
			if bitmap := a.cachedThumbnail(att.ThumbHash); bitmap != nil {
				show(bitmap)
			}
			if bridge, ok := a.bridge.(mobilebridge.ImagePreviewer); ok && att.Local.Locator != "" {
				if img, err := bridge.DecodeImagePreview(a.ctx, att.Local.Locator, 1280); err == nil {
					show(ui.NewBitmap(img))
				}
			}
		})
	}
	return state.image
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
	bitmap, _ := ui.DecodeBitmap(data)
	return bitmap
}

func (a *App) previewFrame(att storage.Attachment) components.PhotoFrame {
	key := a.photoKey(att)
	if a.fullKey != key {
		a.fullKey, a.fullPhoto = key, components.PhotoFrame{Status: "正在加载图片…"}
		a.run(func() {
			frame := components.PhotoFrame{}
			if att.Local.Locator != "" {
				if img, err := a.readPreviewPhoto(att); err == nil {
					frame.Bitmap = ui.NewBitmap(img)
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
		frame.Status = "正在拉取原图…"
	}
	return frame
}

func (a *App) drawPreview(c *ui.Context) {
	a.preview.Draw(c, components.PhotoActions{
		Compact: true,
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
		return bridge.DecodeImagePreview(a.ctx, att.Local.Locator, 4096)
	}
	return a.readPhoto(att)
}

func (a *App) readPhoto(att storage.Attachment) (image.Image, error) {
	path := att.Local.Locator
	if path == "" {
		return nil, errors.New("请先拉取原图")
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
	img, _, err := image.Decode(r)
	return img, err
}

func (a *App) deviceMenu(peer string) {
	d := a.deviceInfo[peer]
	a.modal = func(c *ui.Context) {
		p := a.palette(c)
		components.Modal(c, p, a.peerName(peer), 360, a.closeModal, func() {
			components.Button(c, p, "设备详情", false, false, func() {
				a.modal = func(c *ui.Context) {
					p := a.palette(c)
					components.Modal(c, p, "设备详情", 360, a.closeModal, func() {
						ui.Text(c, d.DisplayName).FontSize(18).Bold()
						if d.LastKnownIP != "" {
							theme.Technical(ui.Text(c, net.JoinHostPort(d.LastKnownIP, strconv.Itoa(d.LastKnownPort)))).Selectable()
						}
						if d.LastSeenAt > 0 {
							ui.Text(c, "上次活跃 "+time.UnixMilli(d.LastSeenAt).Format("01-02 15:04")).TextColor(p.TextSecondary)
						}
						theme.Technical(ui.Text(c, d.DeviceID)).FontSize(12).Selectable()
					})
				}
			})
			components.Button(c, p, "重命名", false, false, func() {
				a.editName("重命名设备", d.DisplayName, func(name string) error { return a.engine.RenameDevice(a.ctx, peer, name) })
			})
			components.TintedButton(c, p, "解除信任", p.RedBG, p.RedText, false, func() {
				a.modal = func(c *ui.Context) {
					components.ConfirmModal(c, a.palette(c), "解除信任", "断开连接并停止接收。日后可重新配对。", "解除信任", true, a.closeModal, func() {
						a.closeModal()
						a.work("解除信任", func() error { return a.engine.UnpairDevice(a.ctx, peer) })
					})
				}
			})
		})
	}
}
