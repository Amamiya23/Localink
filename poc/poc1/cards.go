package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func (a *application) bubble(p *palette, m *message) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(4, 12)).Children(func() {
		bg := p.bgSurface
		if m.local {
			ui.Spacer()
			bg = p.bgSidebar
		}
		ui.Column().Style(s.Width(508), s.MinWidth(0), s.Padding(10, 12), s.Gap(7), s.Align(s.Stretch), s.Background(bg), s.BorderWidth(1), s.BorderColor(p.borderSubtle), s.Radius(10)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				label := "样本"
				if m.local {
					label = "本机"
				}
				if m.id == compoundID {
					label = "复合测试"
				}
				ui.Text(label).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.textSecondary))
				ui.Textf("#%04d", m.id).Style(s.Font("monospace"), s.FontSize(12), s.TextColor(p.textSecondary))
			})
			if m.body != "" {
				a.body(p, m.body)
			}
			if len(m.links)+len(m.codes) != 0 {
				a.actions(p, m)
			}
			if m.file != nil {
				a.fileCard(p, *m.file)
			}
			for _, row := range m.gallery {
				a.galleryRow(p, m.photos, row)
			}
		})
	})
}

func (a *application) body(p *palette, text string) {
	body := ui.Column().Style(s.MinWidth(0), s.Align(s.Stretch)).Selectable().
		CopyData(func(parts []ui.SelectedText) transfer.Data {
			selected := make([]string, 0, len(parts))
			for _, part := range parts {
				runes := []rune(part.Text)
				selected = append(selected, string(runes[part.Start:part.End]))
			}
			a.note("已复制选中文字")
			a.feedback("已复制")
			return transfer.TextData(strings.Join(selected, "\n"))
		})
	body.Children(func() {
		ui.Text(text).Style(s.MinWidth(0), s.FontSize(14), s.LineHeight(1.45), s.TextColor(p.textPrimary), s.SelectionColor(p.blueBG)).Lang("zh-CN")

	})
	ui.Watch(func() bool { return len(body.SelectedTexts()) != 0 }, func(selected, _ bool) {
		if selected {
			a.note("正文 · 已划选文字")
		}
	})
}

func (a *application) actions(p *palette, m *message) {
	for _, link := range m.links {
		// A Link with no default URL keeps the link role and keyboard behavior.
		ui.Link(link, "").Key(link).Style(s.TextColor(p.blueText), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…")).FocusRingColor(p.blueFocus).
			OnClick(func() {
				if err := mygo.Shell.OpenExternal(link); err != nil {
					a.fail("打开链接", err)
					return
				}
				a.note("已打开链接 · " + link)
			})
	}
	if len(m.codes) == 0 {
		return
	}
	ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
		for _, code := range m.codes {
			b := ui.ButtonBase().Key(code).Style(s.Height(31), s.Padding(0, 9), s.Radius(16), s.Align(s.Center), s.Background(p.blueBG), s.BorderWidth(1), s.BorderColor(s.Transparent)).FocusRingColor(p.blueFocus).
				Label("复制验证码 " + code).OnClick(func() {
				if err := mygo.Clipboard.Write(transfer.TextData(code)); err != nil {
					a.fail("复制验证码", err)
					return
				}
				a.note("验证码 · 已复制")
				a.feedback("已复制")
			})
			b.Style(s.Dynamic(func() s.Attr {
				if a.freeze.Get() {
					return s.Hover(s.BorderColor(s.Transparent))
				}
				return s.Hover(s.BorderColor(p.blueFocus))
			}), s.Pressed(s.BorderColor(p.blueFocus)))
			b.Children(func() {
				ui.Text(code+"  ⧉").Style(s.Font("monospace"), s.FontSize(19), s.FontWeight(s.Bold), s.TextColor(p.blueText))
			})
		}
	})
}

type filePress struct {
	down, moved bool
	x, y        float32
}

func (a *application) fileCard(p *palette, file attachment) {
	statusBG, statusText := p.greenBG, p.greenText
	if file.state == remoteOnly {
		statusBG, statusText = p.amberBG, p.amberText
	}
	ui.Row().Style(s.Height(fileHeight), s.Align(s.Center), s.Gap(6), s.Padding(0, 7, 0, 0), s.Background(p.bgSidebar), s.BorderWidth(1), s.BorderColor(p.borderSubtle), s.Radius(8)).Children(func() {
		open := func() {
			if file.state == remoteOnly {
				a.remoteFeedback()
			} else if err := mygo.Shell.OpenPath(file.path); err != nil {
				a.fail("打开文件", err)
			} else {
				a.note("已请求打开 · " + file.name)
			}
		}
		card := ui.ButtonBase().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Padding(0, 8), s.Gap(8), s.Align(s.Center), s.Cursor(s.CursorGrab)).Label("打开文件 " + file.name).
			FocusRingColor(p.blueFocus)
		// The gesture lives with the keyed list row, across paint passes.
		press := &filePress{}
		card.OnClick(func() {
			if !press.moved {
				open()
			}
			press.moved = false
		}).ObserveInput(func(ev ui.InputEvent) {
			if ev.Kind == ui.InputKeyDown && !press.down {
				press.moved = false
			}
		}).OnPointer(func(ev ui.PointerEvent) {
			a.fileInput(ev, press, file, p)
		})
		card.Style(s.Dynamic(func() s.Attr {
			if a.freeze.Get() {
				return s.Hover(s.Background(s.Transparent))
			}
			return s.Hover(s.Background(p.bgHover))
		}), s.Pressed(s.Background(p.bgActive)))
		card.Children(func() {
			ui.Box().Style(s.Width(16), s.Height(22), s.NoShrink(true)).Draw(func(painter *ui.Painter, rect ui.Rect) {
				for y := float32(5); y <= 15; y += 5 {
					for x := float32(4); x <= 9; x += 5 {
						painter.Fill(ui.Rect{X: rect.X + x, Y: rect.Y + y, W: 2, H: 2}, p.textSecondary, 1)
					}
				}
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(file.name).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontWeight(600), s.TextColor(p.textPrimary))
				ui.Text(fileSize(file.size)).Style(s.SingleLine(true), s.Font("monospace"), s.FontSize(11), s.TextColor(p.textSecondary))
			})
			ui.Text(string(file.state)).Style(s.NoShrink(true), s.SingleLine(true), s.Padding(3, 6), s.Radius(6), s.Background(statusBG), s.Font("monospace"), s.FontSize(10), s.TextColor(statusText))
		})
		if file.state != remoteOnly {
			chip(p, "在文件夹中显示", false, func() { a.reveal(file) })
		}
	})
}

func (a *application) fileInput(ev ui.PointerEvent, press *filePress, file attachment, p *palette) {
	switch ev.Kind {
	case ui.PointerPress:
		if ev.Button == 0 {
			*press = filePress{down: true, x: ev.X, y: ev.Y}
		}
	case ui.PointerMove:
		if press.down {
			dx, dy := ev.X-press.x, ev.Y-press.y
			if !press.moved && dx*dx+dy*dy >= 16 {
				press.moved = true
				if file.state == remoteOnly {
					a.remoteFeedback()
				} else {
					a.startFileDrag(file, p, press)
				}
			}
		}
	case ui.PointerRelease:
		if press.down && ev.Button == 0 {
			press.down = false
		}
	case ui.PointerCancel:
		*press = filePress{}
	}
}

func (a *application) remoteFeedback() {
	a.note("REMOTE_ONLY · 已阻止拖出")
	a.feedback("请先拉取到本地后再拖出")
}

func (a *application) startFileDrag(file attachment, p *palette, press *filePress) {
	if _, err := os.Stat(file.path); err != nil {
		a.fail("拖出文件", err)
		return
	}
	data, err := transfer.FileData(file.path)
	if err != nil {
		a.fail("拖出文件", err)
		return
	}
	a.note("拖出 · " + file.name)
	err = a.win.StartDataDrag(data, transfer.DragOptions{
		Operations: transfer.Copy, Preview: dragPreview(p), Hotspot: image.Pt(13, 12),
		Done: func(result transfer.Result) {
			press.down = false
			switch {
			case result.Err != nil:
				a.fail("拖出文件", result.Err)
			case result.Operation == transfer.Copy:
				a.note("拖出完成 · " + file.name)
			default:
				a.note("拖出结束 · 未放置")
			}
		},
	})
	if err != nil {
		a.fail("拖出文件", err)
	}
}

func dragPreview(p *palette) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 34, 40))
	fill := func(r image.Rectangle, c s.Color) {
		src := image.NewUniform(color.NRGBA{R: c.R, G: c.G, B: c.B, A: c.A})
		draw.Draw(img, r, src, image.Point{}, draw.Src)
	}
	fill(image.Rect(3, 3, 30, 38), p.blueText)
	fill(image.Rect(5, 5, 28, 36), p.blueBG)
	for y := 13; y <= 25; y += 6 {
		fill(image.Rect(9, y, 24, y+2), p.blueText)
	}
	return img
}

func (a *application) reveal(file attachment) {
	if _, err := os.Stat(file.path); err != nil {
		a.fail("在文件夹中显示", err)
		return
	}
	mygo.Shell.ShowItemInFolder(file.path)
	a.note("已请求在文件夹中显示 · " + file.name)
}

func fileSize(bytes int64) string {
	switch {
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(bytes)/(1<<20))
	case bytes >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(bytes)/(1<<10))
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}

func (a *application) galleryRow(p *palette, photos []*photo, row galleryRow) {
	ui.Row().Style(s.Gap(galleryGap), s.Height(row.height)).Children(func() {
		for i := row.first; i < row.first+row.count; i++ {
			photo := photos[i]
			b := ui.ButtonBase().Key(i).Style(s.Width(row.width), s.Height(row.height), s.NoShrink(true), s.Overflow(s.Clip), s.Radius(8), s.Background(p.bgHover)).FocusRingColor(p.blueFocus).Label("预览 " + photo.name).
				OnClick(func() { a.preview.Set(lightbox{photos: photos, index: i, zoom: ui.NewSignal(float32(1))}) })
			b.Children(func() {
				ui.Image(photo.bitmap).Fit(ui.Cover).Style(s.Width(s.Fill), s.Height(s.Fill))
				if i == 3 && len(photos) > 4 {
					ui.Textf("+%d", len(photos)-4).Style(s.Position(s.Absolute), s.Right(7), s.Bottom(7), s.Padding(4, 8), s.Radius(6), s.Background(dark.accentFG), s.TextColor(dark.accent))
				}
			})
		}
	})
}
