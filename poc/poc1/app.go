package main

import (
	_ "embed"
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed assets/localink-tray-mono.png
var trayIcon []byte

const appName = "Localink PoC-1"

type application struct {
	win      *mygo.Window
	tray     *mygo.Tray
	quitting bool
	palette  *ui.Signal[*palette]
	ctx      *ui.Context

	messages []message
	visible  *ui.Signal[[]int]
	filter   *ui.Signal[filter]
	list     *ui.ListElement[int, int]
	scroll   *ui.ScrollState
	freeze   *ui.Signal[bool]

	draft       *ui.Signal[string]
	composing   bool
	event       *ui.Signal[string]
	eventBad    *ui.Signal[bool]
	toast       *ui.Signal[string]
	cancelToast func()
	preview     *ui.Signal[lightbox]
}

func main() {
	mygo.App.SetName(appName)
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run() error {
	dir, err := os.MkdirTemp("", "localink-poc1-samples-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	data, err := createFixtures(dir)
	if err != nil {
		return err
	}

	a := newApplication(generateMessages(data))
	mygo.App.WhenReady(a.open)
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { a.quitting = true })
	mygo.App.OnSecondInstance(func([]string, string) { a.show("再次启动 · 已恢复窗口") })
	if runtime.GOOS == "darwin" {
		mygo.App.OnActivate(func(hasVisibleWindows bool) {
			if !hasVisibleWindows && a.win != nil && !a.quitting {
				a.show("Dock · 已恢复窗口")
			}
		})
	}
	return mygo.App.Run()
}

func newApplication(messages []message) *application {
	return &application{
		messages: messages,
		palette:  ui.NewSignal(&light),
		event:    ui.NewSignal("就绪"),
		visible:  ui.NewSignalFunc(matchingIndices(messages, all), nil),
		filter:   ui.NewSignal(filter(all)),
		scroll:   ui.NewScrollState(),
		draft:    ui.NewSignal(""),
		toast:    ui.NewSignal(""),
		eventBad: ui.NewSignal(false),
		preview:  ui.NewSignalFunc(lightbox{}, nil),
		freeze:   ui.NewSignal(false),
	}
}

func (a *application) open() {
	style := mygo.TitleBarHidden
	if runtime.GOOS == "darwin" {
		style = mygo.TitleBarHiddenInset
	}
	a.win = mygo.NewWindow(mygo.WindowOptions{
		Title: appName, Width: 960, Height: 700, MinWidth: 800, MinHeight: 580,
		TitleBarStyle: style, TitleBarHeight: 42, Content: ui.View(a.view),
	})
	a.win.OnFileDrop(func(e *mygo.FileDropEvent) { a.queueDrop(e.Paths) })
	a.win.OnClose(func(e *mygo.CloseEvent) {
		if a.tray != nil && !a.quitting {
			e.PreventDefault()
			a.note("关闭窗口 · 已隐藏至托盘")
			a.win.Hide()
		}
	})
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: "显示主窗口", Click: func(*mygo.MenuItem, *mygo.Window) { a.show("托盘 · 已恢复窗口") }},
		{Label: "隐藏主窗口", Click: func(*mygo.MenuItem, *mygo.Window) {
			a.note("托盘 · 已隐藏窗口")
			a.win.Hide()
		}},
		{Type: mygo.MenuItemSeparator},
		{Label: "退出 PoC-1", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
	var err error
	a.tray, err = mygo.NewTray(mygo.TrayOptions{
		ID: "localink-poc1", Icon: trayIcon, IconIsTemplate: true, ToolTip: appName, Menu: menu,
	})
	if err != nil {
		log.Printf("tray: %v", err)
		a.note("托盘不可用 · 关闭窗口将退出")
	} else if runtime.GOOS == "windows" {
		a.tray.OnClick(func() { a.show("托盘 · 已恢复窗口") })
	}
}

func (a *application) show(event string) {
	if a.win == nil || a.quitting {
		return
	}
	a.win.Show()
	if a.win.IsMinimized() {
		a.win.Restore()
	}
	a.win.Focus()
	a.note(event)
}

func (a *application) note(event string) {
	a.event.Set(event)
	a.eventBad.Set(false)
}

func (a *application) fail(action string, err error) {
	log.Printf("%s: %v", action, err)
	a.event.Set(action + "失败 · " + err.Error())
	a.eventBad.Set(true)
}

func (a *application) feedback(text string) {
	if a.cancelToast != nil {
		a.cancelToast()
	}
	a.toast.Set(text)
	a.cancelToast = a.ctx.After(1500*time.Millisecond, func() { a.toast.Set("") })
}

func (a *application) view() {
	a.ctx = ui.Current()
	ui.Dynamic(func() { a.layout(a.palette.Get()) })
	ui.Dynamic(a.drawLightbox)
	ui.Dynamic(a.drawToast)
}

func (a *application) layout(p *palette) {
	a.ctx.SetTheme(p.widgets)
	over := ui.NewSignal(false)

	root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.bgApp))
	root.OnFileDragOver(over.Set).OnFileDrop(a.queueDrop)
	root.Children(func() {
		ui.Dynamic(func() { a.titleBar(p) })
		ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
			a.sidebar(p)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Stretch)).Children(func() {
				a.toolbar(p)
				a.feed(p)
				a.composer(p)
			})
		})
		ui.Show(func() bool { return over.Get() && !a.preview.Get().open() }, func() {
			ui.Box().Style(s.Position(s.Absolute), s.Top(50), s.Right(8), s.Bottom(8), s.Left(8), s.Background(alpha(p.blueBG, 0xd9)), s.BorderWidth(2), s.BorderColor(p.blueFocus), s.BorderStyle(s.Dashed), s.Radius(12), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text("松手添加本地文件").Style(s.FontSize(18), s.FontWeight(s.Bold), s.TextColor(p.blueText))
			})
		})
	})
}

func alpha(color s.Color, opacity uint8) s.Color {
	color.A = opacity
	return color
}

func (a *application) titleBar(p *palette) {
	c := ui.Current()
	bar := c.TitleBar().Get()
	left := bar.Left
	if runtime.GOOS == "darwin" {
		left = max(left, 76)
	}
	ui.Row().Style(s.Height(max(42, bar.Height, bar.Bottom)), s.NoShrink(true), s.Align(s.Center), s.Background(p.bgSidebar), s.Padding(0, bar.Right+10, 0, left+12)).
		Children(func() {
			ui.Row().Style(s.Grow(1), s.Height(s.Fill), s.Align(s.Center)).DragWindow().Children(func() {
				ui.Text("Localink").Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(p.textPrimary))
			})
			label := "深色"
			if p.key == "dark" {
				label = "浅色"
			}
			chip(p, label, false, func() {
				if p.key == "dark" {
					a.palette.Set(&light)
				} else {
					a.palette.Set(&dark)
				}
			})
		})
}

func (a *application) sidebar(p *palette) {
	ui.Column().Style(s.Width(196), s.NoShrink(true), s.Padding(16, 12), s.Gap(12), s.Background(p.bgSidebar), s.Align(s.Stretch)).Children(func() {
		ui.Row().Style(s.Height(38), s.Padding(0, 10), s.Gap(9), s.Align(s.Center), s.Background(p.bgActive), s.Radius(8)).Children(func() {
			ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(p.greenSolid))
			ui.Text("本机验证").Style(s.FontWeight(600), s.TextColor(p.textPrimary))
		})
		ui.Column().Style(s.Grow(1)).DragWindow()
		ui.Text("PoC-1").Style(s.FontSize(12), s.Font("monospace"), s.TextColor(p.textSecondary)).DragWindow()
	})
}

func (a *application) toolbar(p *palette) {
	ui.Column().Style(s.Padding(10, 12, 6, 12), s.Gap(7), s.NoShrink(true)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(5), s.Align(s.Center)).Children(func() {
			ui.Dynamic(func() {
				active := a.filter.Get()
				for i, label := range filters {
					f := filter(i)
					chip(p, label, f == active, func() { a.setFilter(f) }).Selected(f == active)
				}
			})
			ui.Spacer()
			chip(p, "顶部", false, func() { a.list.ScrollTo(0, s.Start) })
			chip(p, "底部", false, func() { a.list.ScrollToEnd() })
			chip(p, "复合气泡", false, func() {
				a.setFilter(all)
				a.list.ScrollTo(compoundID-1, s.Start)
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Height(27), s.Padding(0, 8), s.Gap(8), s.Radius(5), s.Background(p.bgSidebar), s.Align(s.Center)).Children(func() {
			fg := func() s.Color {
				if a.eventBad.Get() {
					return p.redText
				}
				return p.textSecondary
			}
			ui.Text(a.event).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(12), s.TextColor(fg))
			ui.Text(func() string { return fmt.Sprintf("%d / %d", len(a.visible.Get()), len(a.messages)) }).
				Style(s.NoShrink(true), s.Font("monospace"), s.FontSize(12), s.TextColor(p.textSecondary))
		})
	})
}

func (a *application) setFilter(f filter) {
	if f != a.filter.Peek() {
		a.filter.Set(f)
		a.visible.Set(matchingIndices(a.messages, f))
		a.list.ScrollTo(0, s.Start)
	}
}

func (a *application) feed(p *palette) {
	a.list = ui.List(a.visible, func(i int) int { return a.messages[i].id }, func(i int, _ ui.ListRow) {
		a.bubble(p, &a.messages[i])
	})
	a.list.TrackScroll(a.scroll).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Label("消息列表")
	ui.Watch(a.scroll.Y, func(y, lastY float32) {
		if y != lastY {
			a.freeze.Set(true)
			ui.OnCleanup(a.ctx.After(160*time.Millisecond, func() { a.freeze.Set(false) }))
		} else {
			a.freeze.Set(false)
		}
	})
}

func (a *application) composer(p *palette) {
	ui.Row().Style(s.Height(98), s.Gap(8), s.NoShrink(true), s.Background(p.bgSidebar), s.Align(s.End), s.Padding(8, 12, 10, 12)).
		Children(func() {
			field := ui.TextArea(a.draft).Placeholder("输入消息")
			field.Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Background(p.bgSurface), s.BorderWidth(1), s.BorderColor(p.borderStrong), s.TextColor(p.textPrimary)).Label("消息输入").Lang("zh-CN")

			field.OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyEnter || k.Mods != 0 {
					return false
				}
				if a.send(k.Text()) {
					k.SetText("")
				}
				return true
			})
			var beforeIME string
			ui.Watch(field.Composing, func(composing, previous bool) {
				switch {
				case composing:
					beforeIME = a.draft.Peek()
					a.note("IME · 组合输入中")
				case previous && a.draft.Peek() != beforeIME:
					a.note("IME · 已上屏")
				case previous:
					a.note("IME · 组合结束")
				}
				a.composing = composing
			})
			button := ui.PrimaryButton("发送").Style(s.Width(66), s.Height(32), s.Justify(s.Center)).
				OnClick(func() {
					if !field.Composing() && a.send(a.draft.Peek()) {
						a.draft.Set("")
					}
				})
			button.Disabled(field.Composing)
		})
}

func (a *application) send(text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	a.appendMessages([]message{textMessage(0, text)})
	a.note("消息已发送")
	return true
}

func (a *application) appendMessages(messages []message) {
	for _, m := range messages {
		m.id, m.local = len(a.messages)+1, true
		a.messages = append(a.messages, m)
	}
	a.filter.Set(all)
	a.visible.Set(matchingIndices(a.messages, all))
	a.list.ScrollTo(len(a.messages)-1, s.End)
}

func (a *application) queueDrop(paths []string) {
	paths = append([]string(nil), paths...)
	go func() {
		var messages []message
		var failed int
		for _, path := range paths {
			m, err := inspectDrop(path)
			if err != nil {
				failed++
				log.Printf("drop %q: %v", path, err)
				continue
			}
			messages = append(messages, m)
		}
		a.ctx.Post(func() {
			if len(messages) > 0 {
				a.appendMessages(messages)
			}
			a.note(fmt.Sprintf("拖入 · 已添加 %d 项", len(messages)))
			if failed > 0 {
				a.event.Set(a.event.Peek() + fmt.Sprintf(" · %d 项无法读取", failed))
				a.eventBad.Set(true)
			}
		})
	}()
}

func (a *application) drawToast() {
	if a.toast.Get() == "" {
		return
	}
	p := a.palette.Get()
	if a.preview.Get().open() {
		p = &dark
	}
	ui.Overlay(func() {
		ui.Row().Style(s.Position(s.Absolute), s.Left(12), s.Right(12), s.Bottom(108), s.Justify(s.Center)).
			Children(func() {
				ui.Text(a.toast).Style(s.FontSize(13), s.FontWeight(550), s.Padding(9, 14), s.Radius(10), s.Background(p.accent), s.TextColor(p.accentFG))
			})
	})
}
