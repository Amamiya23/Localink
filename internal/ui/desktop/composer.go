package desktop

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/storage"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

type draft struct {
	text    string
	paths   []string
	pngs    [][]byte
	sending bool
}

func (a *App) draft(peer string) *draft {
	d := a.drafts[peer]
	if d == nil {
		d = &draft{}
		a.drafts[peer] = d
	}
	return d
}

func (a *App) composer(c *ui.Context, p theme.Palette) {
	peer := a.page
	d := a.draft(peer)
	ui.Column(c).Height(128).Shrink(0).Padding(8, contentInset, 14).AlignItems(ui.Stretch).Children(func() {
		ui.Column(c).Height(106).Shrink(0).Padding(8, 13, 9).Gap(6).AlignItems(ui.Stretch).
			Radius(12).Border(1, p.ControlBorder).Background(p.BGSurface).Children(func() {
			field := ui.TextArea(c, &d.text).Grow(1).MinHeight(0).FillWidth().
				Label("消息输入").Placeholder("输入消息…").Lang("zh-CN").FontSize(theme.BodySize).LineHeight(1.5).
				Padding(2, 0).Background(ui.Transparent).Border(0, ui.Transparent).TextColor(p.TextPrimary)
			field.OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyEnter || k.Mods != 0 {
					return false
				}
				if a.sendDraft(peer, d, k.Text()) {
					k.SetText("")
				}
				return true
			})
			services := c.Services()
			field.OnPaste(func(text string) bool {
				data := services.ReadClipboardData(transfer.FileList, transfer.PNG)
				if paths, err := data.Files(); err == nil && len(paths) != 0 {
					d.paths = append(d.paths, paths...)
					return true
				}
				if text == "" {
					if png, err := data.Read(transfer.PNG); err == nil && len(png) != 0 {
						d.pngs = append(d.pngs, png)
						return true
					}
				}
				return false
			})
			composing := field.Composing()
			count := len(d.paths) + len(d.pngs)
			ui.Row(c).Height(33).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
				components.ToolButton(c, p, components.Paperclip, "选择文件", func() { a.chooseForDraft(peer, false) })
				components.ToolButton(c, p, components.Picture, "选择图片", func() { a.chooseForDraft(peer, true) })
				if count > 0 {
					components.Button(c, p, fmt.Sprintf("%d 个附件 ×", count), false, false, func() {
						d.paths, d.pngs = nil, nil
					}).Label("清除待发送附件")
				}
				ui.Spacer(c)
				components.Button(c, p, "发送", true, false, func() {
					if a.sendDraft(peer, d, d.text) {
						d.text = ""
					}
				}).Width(53).Radius(7).Disabled(composing || d.sending || (strings.TrimSpace(d.text) == "" && count == 0))
			})
		})
	})
}

func (a *App) sendDraft(peer string, d *draft, text string) bool {
	if d.sending || strings.TrimSpace(text) == "" && len(d.paths)+len(d.pngs) == 0 {
		return false
	}
	paths, images := d.paths, d.pngs
	d.paths, d.pngs, d.sending = nil, nil, true
	a.run(func() {
		var err error
		var unsentText string
		if strings.TrimSpace(text) != "" {
			if _, err = a.engine.SendText(a.ctx, peer, text); err != nil {
				unsentText = text
			}
		}
		for len(images) > 0 && err == nil {
			if _, err = a.engine.SendClipboardImage(a.ctx, peer, images[0]); err == nil {
				images = images[1:]
			}
		}
		if len(paths) != 0 && err == nil {
			paths, err = a.sendFilePaths(peer, paths)
		}
		a.main(func() {
			d.sending = false
			d.paths = append(paths, d.paths...)
			d.pngs = append(images, d.pngs...)
			if unsentText != "" {
				if d.text == "" {
					d.text = unsentText
				} else {
					d.text = unsentText + "\n" + d.text
				}
			}
			a.fail("发送", err)
			if a.page == peer {
				a.feed().list.ScrollToEnd()
				a.refreshFeed("")
			}
			a.invalidate()
		})
	})
	return true
}

func (a *App) sendFilePaths(peer string, paths []string) ([]string, error) {
	sent, err := a.engine.SendFiles(a.ctx, peer, paths)
	if err == nil {
		return nil, nil
	}
	if len(sent) == 0 {
		return paths, err
	}
	return a.unsentPaths(paths, sent), err
}

func (a *App) unsentPaths(paths []string, sent []storage.Message) []string {
	queued := make(map[string]int)
	for _, message := range sent {
		attachments, err := a.engine.ListAttachments(a.ctx, message.MsgID)
		if err != nil {
			continue
		}
		for _, file := range attachments {
			queued[file.Local.Locator]++
		}
	}
	var remaining []string
	for _, path := range paths {
		absolute, _ := filepath.Abs(path)
		if queued[absolute] != 0 {
			queued[absolute]--
		} else {
			remaining = append(remaining, path)
		}
	}
	return remaining
}

func (a *App) choose(options mygo.OpenDialogOptions, accept func([]string) error) {
	options.Parent = a.window
	a.do("选择文件", func() error {
		paths, err := mygo.Dialog.Open(options)
		if err == nil && len(paths) > 0 {
			err = accept(paths)
		}
		return err
	})
}

func (a *App) chooseForDraft(peer string, images bool) {
	opts := mygo.OpenDialogOptions{Title: "选择文件", Multiple: true}
	if images {
		opts.Title = "选择图片"
		opts.Filters = []mygo.FileFilter{{Name: "图片", Extensions: []string{"png", "jpg", "jpeg", "webp", "gif", "bmp", "tiff", "heic", "avif"}}}
	}
	a.choose(opts, func(paths []string) error {
		a.main(func() {
			d := a.draft(peer)
			d.paths = append(d.paths, paths...)
			a.invalidate()
		})
		return nil
	})
}

func (a *App) drop(paths []string) {
	if a.modalOpen() || a.modalBlur {
		return
	}
	paths = slices.Clone(paths)
	send := func(peer string) {
		a.closeModal()
		a.do("发送文件", func() error {
			if peer == "" {
				return errors.New("请选择接收设备")
			}
			_, err := a.sendFilePaths(peer, paths)
			return err
		})
	}
	if a.page != allPage && a.page != settingsPage {
		send(a.page)
		return
	}
	switch len(a.devices) {
	case 0:
		a.toast.Show("请先添加设备")
	case 1:
		d := a.devices[0]
		a.modal = func(c *ui.Context) {
			p := theme.Resolve(setting[string](a.settings, "ui.theme"), c.Theme().Dark)
			components.ConfirmModal(c, p, "发送文件", fmt.Sprintf("发送 %d 个文件给 %s？", len(paths), d.DisplayName),
				"确认发送", false, a.closeModal, func() { send(d.DeviceID) })
		}
	default:
		a.modal = func(c *ui.Context) {
			p := theme.Resolve(setting[string](a.settings, "ui.theme"), c.Theme().Dark)
			components.Modal(c, p, "选择接收设备", 430, a.closeModal, func() {
				ui.Scroll(c).MaxHeight(210).Children(func() {
					ui.Column(c).FillWidth().AlignItems(ui.Stretch).Gap(5).Children(func() {
						for _, d := range a.devices {
							a.navItem(c.Key(d.DeviceID), p, d.DisplayName, false, func() {
								send(d.DeviceID)
							}, func() {
								components.DevicePill(c, p, d.DisplayName, d.DeviceType, d.online)
							})
						}
					})
				})
			})
		}
	}
	a.invalidate()
}

func (a *App) closeModal() { a.modal = nil }
