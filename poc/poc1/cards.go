package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func (a *application) bubble(c *ui.Context, p *palette, m *message) {
	ui.Row(c).FillWidth().Padding(4, 12).Children(func() {
		bg := p.bgSurface
		if m.local {
			ui.Spacer(c)
			bg = p.bgSidebar
		}
		ui.Column(c).Width(508).MinWidth(0).Padding(10, 12).Gap(7).AlignItems(ui.Stretch).
			Background(bg).Border(1, p.borderSubtle).Radius(10).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				label := "样本"
				if m.local {
					label = "本机"
				}
				if m.id == compoundID {
					label = "复合测试"
				}
				ui.Text(c, label).FontSize(12).FontWeight(600).TextColor(p.textSecondary)
				ui.Text(c, fmt.Sprintf("#%04d", m.id)).Font("monospace").FontSize(12).TextColor(p.textSecondary)
			})
			if m.body != "" {
				a.body(c, p, m.body)
			}
			if len(m.links)+len(m.codes) != 0 {
				a.actions(c, p, m)
			}
			if m.file != nil {
				a.fileCard(c, p, *m.file)
			}
			for _, row := range m.gallery {
				a.galleryRow(c, p, m.photos, row)
			}
		})
	})
}

func (a *application) body(c *ui.Context, p *palette, text string) {
	body := ui.Column(c).MinWidth(0).AlignItems(ui.Stretch).Selectable().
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
		ui.Text(c, text).MinWidth(0).FontSize(14).LineHeight(1.45).Lang("zh-CN").
			TextColor(p.textPrimary).SelectionColor(p.blueBG)
	})
	selection := body.SelectedTexts()
	wasSelected := ui.Local(body, "selection", func() bool { return false })
	if len(selection) != 0 && !*wasSelected {
		a.note("正文 · 已划选文字")
		c.Invalidate()
	}
	*wasSelected = len(selection) != 0
}

func (a *application) actions(c *ui.Context, p *palette, m *message) {
	for _, link := range m.links {
		// A Link with no default URL keeps the link role and keyboard behavior.
		ui.Link(c.Key(link), link, "").TextColor(p.blueText).FocusRingColor(p.blueFocus).
			MinWidth(0).SingleLine().Ellipsis("…").OnClick(func() {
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
	ui.Row(c).Wrap().Gap(6).Children(func() {
		for _, code := range m.codes {
			b := ui.ButtonBase(c.Key(code)).Height(31).Padding(0, 9).Radius(16).
				AlignItems(ui.Center).Background(p.blueBG).Border(1, ui.Transparent).FocusRingColor(p.blueFocus).
				Label("复制验证码 " + code).OnClick(func() {
				if err := mygo.Clipboard.Write(transfer.TextData(code)); err != nil {
					a.fail("复制验证码", err)
					return
				}
				a.note("验证码 · 已复制")
				a.feedback("已复制")
			})
			if b.Pressed() || (!a.freeze && b.Hovered()) {
				b.Border(1, p.blueFocus)
			}
			b.Children(func() {
				ui.Text(c, code+"  ⧉").Font("monospace").FontSize(19).Bold().TextColor(p.blueText)
			})
		}
	})
}

type filePress struct {
	down, moved bool
	x, y        float32
}

func (a *application) fileCard(c *ui.Context, p *palette, file attachment) {
	statusBG, statusText := p.greenBG, p.greenText
	if file.state == remoteOnly {
		statusBG, statusText = p.amberBG, p.amberText
	}
	ui.Row(c).Height(fileHeight).AlignItems(ui.Center).Gap(6).Padding(0, 7, 0, 0).
		Background(p.bgSidebar).Border(1, p.borderSubtle).Radius(8).Children(func() {
		open := func() {
			if file.state == remoteOnly {
				a.remoteFeedback()
			} else if err := mygo.Shell.OpenPath(file.path); err != nil {
				a.fail("打开文件", err)
			} else {
				a.note("已请求打开 · " + file.name)
			}
		}
		card := ui.ButtonBase(c).Grow(1).MinWidth(0).FillHeight().Padding(0, 8).
			Gap(8).AlignItems(ui.Center).Label("打开文件 " + file.name).
			Cursor(ui.CursorGrab).FocusRingColor(p.blueFocus)
		// The gesture lives with the keyed list row, across paint passes.
		press := ui.Local(card, "press", func() filePress { return filePress{} })
		card.OnClick(func() {
			if !press.moved {
				open()
			}
			press.moved = false
		}).ObserveInput(func(ev ui.InputEvent) {
			if ev.Kind == ui.InputKeyDown && !press.down {
				press.moved = false
			}
		}).HandleInput(func(ev ui.InputEvent) bool {
			return a.fileInput(ev, press, file, p)
		})
		switch {
		case press.down && !press.moved:
			card.Background(p.bgActive)
		case !a.freeze && card.Hovered():
			card.Background(p.bgHover)
		}
		card.Children(func() {
			ui.Box(c).Size(16, 22).Shrink(0).Draw(func(painter *ui.Painter, rect ui.Rect) {
				for y := float32(5); y <= 15; y += 5 {
					for x := float32(4); x <= 9; x += 5 {
						painter.Fill(ui.Rect{X: rect.X + x, Y: rect.Y + y, W: 2, H: 2}, p.textSecondary, 1)
					}
				}
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, file.name).MinWidth(0).SingleLine().Ellipsis("…").FontWeight(600).TextColor(p.textPrimary)
				ui.Text(c, fileSize(file.size)).SingleLine().Font("monospace").FontSize(11).TextColor(p.textSecondary)
			})
			ui.Text(c, string(file.state)).Shrink(0).SingleLine().Padding(3, 6).Radius(6).
				Background(statusBG).Font("monospace").FontSize(10).TextColor(statusText)
		})
		if file.state != remoteOnly {
			chip(c, p, "在文件夹中显示", false, func() { a.reveal(file) })
		}
	})
}

func (a *application) fileInput(ev ui.InputEvent, press *filePress, file attachment, p *palette) bool {
	switch ev.Kind {
	case ui.InputPointerDown:
		if ev.Button == 0 {
			*press = filePress{down: true, x: ev.X, y: ev.Y}
			return true
		}
	case ui.InputPointerMove:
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
			return true
		}
	case ui.InputPointerUp:
		if press.down && ev.Button == 0 {
			press.down = false
			if ev.Canceled {
				press.moved = false
			}
			return true
		}
	}
	return false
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
			a.win.Invalidate()
		},
	})
	if err != nil {
		a.fail("拖出文件", err)
	}
}

func dragPreview(p *palette) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 34, 40))
	fill := func(r image.Rectangle, c ui.Color) {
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

func (a *application) galleryRow(c *ui.Context, p *palette, photos []*photo, row galleryRow) {
	ui.Row(c).Gap(galleryGap).Height(row.height).Children(func() {
		for i := row.first; i < row.first+row.count; i++ {
			photo := photos[i]
			b := ui.ButtonBase(c.Key(i)).Size(row.width, row.height).Shrink(0).Clip().Radius(8).
				Background(p.bgHover).FocusRingColor(p.blueFocus).Label("预览 " + photo.name).
				OnClick(func() { a.preview = lightbox{photos: photos, index: i, zoom: 1} })
			b.Children(func() {
				ui.Image(c, photo.bitmap).Fill().Fit(ui.Cover)
				if i == 3 && len(photos) > 4 {
					ui.Text(c, fmt.Sprintf("+%d", len(photos)-4)).Absolute().Right(7).Bottom(7).
						Padding(4, 8).Radius(6).Background(dark.accentFG).TextColor(dark.accent)
				}
			})
		}
	})
}
