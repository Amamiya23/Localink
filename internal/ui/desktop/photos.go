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
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

func (a *App) gallery(c *ui.Context, p theme.Palette, item card, width float32, quiet bool, match *regexp.Regexp) {
	count := len(item.files)
	columns := min(3, count)
	if count >= 4 {
		columns = 2
	}
	visible := min(4, count)
	cellWidth := max(0, (width-28-float32(columns-1)*8)/float32(columns))
	for first := 0; first < visible; first += columns {
		row := item.files[first:min(first+columns, visible)]
		height := galleryHeight(row, cellWidth)
		if columns == 3 {
			height = min(height, max(62, cellWidth*.38))
		}
		ui.Row(c.Key(first)).Gap(8).Height(height).AlignItems(ui.Stretch).Children(func() {
			for i, att := range row {
				index := first + i
				b := ui.ButtonBase(c.Key(att.AttID)).Grow(1).Basis(0).MinWidth(0).Clip().Radius(8).
					Label("预览 " + att.FileName).Background(p.BGHover).FocusRingColor(p.BlueFocus)
				open := func() { a.openPreview(item.files, index) }
				if available(att) || att.Local.State == storage.RemoteOnly {
					a.fileDrag(b, att, open)
				} else {
					b.OnClick(open)
				}
				b.PopoverMenu(components.Actions(a.photoActions(item, index)), components.MenuMotion(p))
				img := a.thumbnail(b, att.ThumbHash)
				b.Children(func() {
					if img != nil {
						ui.Image(c, img).Fill().Fit(ui.Cover)
					} else {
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
			}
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

func galleryHeight(row []storage.Attachment, width float32) float32 {
	var height float32
	for _, att := range row {
		ratio := float32(.7)
		if att.Width != nil && att.Height != nil && *att.Width > 0 && *att.Height > 0 {
			ratio = float32(*att.Height) / float32(*att.Width)
		}
		height = max(height, width*ratio)
	}
	return min(180, max(74, height))
}

type thumbnailState struct {
	hash      string
	scheduled bool
	image     *ui.Bitmap
}

func (a *App) thumbnail(e ui.Element, hash string) *ui.Bitmap {
	if hash == "" {
		return nil
	}
	state := ui.Local(e, "thumbnail", func() thumbnailState { return thumbnailState{} })
	if state.hash != hash {
		*state = thumbnailState{hash: hash}
	}
	if !state.scheduled {
		state.scheduled = true
		a.run(func() {
			data, err := a.engine.Thumbnail(hash)
			if err != nil {
				return
			}
			img, err := ui.DecodeBitmap(data)
			if err == nil {
				a.main(func() {
					if state.hash == hash {
						state.image = img
						a.invalidate()
					}
				})
			}
		})
	}
	return state.image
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
		if att.Width != nil && att.Height != nil && *att.Width > 0 && *att.Height > 0 {
			photos[i].Width, photos[i].Height = int(*att.Width), int(*att.Height)
		}
	}
	a.previewFiles = slices.Clone(files)
	a.previewImage, a.previewKey = nil, ""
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
		a.previewImage, a.previewFiles, a.previewKey = nil, nil, ""
		return
	}
	action := components.PhotoActions{
		Image:  func(photo components.Photo) *ui.Bitmap { return a.previewBitmap(a.previewFile(photo)) },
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

func (a *App) previewBitmap(att storage.Attachment) *ui.Bitmap {
	key := att.AttID + "\x00" + att.Local.Locator + "\x00" + string(att.Local.State) + "\x00" + att.ThumbHash
	if a.previewKey != key {
		a.previewKey, a.previewImage = key, nil
		a.run(func() {
			var img *ui.Bitmap
			if available(att) {
				if photo, err := loadPhoto(att.Local.Locator); err == nil {
					img = ui.NewBitmap(photo)
				}
			}
			if img == nil && att.ThumbHash != "" {
				if data, err := a.engine.Thumbnail(att.ThumbHash); err == nil {
					img, _ = ui.DecodeBitmap(data)
				}
			}
			a.main(func() {
				if a.previewKey == key && a.preview.Active() {
					a.previewImage = img
					a.invalidate()
				}
			})
		})
	}
	return a.previewImage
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
	const maxPixels = 32 * 1024 * 1024
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxPixels/cfg.Height {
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
