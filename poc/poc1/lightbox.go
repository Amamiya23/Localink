package main

import (
	"bytes"
	"image/png"
	"math"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

type lightbox struct {
	photos []*photo
	index  int
	zoom   *ui.Signal[float32]
}

func (l lightbox) open() bool { return len(l.photos) > 0 }

func (l *lightbox) step(delta int) {
	n := len(l.photos)
	l.index = (l.index + delta + n) % n
	l.zoom.Set(1)
}

func (a *application) dismissLightbox() { a.preview.Set(lightbox{}) }

func (a *application) drawLightbox() {
	c := ui.Current()
	l := a.preview.Get()
	if !l.open() {
		return
	}
	p := &dark
	size := c.Size().Get()
	width, height := size.Width, size.Height
	title := c.TitleBar().Get()
	step := func(delta int) { l.step(delta); a.preview.Set(l) }
	ui.Overlay(func() {
		modal := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(alpha(p.bgApp, 0xf8)), s.Align(s.Stretch)).Modal().
			Label("图片预览").OnScroll(func(ev ui.ScrollEvent) bool {
			distance := float64(ev.DY)
			if ev.Precise {
				distance /= 1.6
			}
			l.zoom.Set(min(5, max(.35, l.zoom.Peek()*float32(math.Exp(-distance/240)))))
			return true
		}).OnPinch(func(ev ui.Pinch) {
			l.zoom.Set(min(5, max(.35, l.zoom.Peek()*ev.Scale)))
		})
		modal.OverlayShortcut(0, ui.KeyEscape, a.dismissLightbox)
		if len(l.photos) > 1 {
			modal.OverlayShortcut(0, ui.KeyLeft, func() { step(-1) })
			modal.OverlayShortcut(0, ui.KeyRight, func() { step(1) })
		}
		photo := l.photos[l.index]
		fit := max(0, min((width-96)/float32(photo.width), (height-148)/float32(photo.height)))
		w, h := float32(photo.width)*fit, float32(photo.height)*fit
		modal.Children(func() {
			ui.Row().Style(s.Height(max(48, title.Height, title.Bottom)), s.NoShrink(true), s.Padding(0, title.Right+16, 0, title.Left+16), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(photo.name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(p.textPrimary))
				chip(p, "复制图片", false, func() { a.copyPhoto(photo) })
				chip(p, "在文件夹中显示", false, func() { a.reveal(photo.attachment) })
				chip(p, "关闭", false, a.dismissLightbox)
			})
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center)).
				OnClick(a.dismissLightbox).Children(func() {
				ui.Image(photo.bitmap).Fit(ui.Contain).Key(photo.path).Style(s.Width(w), s.Height(h), s.Scale(l.zoom)).OnClick(func() {})
			})
			ui.Row().Style(s.Height(52), s.Gap(10), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				if len(l.photos) > 1 {
					chip(p, "上一张", false, func() { step(-1) })
				}
				ui.Textf("%d / %d  ·  %.0f%%", l.index+1, len(l.photos), ui.NewMemo(func() float32 { return 100 * l.zoom.Get() })).
					Style(s.Font("monospace"), s.FontSize(13), s.TextColor(p.textSecondary))
				if len(l.photos) > 1 {
					chip(p, "下一张", false, func() { step(1) })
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
		a.ctx.Post(func() {
			if err == nil {
				err = mygo.Clipboard.Write(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data.Bytes()))))
			}
			if err != nil {
				a.fail("复制图片", err)
			} else {
				a.note("图片 · 已复制")
				a.feedback("已复制")
			}
		})
	}()
}
