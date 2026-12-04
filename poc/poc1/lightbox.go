package main

import (
	"bytes"
	"fmt"
	"image/png"
	"math"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

type lightbox struct {
	photos []*photo
	index  int
	zoom   float32
}

func (l *lightbox) open() bool { return len(l.photos) > 0 }

func (l *lightbox) step(delta int) {
	n := len(l.photos)
	l.index = (l.index + delta + n) % n
	l.zoom = 1
}

func (a *application) dismissLightbox() { a.preview = lightbox{} }

func (a *application) drawLightbox(c *ui.Context) {
	l := &a.preview
	if !l.open() {
		return
	}
	p := &dark
	width, height := c.Size()
	title := c.TitleBar()
	ui.Overlay(c, func() {
		modal := ui.Column(c).Fill().Background(alpha(p.bgApp, 0xf8)).Modal().
			Label("图片预览").AlignItems(ui.Stretch).HandleInput(func(ev ui.InputEvent) bool {
			switch ev.Kind {
			case ui.InputScroll:
				distance := float64(ev.DY)
				if ev.Precise {
					distance /= 1.6
				}
				l.zoom = min(5, max(.35, l.zoom*float32(math.Exp(-distance/240))))
				return true
			case ui.InputZoom:
				l.zoom = min(5, max(.35, l.zoom*ev.Scale))
				return true
			}
			return false
		})
		if modal.OverlayShortcut(0, ui.KeyEscape) {
			a.dismissLightbox()
			return
		}
		if modal.OverlayShortcut(0, ui.KeyLeft) && len(l.photos) > 1 {
			l.step(-1)
		}
		if modal.OverlayShortcut(0, ui.KeyRight) && len(l.photos) > 1 {
			l.step(1)
		}
		photo := l.photos[l.index]
		fit := max(0, min((width-96)/float32(photo.width), (height-148)/float32(photo.height)))
		w, h := float32(photo.width)*fit, float32(photo.height)*fit
		modal.Children(func() {
			ui.Row(c).Height(max(48, title.Height, title.Bottom)).Shrink(0).
				Padding(0, title.Right+16, 0, title.Left+16).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, photo.name).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").TextColor(p.textPrimary)
				chip(c, p, "复制图片", false, func() { a.copyPhoto(photo) })
				chip(c, p, "在文件夹中显示", false, func() { a.reveal(photo.attachment) })
				chip(c, p, "关闭", false, a.dismissLightbox)
			})
			ui.Column(c).Grow(1).MinHeight(0).Clip().AlignItems(ui.Center).Justify(ui.Center).
				OnClick(a.dismissLightbox).Children(func() {
				ui.Image(c.Key(photo.path), photo.bitmap).Size(w, h).Fit(ui.Contain).
					Scale(l.zoom, l.zoom).OnClick(func() {})
			})
			ui.Row(c).Height(52).Gap(10).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				if len(l.photos) > 1 {
					chip(c, p, "上一张", false, func() { l.step(-1) })
				}
				ui.Text(c, fmt.Sprintf("%d / %d  ·  %.0f%%", l.index+1, len(l.photos), 100*l.zoom)).
					Font("monospace").FontSize(13).TextColor(p.textSecondary)
				if len(l.photos) > 1 {
					chip(c, p, "下一张", false, func() { l.step(1) })
				}
			})
		})
	})
}

func (a *application) copyPhoto(photo *photo) {
	go func() {
		var data bytes.Buffer
		img, _, err := openPhoto(photo.path)
		if err == nil {
			err = png.Encode(&data, img)
		}
		mygo.RunOnMain(func() {
			if err == nil {
				err = mygo.Clipboard.Write(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data.Bytes()))))
			}
			if err != nil {
				a.fail("复制图片", err)
			} else {
				a.note("图片 · 已复制")
				a.feedback("已复制")
			}
			a.win.Invalidate()
		})
	}()
}
