package desktop

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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

func (a *App) composer(p theme.Palette) {
	c := ui.Current()
	peer := a.page
	d := a.draft(peer)
	ui.Column().Style(s.Height(128), s.NoShrink(true), s.Align(s.Stretch), s.Padding(8, contentInset, 14, contentInset)).Children(func() {
		ui.Column().Style(s.Height(106), s.NoShrink(true), s.Gap(6), s.Align(s.Stretch), s.Radius(12), components.FieldFrame(p), s.Background(p.BGSurface), s.Padding(8, 13, 9, 13)).
			Children(func() {
				value := ui.NewSignal(d.text)
				// A failed send restores unsent text to the draft.
				ui.Watch(a.changed.Get, func(_, _ uint64) { value.Set(d.text) })
				field := ui.TextArea(value).OnChange(func() { d.text = value.Peek() }).Placeholder("输入消息…")
				field.Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.FontSize(theme.BodySize), s.LineHeight(1.5), s.Padding(2, 0), s.Background(s.Transparent), s.BorderWidth(0), s.BorderColor(s.Transparent), s.TextColor(p.TextPrimary)).Label("消息输入").Lang("zh-CN")

				field.OnTextKey(func(k ui.TextKey) bool {
					if k.Key != ui.KeyEnter || k.Mods != 0 {
						return false
					}
					if a.sendDraft(peer, d, k.Text()) {
						d.text = ""
						k.SetText("")
					}
					return true
				})
				field.OnPaste(func(text string) bool {
					data := c.Clipboard().Data(transfer.FileList, transfer.PNG)
					if paths, err := data.Files(); err == nil && len(paths) != 0 {
						d.paths = append(d.paths, paths...)
						a.invalidate()
						return true
					}
					if text == "" {
						if png, err := data.Read(transfer.PNG); err == nil && len(png) != 0 {
							d.pngs = append(d.pngs, png)
							a.invalidate()
							return true
						}
					}
					return false
				})
				ui.Dynamic(func() {
					a.changed.Get()
					count := len(d.paths) + len(d.pngs)
					ui.Row().Style(s.Height(33), s.NoShrink(true), s.Gap(8), s.Align(s.Center)).Children(func() {
						components.ToolButton(p, components.Paperclip, "选择文件", func() { a.chooseForDraft(peer, false) })
						components.ToolButton(p, components.Picture, "选择图片", func() { a.chooseForDraft(peer, true) })
						if count > 0 {
							components.Button(p, fmt.Sprintf("%d 个附件 ×", count), false, false, func() {
								d.paths, d.pngs = nil, nil
								a.invalidate()
							}).Label("清除待发送附件")
						}
						ui.Spacer()
						components.Button(p, "发送", true, false, func() {
							if !field.Composing() && a.sendDraft(peer, d, d.text) {
								d.text = ""
								value.Set("")
							}
						}).Style(s.Width(53)).Disabled(func() bool {
							return field.Composing() || d.sending || (strings.TrimSpace(value.Get()) == "" && count == 0)
						})
					})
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
	a.invalidate()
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
				a.feed().follow = true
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
		if len(paths) > 1 {
			a.sendDroppedFiles(peer, paths)
			return
		}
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
		a.modal = func() {
			c := ui.Current()
			p := theme.Resolve(setting[string](a.settings, "ui.theme"), c.Theme().Dark)
			components.ConfirmModal(p, "发送文件", fmt.Sprintf("发送 %d 个文件给 %s？", len(paths), d.DisplayName),
				"确认发送", false, a.closeModal, func() { send(d.DeviceID) })
		}
	default:
		a.modal = func() {
			c := ui.Current()
			p := theme.Resolve(setting[string](a.settings, "ui.theme"), c.Theme().Dark)
			components.Modal(p, "选择接收设备", 430, a.closeModal, func() {
				ui.ScrollView().Style(s.MaxHeight(210)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Align(s.Stretch), s.Gap(5)).Children(func() {
						for _, d := range a.devices {
							b := ui.ButtonBase().Label(d.DisplayName).OnClick(func() { send(d.DeviceID) }).FocusRingColor(p.BlueFocus)
							components.ControlFeedback(b, s.Transparent, p.BGHover, p.BGActive, false, .98).Style(s.Height(35), s.Radius(8), s.Align(s.Center), s.Padding(0, navInset)).Children(func() {
								components.DevicePill(p, d.DisplayName, d.DeviceType, d.online)
							})
						}
					})
				})
			})
		}
	}
	a.invalidate()
}

func (a *App) closeModal() { a.modal = nil; a.invalidate() }
