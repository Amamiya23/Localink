package desktop

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"os"
	"regexp"
	"slices"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/webp"
	"localink/internal/core/storage"
	"localink/internal/memtrace"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

func (a *App) gallery(c *ui.Context, p theme.Palette, item card, width float32, quiet bool, match *regexp.Regexp, rightAligned bool) {
	count := len(item.files)
	visible := min(4, count)
	justify := ui.Start
	if rightAligned {
		justify = ui.End
	}
	for index := 0; index < visible; index++ {
		att := item.files[index]
		ui.Row(c.Key("photo-row-" + att.AttID)).FillWidth().Justify(justify).Children(func() {
			b := ui.ButtonBase(c.Key(att.AttID)).Radius(8).Clip().
				Label("预览 " + att.FileName).Background(p.BGHover).FocusRingColor(p.BlueFocus)
			open := func() { a.openPreview(item.files, index) }
			if available(att) || att.Local.State == storage.RemoteOnly {
				a.fileDrag(b, att, open)
			} else {
				b.OnClick(open)
			}
			b.PopoverMenu(components.Actions(a.photoActions(item, index)), components.MenuMotion(p))
			img := a.galleryImage(b, att)
			imageWidth, imageHeight := components.PhotoSize(att, img, max(0, width-28), components.GalleryPhotoHeight)
			b.Size(imageWidth, imageHeight).Shrink(0)
			if img != nil {
				b.Draw(func(painter *ui.Painter, r ui.Rect) {
					painter.Clip(r, 8, func() { painter.Image(img, r, ui.Contain) })
				})
			}
			b.Children(func() {
				if img == nil {
					ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Padding(4).Gap(4).Children(func() {
						components.Icon(c, components.Picture, 18, p.TextMuted)
						highlighted(c, p, att.FileName, match).SingleLine().Ellipsis("…").FontSize(12).TextColor(p.TextSecondary)
					})
				}
				if index == 3 && count > 4 {
					ui.Text(c, fmt.Sprintf("+%d", count-4)).Absolute().Right(7).Bottom(7).
						Padding(4, 8).Radius(6).FontSize(12).FontWeight(600).Background(p.Accent).TextColor(p.AccentFG)
				}
			})
		})
	}
	for _, att := range item.files {
		_, transferring := a.active[att.AttID]
		if transferring || !available(att) || att.Local.State == storage.StagingTemp || att.Local.State == storage.LocalRef {
			ui.Column(c.Key("state-" + att.AttID)).AlignItems(ui.Stretch).Children(func() {
				if match != nil || att.Local.State != storage.LocalRef {
					highlighted(c, p, att.FileName, match).SingleLine().Ellipsis("…").FontSize(11).TextColor(p.TextSecondary)
				}
				a.attachmentState(c, p, quiet, item, att)
			})
		} else if match != nil && match.MatchString(att.FileName) {
			highlighted(c, p, att.FileName, match).SingleLine().Ellipsis("…").FontSize(12).TextColor(p.TextSecondary)
		}
	}
}

type thumbnailState struct {
	id, hash, locator string
	localState        storage.LocalState
	scheduled         bool
	image             *ui.Bitmap
}

func (a *App) galleryImage(e ui.Element, att storage.Attachment) *ui.Bitmap {
	state := ui.Local(e, "thumbnail", func() thumbnailState { return thumbnailState{} })
	if state.id != att.AttID || state.hash != att.ThumbHash || state.locator != att.Local.Locator || state.localState != att.Local.State {
		*state = thumbnailState{id: att.AttID, hash: att.ThumbHash, locator: att.Local.Locator, localState: att.Local.State}
	}
	if !state.scheduled {
		state.scheduled = true
		a.run(func() {
			img := a.loadGalleryBitmap(att)
			if img != nil {
				a.main(func() {
					if state.id == att.AttID && state.hash == att.ThumbHash && state.locator == att.Local.Locator && state.localState == att.Local.State {
						state.image = img
						a.invalidate()
					}
				})
			}
		})
	}
	return state.image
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
	img, err := loadPhoto(path)
	if err != nil {
		return nil
	}
	return ui.NewBitmap(orientPhoto(components.ScalePhoto(img, components.GalleryBitmapEdge), orientation))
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

func (a *App) drawPreview(c *ui.Context) {
	if !a.preview.Active() {
		if a.previewKey != "" {
			memtrace.Record("preview-closed", 0, 0)
		}
		a.previewPhoto, a.previewFiles, a.previewKey = components.PhotoFrame{}, nil, ""
		return
	}
	action := components.PhotoActions{
		Image:  func(photo components.Photo) components.PhotoFrame { return a.previewFrame(a.previewFile(photo)) },
		Copy:   func(photo components.Photo) { a.copyPhoto(a.previewFile(photo)) },
		Reveal: func(photo components.Photo) { a.reveal(a.previewFile(photo)) },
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
	a.preview.Draw(c, action)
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
	img, err := loadPhoto(path)
	if err != nil {
		return nil
	}
	bounds := img.Bounds()
	memtrace.Record("preview-decoded", bounds.Dx(), bounds.Dy())
	bitmap := components.PhotoBitmap(img, components.PreviewBitmapEdge)
	width, height := ui.ImageSize(bitmap)
	memtrace.Record("preview-bitmap", int(width), int(height))
	return bitmap
}

func validPhotoSize(cfg image.Config) bool {
	return cfg.Width > 0 && cfg.Height > 0 && cfg.Width <= (32<<20)/cfg.Height
}

func loadPhoto(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return nil, err
	}
	if !validPhotoSize(cfg) {
		return nil, errors.New("图片尺寸超出原图预览上限")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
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
