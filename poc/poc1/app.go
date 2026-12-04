package main

import (
	_ "embed"
	"fmt"
	"log"
	"math"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

//go:embed assets/localink-tray-mono.png
var trayIcon []byte

const appName = "Localink PoC-1"

type application struct {
	win      *mygo.Window
	tray     *mygo.Tray
	quitting bool
	palette  *palette

	messages []message
	visible  []int
	filter   filter
	list     ui.ListState
	scroll   ui.ScrollState
	lastY    float32
	quietAt  time.Time
	freeze   bool

	draft     string
	composing bool
	beforeIME string
	event     string
	eventBad  bool
	toast     string
	toastEnd  time.Time
	preview   lightbox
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
	a := &application{messages: messages, palette: &light, event: "就绪"}
	a.visible = matchingIndices(messages, all)
	return a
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
	a.win.Invalidate()
}

func (a *application) note(event string) {
	a.event, a.eventBad = event, false
}

func (a *application) fail(action string, err error) {
	log.Printf("%s: %v", action, err)
	a.event, a.eventBad = action+"失败 · "+err.Error(), true
}

func (a *application) feedback(text string) {
	a.toast = text
	a.toastEnd = time.Time{}
}

func (a *application) view(c *ui.Context) {
	p := a.palette
	c.SetTheme(p.widgets)
	if dy := math.Abs(float64(a.scroll.Y - a.lastY)); dy > .5 {
		a.quietAt = c.Now().Add(160 * time.Millisecond)
		a.lastY = a.scroll.Y
	}
	a.freeze = c.Now().Before(a.quietAt)
	if a.freeze {
		c.After(a.quietAt.Sub(c.Now()))
	}

	root := ui.Column(c).Fill().Background(p.bgApp)
	over := root.FileDragOver()
	if paths := root.DroppedFiles(); len(paths) != 0 {
		a.queueDrop(paths)
	}
	root.Children(func() {
		a.titleBar(c, p)
		ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			a.sidebar(c, p)
			ui.Column(c).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
				a.toolbar(c, p)
				a.feed(c, p)
				a.composer(c, p)
			})
		})
		if over && !a.preview.open() {
			ui.Box(c).Absolute().Top(50).Right(8).Bottom(8).Left(8).
				Background(alpha(p.blueBG, 0xd9)).Border(2, p.blueFocus).BorderStyle(ui.BorderDashed).
				Radius(12).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text(c, "松手添加本地文件").FontSize(18).Bold().TextColor(p.blueText)
			})
		}
	})
	a.drawLightbox(c)
	a.drawToast(c)
}

func alpha(color ui.Color, opacity uint8) ui.Color {
	color.A = opacity
	return color
}

func (a *application) titleBar(c *ui.Context, p *palette) {
	bar := c.TitleBar()
	left := bar.Left
	if runtime.GOOS == "darwin" {
		left = max(left, 76)
	}
	ui.Row(c).Height(max(42, bar.Height, bar.Bottom)).Shrink(0).
		AlignItems(ui.Center).Background(p.bgSidebar).Padding(0, bar.Right+10, 0, left+12).
		Children(func() {
			ui.Row(c).Grow(1).FillHeight().AlignItems(ui.Center).DragWindow().Children(func() {
				ui.Text(c, "Localink").FontSize(15).Bold().TextColor(p.textPrimary)
			})
			label := "深色"
			if p.key == "dark" {
				label = "浅色"
			}
			chip(c, p, label, false, func() {
				a.palette = &dark
				if p.key == "dark" {
					a.palette = &light
				}
			})
		})
}

func (a *application) sidebar(c *ui.Context, p *palette) {
	ui.Column(c).Width(196).Shrink(0).Padding(16, 12).Gap(12).Background(p.bgSidebar).
		AlignItems(ui.Stretch).Children(func() {
		ui.Row(c).Height(38).Padding(0, 10).Gap(9).AlignItems(ui.Center).
			Background(p.bgActive).Radius(8).Children(func() {
			ui.Box(c).Size(7, 7).Radius(4).Background(p.greenSolid)
			ui.Text(c, "本机验证").FontWeight(600).TextColor(p.textPrimary)
		})
		ui.Column(c).Grow(1).DragWindow()
		ui.Text(c, "PoC-1").FontSize(12).Font("monospace").TextColor(p.textSecondary).DragWindow()
	})
}

func (a *application) toolbar(c *ui.Context, p *palette) {
	ui.Column(c).Padding(10, 12, 6).Gap(7).Shrink(0).Children(func() {
		ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Children(func() {
			for i, label := range filters {
				f := filter(i)
				chip(c, p, label, f == a.filter, func() { a.setFilter(f) }).Selected(f == a.filter)
			}
			ui.Spacer(c)
			chip(c, p, "顶部", false, func() { a.list.ScrollTo(0, ui.Start) })
			chip(c, p, "底部", false, a.list.ScrollToEnd)
			chip(c, p, "复合气泡", false, func() {
				a.setFilter(all)
				a.list.ScrollTo(compoundID-1, ui.Start)
			})
		})
		ui.Row(c).FillWidth().Height(27).Padding(0, 8).Gap(8).Radius(5).
			Background(p.bgSidebar).AlignItems(ui.Center).Children(func() {
			fg := p.textSecondary
			if a.eventBad {
				fg = p.redText
			}
			ui.Text(c, a.event).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").FontSize(12).TextColor(fg)
			ui.Text(c, fmt.Sprintf("%d / %d", len(a.visible), len(a.messages))).
				Shrink(0).Font("monospace").FontSize(12).TextColor(p.textSecondary)
		})
	})
}

func (a *application) setFilter(f filter) {
	if f != a.filter {
		a.filter = f
		a.visible = matchingIndices(a.messages, f)
		a.list.ScrollTo(0, ui.Start)
	}
}

func (a *application) feed(c *ui.Context, p *palette) {
	ui.List(c, &a.list, len(a.visible)).
		ItemKey(func(i int) any { return a.messages[a.visible[i]].id }).
		TrackScroll(&a.scroll).Grow(1).MinHeight(0).FillWidth().Label("消息列表").
		Rows(func(r ui.ListRow) {
			a.bubble(r.Context, p, &a.messages[a.visible[r.Index]])
		})
}

func (a *application) composer(c *ui.Context, p *palette) {
	ui.Row(c).Height(98).Padding(8, 12, 10).Gap(8).Shrink(0).
		Background(p.bgSidebar).AlignItems(ui.End).Children(func() {
		field := ui.TextArea(c, &a.draft).Grow(1).MinWidth(0).FillHeight().
			Label("消息输入").Placeholder("输入消息").Lang("zh-CN").
			Background(p.bgSurface).Border(1, p.borderStrong).TextColor(p.textPrimary)
		field.OnTextKey(func(k ui.TextKey) bool {
			if k.Key != ui.KeyEnter || k.Mods != 0 {
				return false
			}
			if a.send(k.Text()) {
				k.SetText("")
			}
			return true
		})
		composing := field.Composing()
		switch {
		case composing && !a.composing:
			a.note("IME · 组合输入中")
		case !composing && a.composing && a.draft != a.beforeIME:
			a.note("IME · 已上屏")
		case !composing && a.composing:
			a.note("IME · 组合结束")
		}
		if composing != a.composing {
			c.Invalidate() // The diagnostics strip precedes the composer.
		}
		a.composing = composing
		a.beforeIME = a.draft
		button := ui.PrimaryButton(c, "发送").Width(66).Height(32).Justify(ui.Center).
			OnClick(func() {
				if !composing && a.send(a.draft) {
					a.draft = ""
				}
			})
		button.Disabled(composing)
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
	a.setFilter(all)
	a.visible = matchingIndices(a.messages, a.filter)
	a.list.ScrollToEnd()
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
		mygo.RunOnMain(func() {
			if len(messages) > 0 {
				a.appendMessages(messages)
			}
			a.note(fmt.Sprintf("拖入 · 已添加 %d 项", len(messages)))
			if failed > 0 {
				a.event += fmt.Sprintf(" · %d 项无法读取", failed)
				a.eventBad = true
			}
			a.win.Invalidate()
		})
	}()
}

func (a *application) drawToast(c *ui.Context) {
	if a.toast == "" {
		return
	}
	if a.toastEnd.IsZero() {
		a.toastEnd = c.Now().Add(1500 * time.Millisecond)
	}
	if !c.Now().Before(a.toastEnd) {
		a.toast = ""
		return
	}
	c.After(a.toastEnd.Sub(c.Now()))
	p := a.palette
	if a.preview.open() {
		p = &dark
	}
	ui.Overlay(c, func() {
		ui.Row(c).Absolute().Left(12).Right(12).Bottom(108).Justify(ui.Center).
			Children(func() {
				ui.Text(c, a.toast).FontSize(13).FontWeight(550).Padding(9, 14).
					Radius(10).Background(p.accent).TextColor(p.accentFG)
			})
	})
}
