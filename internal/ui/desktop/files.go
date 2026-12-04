package desktop

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/storage"
)

func (a *App) openFile(att storage.Attachment) {
	a.fail("打开文件", mygo.Shell.OpenPath(att.Local.Locator))
}

func (a *App) reveal(att storage.Attachment) {
	if !available(att) {
		a.toast.Show("请先拉取文件")
		a.invalidate()
		return
	}
	mygo.Shell.ShowItemInFolder(att.Local.Locator)
}

func (a *App) pull(att storage.Attachment) {
	a.do("拉取文件", func() error { return a.engine.DownloadAttachment(att.AttID) })
}

func (a *App) relink(att storage.Attachment) {
	a.choose(mygo.OpenDialogOptions{Title: "重新关联 " + att.FileName}, func(paths []string) error {
		err := a.engine.RelinkAttachment(a.ctx, att.AttID, paths[0])
		if err == nil {
			a.main(func() { a.refreshFeed("") })
		}
		return err
	})
}

func (a *App) save(att storage.Attachment) {
	win := a.window
	a.do("另存为", func() error {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: win, Title: "另存为", DefaultPath: att.FileName})
		if err == nil && path != "" {
			err = copyFile(att.Local.Locator, path)
		}
		return err
	})
}

func copyFile(src, target string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	source, err := in.Stat()
	if err != nil {
		return err
	}
	if destination, err := os.Stat(target); err == nil && os.SameFile(source, destination) {
		return nil
	}
	out, err := os.CreateTemp(filepath.Dir(target), ".localink-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	_, err = io.Copy(out, in)
	if err := errors.Join(err, out.Close()); err != nil {
		return err
	}
	return os.Rename(out.Name(), target)
}

type pressState struct {
	down, moved bool
	x, y        float32
}

func (a *App) fileDrag(b ui.Element, att storage.Attachment, click func()) {
	press := ui.Local(b, "file-press", func() pressState { return pressState{} })
	b.Cursor(ui.CursorGrab).OnClick(func() {
		if !press.moved && click != nil {
			click()
		}
		press.moved = false
	}).ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputKeyDown && !press.down {
			press.moved = false
		}
	}).HandleInput(func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputPointerDown:
			if ev.Button == 0 {
				*press = pressState{down: true, x: ev.X, y: ev.Y}
				return true
			}
		case ui.InputPointerMove:
			if press.down {
				dx, dy := ev.X-press.x, ev.Y-press.y
				if !press.moved && dx*dx+dy*dy >= 16 {
					press.moved = true
					if available(att) {
						a.startFileDrag(att, press)
					} else {
						a.toast.Show("请先拉取到本地后再拖出")
						a.invalidate()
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
	})
}

func (a *App) startFileDrag(att storage.Attachment, press *pressState) {
	if a.window == nil {
		return
	}
	if _, err := os.Stat(att.Local.Locator); err != nil {
		a.engine.VerifyAttachmentsAsync([]string{att.AttID})
		a.fail("拖出文件", err)
		return
	}
	data, err := transfer.FileData(att.Local.Locator)
	if err == nil {
		err = a.window.StartDataDrag(data, transfer.DragOptions{
			Operations: transfer.Copy,
			Done: func(result transfer.Result) {
				press.down = false
				a.fail("拖出文件", result.Err)
			},
		})
	}
	a.fail("拖出文件", err)
}
