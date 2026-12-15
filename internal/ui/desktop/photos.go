package desktop

import (
	"bytes"
	"errors"

	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"os"
	"regexp"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/webp"
	"localink/internal/core/storage"
	"localink/internal/memtrace"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

func (a *App) gallery(p theme.Palette, item card, width float32, quiet bool, match *regexp.Regexp, rightAligned bool) {
	count := len(item.files)
	visible := min(4, count)
	justify := s.Start
	if rightAligned {
		justify = s.End
	}
	for index := 0; index < visible; index++ {
		att := item.files[index]
		ui.Row().Key("photo-row-"+att.AttID).Style(s.Width(s.Fill), s.Justify(justify)).Children(func() {
			image := a.galleryImage(att)
			ui.Dynamic(func() {
				b := ui.ButtonBase().Key(att.AttID).Style(s.Radius(8), s.Overflow(s.Clip), s.Background(p.BGHover)).Label("预览 " + att.FileName).FocusRingColor(p.BlueFocus)
				open := func() { a.openPreview(item.files, index) }
				if available(att) || att.Local.State == storage.RemoteOnly {
					a.fileDrag(b, att, open)
				} else {
					b.OnClick(open)
				}
				b.PopoverMenu(components.Actions(a.photoActions(item, index)))
				img := image.Get()
				imageWidth, imageHeight := components.PhotoSize(att, img, max(0, width-28), components.GalleryPhotoHeight)
				b.Style(s.Width(imageWidth), s.Height(imageHeight), s.NoShrink(true))
				if img != nil {
					b.Draw(func(painter *ui.Painter, r ui.Rect) {
						painter.Clip(r, 8, func() { painter.Image(img, r, ui.Contain) })
					})
				}
				b.Children(func() {
					if img == nil {
						ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(4), s.Gap(4)).Children(func() {
							components.Icon(components.Picture, 18, p.TextMuted)
							highlighted(p, att.FileName, match).Style(s.SingleLine(true), s.Ellipsis("…"), s.FontSize(12), s.TextColor(p.TextSecondary))
						})
					}
					if index == 3 && count > 4 {
						ui.Textf("+%d", count-4).Style(s.Position(s.Absolute), s.Right(7), s.Bottom(7), s.Padding(4, 8), s.Radius(6), s.FontSize(12), s.FontWeight(600), s.Background(p.Accent), s.TextColor(p.AccentFG))
					}
				})
			})
		})
	}
	for _, att := range item.files {
		_, transferring := a.active[att.AttID]
		if transferring || !available(att) || att.Local.State == storage.StagingTemp || att.Local.State == storage.LocalRef {
			ui.Column().Key("state-" + att.AttID).Style(s.Align(s.Stretch)).Children(func() {
				if match != nil || att.Local.State != storage.LocalRef {
					highlighted(p, att.FileName, match).Style(s.SingleLine(true), s.Ellipsis("…"), s.FontSize(11), s.TextColor(p.TextSecondary))
				}
				a.attachmentState(p, quiet, item, att)
			})
		} else if match != nil && match.MatchString(att.FileName) {
			highlighted(p, att.FileName, match).Style(s.SingleLine(true), s.Ellipsis("…"), s.FontSize(12), s.TextColor(p.TextSecondary))
		}
	}
}

func (a *App) galleryImage(att storage.Attachment) *ui.Signal[*ui.Bitmap] {
	image := ui.NewSignal[*ui.Bitmap](nil)
	a.run(func() {
		if img := a.loadGalleryBitmap(att); img != nil {
			a.main(func() { image.Set(img) })
		}
	})
	return image
}

func (a *App) loadGalleryBitmap(att storage.Attachment) *ui.Bitmap {
	cached := a.galleryThumbnail(att.ThumbHash)
	if !available(att) {
		return cached
	}
	var orientation uint16
	if att.MIMEType == "image/jpeg" {
		orientation = jpegOrientation(att.Local.Locator)
	}
	if cached != nil && orientation <= 1 {
		width, height := ui.ImageSize(cached)
		memtrace.Record("gallery-thumbnail-hit", int(width), int(height))
		return cached
	}
	if local := a.localGalleryPhoto(att.Local.Locator, orientation); local != nil {
		return local
	}
	return cached
}

func (a *App) localGalleryPhoto(path string, orientation uint16) *ui.Bitmap {
	a.photoDecode.Lock()
	defer a.photoDecode.Unlock()
	if a.ctx.Err() != nil {
		return nil
	}
	memtrace.Record("gallery-original-start", 0, 0)
	defer memtrace.Record("gallery-original-end", 0, 0)
	return displayPhoto(path, components.GalleryBitmapEdge, orientation)
}

func (a *App) galleryThumbnail(hash string) *ui.Bitmap {
	if hash == "" || a.engine == nil {
		return nil
	}
	data, err := a.engine.Thumbnail(hash)
	if err != nil {
		return nil
	}
	img, _ := ui.DecodeBitmapScaled(data, components.GalleryBitmapEdge)
	return img
}

func (a *App) photoActions(item card, index int) []components.Action {
	att := item.files[index]
	return []components.Action{
		{Label: "灯箱预览", Run: func() { a.openPreview(item.files, index) }},
		{Label: "复制图片", Disabled: !available(att), Run: func() { a.copyPhoto(att) }},
		{Label: "在文件夹中显示", Disabled: !available(att), Run: func() { a.reveal(att) }},
		a.hideAction(item),
	}
}

func (a *App) openPreview(files []storage.Attachment, index int) {
	photos := make([]components.Photo, len(files))
	for i, att := range files {
		photos[i] = components.Photo{ID: att.AttID, Name: att.FileName}
	}
	a.previewFiles = slices.Clone(files)
	a.previewPhoto, a.previewKey = components.PhotoFrame{}, ""
	a.preview.Open(photos, index)
	a.invalidate()
}

func (a *App) previewFile(photo components.Photo) storage.Attachment {
	cards := a.feed().cards
	if a.search.query != "" {
		cards = a.search.cards
	}
	for _, item := range cards {
		for _, file := range item.files {
			if file.AttID == photo.ID {
				return file
			}
		}
	}
	for _, file := range a.previewFiles {
		if file.AttID == photo.ID {
			return file
		}
	}
	return storage.Attachment{}
}

func (a *App) drawPreview() {
	if !a.preview.Active() {
		if a.previewKey != "" {
			memtrace.Record("preview-closed", 0, 0)
		}
		a.previewPhoto, a.previewFiles, a.previewKey = components.PhotoFrame{}, nil, ""
		return
	}
	action := components.PhotoActions{
		Changed: a.invalidate,
		Image:   func(photo components.Photo) components.PhotoFrame { return a.previewFrame(a.previewFile(photo)) },
		Copy:    func(photo components.Photo) { a.copyPhoto(a.previewFile(photo)) },
		Reveal:  func(photo components.Photo) { a.reveal(a.previewFile(photo)) },
		CanLoad: func(photo components.Photo) bool {
			att := a.previewFile(photo)
			_, active := a.active[att.AttID]
			return !active && (att.Local.State == storage.RemoteOnly || att.Local.State == storage.SourceModified && att.Local.Locator == "")
		},
		Load: func(photo components.Photo) {
			att := a.previewFile(photo)
			if !available(att) {
				a.pull(att)
			}
		},
	}
	a.preview.Draw(action)
}

func (a *App) previewFrame(att storage.Attachment) components.PhotoFrame {
	key := att.AttID + "\x00" + att.Local.Locator + "\x00" + string(att.Local.State) + "\x00" + att.ThumbHash
	if a.previewKey != key {
		a.previewKey, a.previewPhoto = key, components.PhotoFrame{Status: "正在加载图片…"}
		a.run(func() {
			frame := components.PhotoFrame{}
			if available(att) {
				frame.Bitmap = a.localPreviewPhoto(att.Local.Locator)
			}
			if frame.Bitmap == nil {
				frame.Status = "图片预览不可用"
				if att.ThumbHash != "" && a.engine != nil {
					if data, err := a.engine.Thumbnail(att.ThumbHash); err == nil {
						if bitmap, err := ui.DecodeBitmap(data); err == nil {
							frame = components.PhotoFrame{Bitmap: bitmap, Status: "缩略图"}
						}
					}
				}
			}
			a.main(func() {
				if a.previewKey == key && a.preview.Active() {
					a.previewPhoto = frame
					memtrace.Record("preview-published", 0, 0)
					a.invalidate()
				}
			})
		})
	}
	return a.previewPhoto
}

func (a *App) localPreviewPhoto(path string) *ui.Bitmap {
	a.photoDecode.Lock()
	defer a.photoDecode.Unlock()
	if a.ctx.Err() != nil {
		return nil
	}
	memtrace.Record("preview-decode-start", 0, 0)
	bitmap := displayPhoto(path, components.PreviewBitmapEdge, 0)
	if bitmap == nil {
		return nil
	}
	width, height := ui.ImageSize(bitmap)
	memtrace.Record("preview-bitmap", int(width), int(height))
	return bitmap
}

func validPhotoSize(cfg image.Config) bool {
	return cfg.Width > 0 && cfg.Height > 0 && cfg.Width <= (32<<20)/cfg.Height
}

func photoHeader(f *os.File) (image.Config, string, error) {
	cfg, format, err := image.DecodeConfig(f)
	if err != nil {
		return cfg, format, err
	}
	if !validPhotoSize(cfg) {
		return cfg, format, errors.New("图片尺寸超出原图预览上限")
	}
	_, err = f.Seek(0, io.SeekStart)
	return cfg, format, err
}

func displayPhoto(path string, edge int, orientation uint16) *ui.Bitmap {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	cfg, format, err := photoHeader(f)
	if err != nil {
		return nil
	}
	// MyGo can downsample PNG rows directly, but needs the compressed
	// file in memory. Keep that buffer smaller than a full RGBA image.
	if format == "png" && max(cfg.Width, cfg.Height) > edge {
		if info, err := f.Stat(); err == nil && info.Size() < int64(cfg.Width*cfg.Height*4) {
			data := make([]byte, info.Size())
			if _, err := io.ReadFull(f, data); err != nil {
				return nil
			}
			bitmap, err := ui.DecodeBitmapScaled(data, edge)
			if err != nil {
				return nil
			}
			memtrace.Record("png-scaled", cfg.Width, cfg.Height)
			return bitmap
		}
	}
	img, _, err := image.Decode(f)
	if err != nil {
		return nil
	}
	memtrace.Record("photo-decoded", cfg.Width, cfg.Height)
	return ui.NewBitmap(orientPhoto(components.ScalePhoto(img, edge), orientation))
}

func loadPhoto(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, _, err := photoHeader(f); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(f)
	return img, err
}

func (a *App) copyPhoto(att storage.Attachment) {
	if !available(att) {
		a.toast.Show("请先拉取原图")
		a.invalidate()
		return
	}
	a.run(func() {
		var data bytes.Buffer
		img, err := loadPhoto(att.Local.Locator)
		if err == nil {
			err = png.Encode(&data, img)
		}
		a.main(func() {
			if err != nil {
				a.fail("复制图片", err)
				return
			}
			a.copy(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data.Bytes()))))
		})
	})
}
