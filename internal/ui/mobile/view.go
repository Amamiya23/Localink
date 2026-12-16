package mobile

import (
	"fmt"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"localink/internal/core/storage"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

func (a *App) palette() theme.Palette {
	c := ui.Current()
	return theme.Resolve(setting[string](a, "ui.theme"), c.Theme().Dark)
}

func (a *App) view() {
	c := ui.Current()
	ui.DynamicOn(func() string {
		a.revision.Get()
		return setting[string](a, "ui.theme")
	}, func(mode string) {
		widgets := func(dark bool) *ui.Theme {
			p := theme.Resolve(mode, dark)
			t := *p.Widgets()
			t.Background = p.Canvas()
			return &t
		}
		c.SetThemes(widgets(false), widgets(true))
		ui.DynamicOn(func() bool { return c.Theme().Dark }, func(bool) { a.content(a.palette()) })
	})
}

func (a *App) content(p theme.Palette) {
	c := ui.Current()
	ui.Effect(func() {
		a.revision.Get()
		if a.window != nil {
			style := mygo.BarStyleDark
			if c.Theme().Dark || a.preview.Active() {
				style = mygo.BarStyleLight
			}
			if style != a.barStyle {
				a.barStyle = style
				mygo.SystemBars.SetStyle(style)
			}
		}
	})
	root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch), s.Padding(6, 16, 8, 16))
	components.BindBackdrop(root, p, func() bool {
		a.revision.Get()
		a.dialogRevision.Get()
		return a.quick || a.picker || a.modal != nil || a.pairPending != nil
	}, func(blurred bool) { a.modalBlur = blurred })
	root.Children(func() {
		type route struct {
			page screen
			peer string
		}
		ui.DynamicOn(func() route { a.revision.Get(); return route{a.page, a.peer} }, func(route) {
			switch a.page {
			case devicesScreen:
				a.header(p, "设备", "", nil, func() {
					a.searchButton(p, "搜索全部内容")
					components.IconButton(p, components.Plus, 36, "添加设备", true, false, a.openAdd).Style(s.Radius(18))
				})
				a.searchField(p)
				tabBody(func() {
					ui.DynamicOn(func() bool { a.revision.Get(); return a.query != "" }, func(searching bool) {
						if searching {
							a.timeline(p)
						} else {
							ui.DynamicOn(func() uint64 { a.revision.Get(); return a.devicesLoaded }, func(uint64) { a.devices(p) })
						}
					})
				})
			case allScreen:
				a.header(p, "全部内容", "", nil, func() {
					a.searchButton(p, "搜索全部内容")
				})
				a.searchField(p)
				ui.Show(func() bool { a.revision.Get(); return a.query == "" }, func() { a.filterBar(p) })
				tabBody(func() { a.timeline(p) })
			case settingsScreen:
				a.header(p, "设置", "", nil, nil)
				components.SettingsPage(func() { a.settingsView(p) })
			case chatScreen:
				a.chat(p)
			case addScreen:
				a.addDevice(p)
			case qrScreen:
				ui.Dynamic(func() { a.revision.Get(); a.myQR(p) })
			}
		})
		ui.Show(func() bool { a.revision.Get(); return a.page <= settingsScreen }, func() { a.dock(p) })
	})
	ui.Show(func() bool { a.revision.Get(); return a.quick || a.picker }, func() { a.drawSheet(p) })
	ui.Dynamic(func() {
		a.dialogRevision.Get()
		if a.modal != nil {
			a.modal()
		}
	})
	ui.Dynamic(func() {
		a.revision.Get()
		if a.preview.Active() {
			a.drawPreview()
		} else {
			a.fullKey, a.fullPhoto, a.photos = photoKey{}, components.PhotoFrame{}, nil
		}
	})
	ui.Dynamic(func() {
		a.revision.Get()
		if a.pairPending != nil {
			a.incomingPair(p)
		}
	})
	a.toast.Draw(p)
}

func tabBody(body func()) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 170 * time.Millisecond, Ease: ui.EaseOut}, Pose: true, Opacity: true}), s.Enter(s.Y(6), s.Opacity(.55))).Children(body)
}

func (a *App) header(p theme.Palette, title, subtitle string, back func(), actions func()) {
	ui.Row().Key("header").Style(s.Height(54), s.NoShrink(true), s.Gap(8), s.Align(s.Center)).Children(func() {
		if back != nil {
			ui.Show(func() bool { a.revision.Get(); return !a.searchOpen }, func() {
				ui.Shortcut(0, ui.KeyBack, back)
			})
			components.IconButton(p, components.Back, 40, "返回", false, false, back).Style(s.Radius(20))
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			size := float32(28)
			if back != nil {
				size = 18
			}
			ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
				if a.page == chatScreen && a.online[a.peer] {
					ui.Box().Style(s.Width(7), s.Height(7), s.NoShrink(true), s.Radius(4), s.Background(p.GreenSolid)).Label("在线")
				}
				ui.Text(title).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(size), s.FontWeight(600), s.TextColor(p.TextPrimary))
			})
			if subtitle != "" {
				theme.Technical(ui.Text(subtitle)).Style(s.SingleLine(true), s.Ellipsis("…"), s.FontSize(11), s.TextColor(p.TextSecondary))
			}
		})
		if actions != nil {
			actions()
		}
	})
}

func (a *App) searchButton(p theme.Palette, label string) {
	components.IconButton(p, components.Search, 36, label, true, false, func() { a.searchOpen = true; a.invalidate() }).Style(s.Radius(18))
}

func (a *App) searchField(p theme.Palette) {
	ui.Show(func() bool { a.revision.Get(); return a.searchOpen }, func() { a.searchInput(p) })
}

func (a *App) searchInput(p theme.Palette) {
	closeSearch := func() {
		searched := a.searched != ""
		a.clearSearch()
		if searched {
			a.feedSeq++
			a.feed, a.feedErr = nil, nil
			a.refreshFeed()
		}
		a.invalidate()
	}
	ui.Shortcut(0, ui.KeyBack, closeSearch)
	ui.Row().Key("search").Style(s.Height(44), s.NoShrink(true), s.Padding(0, 7, 0, 12), s.Gap(8), s.Radius(22), s.Align(s.Center), components.FieldFrame(p)).Children(func() {
		components.Icon(components.Search, 16, p.TextSecondary)
		query := ui.NewSignal(a.query)
		ui.TextInput(query).OnChange(func() { a.query = query.Peek(); a.search(); a.invalidate() }).
			Placeholder("搜索内容").
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyEscape {
					return false
				}
				closeSearch()
				return true
			}).Style(s.Grow(1), s.MinWidth(0), s.Height(40), s.Padding(0), s.BorderWidth(0), s.BorderColor(s.Transparent), s.Background(s.Transparent)).Label("搜索内容").Lang("zh-CN").AutoFocus()

		components.IconButton(p, components.Close, 32, "关闭搜索", false, false, closeSearch)
	})
}

const dockHeight = 58
const dockClearance = dockHeight + 16

var dockGlass = shader.MustCompile(`package main
func Fragment(dst vec4, pos vec2) vec4 { return backdropSample(pos) }
`)

func (a *App) dock(p theme.Palette) {
	selected := ui.NewMemo(func() screen { a.revision.Get(); return a.page })
	position := ui.Spring(func() float32 { return float32(selected.Get()) }, ui.SpringOptions{Duration: 300 * time.Millisecond, Bounce: .08})
	shadow := s.Shadow(s.BoxShadow{Y: 3, Blur: 12, Color: p.Shadow})
	ui.Row().Style(s.Position(s.Absolute), s.Left(16), s.Right(16), s.Bottom(8), s.Height(dockHeight), s.Gap(10), s.Align(s.Center)).Label("底部分体 Dock").Children(func() {
		ui.Row().Style(s.Height(dockHeight), s.Grow(1), s.Padding(5), s.Align(s.Stretch), s.Radius(29), shadow).Children(func() {
			glass := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill)).Draw(func(canvas *ui.Painter, r ui.Rect) {
				canvas.Clip(r, r.H/2, func() {
					dockGlass.Draw(canvas, r, shader.Options{BackdropBlur: 10})
					tint := p.DockBG
					tint.A = 172
					canvas.Fill(r, tint, r.H/2)
				})
				w := (r.W - 10) / 3
				canvas.Fill(ui.Rect{X: r.X + 5 + w*position.Peek(), Y: r.Y + 5, W: w, H: r.H - 10}, p.AccentSoft, 24)
			})
			ui.Effect(func() { position.Get(); glass.Repaint() })
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill), s.Radius(29), s.BorderWidth(1), s.BorderColor(p.BorderSubtle))
			tabs := []struct {
				title string
				icon  *ui.SVG
			}{{"设备", components.Monitor}, {"全部", components.Inbox}, {"设置", components.Settings}}
			for index, tab := range tabs {
				page := screen(index)
				active := func() bool { return selected.Get() == page }
				fg := func() s.Color {
					if active() {
						return p.TextPrimary
					}
					return p.TextSecondary
				}
				ui.ButtonBase().Key(tab.title).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Radius(24), s.Align(s.Center), s.Justify(s.Center), s.Background(s.Transparent),
					ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 110 * time.Millisecond}, Pose: true}), s.Pressed(s.Scale(.92))).Label(tab.title).
					FocusRingColor(p.BlueFocus).OnClick(func() {
					if a.page != page {
						a.navigate(page)
					}
				}).Children(func() {
					ui.Column().Style(s.Align(s.Center), s.Gap(2)).Children(func() {
						components.Icon(tab.icon, 19, p.TextSecondary).Style(s.TextColor(fg), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 180 * time.Millisecond}, Colors: true, Pose: true}), s.When(active, s.Scale(1.08), s.Y(-1)))
						ui.Text(tab.title).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(fg), components.ControlColors)
					})
				})
			}
		})
		button := ui.ButtonBase().Style(s.Width(dockHeight), s.Height(dockHeight), s.NoShrink(true), s.Radius(29), s.Align(s.Center), s.Justify(s.Center), shadow).Label("快速发送").
			FocusRingColor(p.BlueFocus).OnClick(a.openQuick)
		components.ControlFeedback(button, p.Accent, p.AccentHover, p.AccentHover, false, .9).Children(func() {
			components.Icon(components.Plus, 24, p.AccentFG).Style(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut}, Pose: true}), s.When(func() bool { a.revision.Get(); return a.quick }, s.Rotate(45), s.Scale(.85)))
		})
	})
}

func (a *App) devices(p theme.Palette) {
	if len(a.conversations) == 0 {
		if a.devicesLoaded == 0 {
			return
		}
		if a.deviceInfo == nil {
			a.empty(p, "读取设备失败", false, func() {
				components.Button(p, "重试", false, false, a.refreshDevices)
			})
			return
		}
		a.empty(p, "在另一台设备上也打开 Localink", true, func() {
			components.Button(p, "添加第一台设备", true, false, a.openAdd).Style(s.Radius(20)).Style(s.Height(42))
		})
		return
	}
	ui.ScrollView().Scrollbars(false).TrackScroll(a.pageScroll).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(1), s.Radius(18), s.Overflow(s.Clip), s.Align(s.Stretch), s.Background(p.Divider)).Children(func() {
			for _, row := range a.conversations {
				a.conversationRow(p, row)
			}
		})
		ui.Box().Style(s.Height(dockClearance), s.NoShrink(true))
	})
}

func (a *App) conversationRow(p theme.Palette, row storage.ConversationSummary) {
	peer := row.PeerDeviceID
	button := ui.ButtonBase().Style(s.Width(s.Fill), s.MinHeight(72), s.Padding(12, 14), s.Gap(12), s.Align(s.Center)).
		Label(row.PeerDisplayName).FocusRingColor(p.BlueFocus).OnClick(func() { a.openChat(peer, "") })
	components.ControlFeedback(button, p.BGSurface, p.BGHover, p.BGActive, false, 1).Children(func() {
		ui.Row().Style(s.Width(44), s.Height(44), s.NoShrink(true), s.Radius(14), s.Background(p.BGHover), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			components.Icon(components.DeviceIcon(row.PeerDeviceType), 20, p.TextPrimary)
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3), s.Align(s.Stretch)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				statusDot(p, a.online[peer])
				ui.Text(row.PeerDisplayName).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(theme.GroupSize), s.FontWeight(s.Bold))
				if m := row.LastMessage; m != nil {
					theme.Technical(ui.Text(clockLabel(m.CreatedAt))).Style(s.FontSize(11)).Style(s.TextColor(p.TextSecondary))
				}
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				preview := a.previews[peer]
				if m := row.LastMessage; m != nil && preview == "" {
					preview = m.TextContent
				}
				ui.Text(preview).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(theme.ControlSize), s.TextColor(p.TextSecondary))
				if row.UnreadCount > 0 {
					ui.Text(fmt.Sprint(row.UnreadCount)).Style(s.MinWidth(20), s.Height(20), s.Padding(0, 5), s.Radius(10), s.Background(p.Accent), s.TextColor(p.AccentFG), s.FontSize(11))
				}
			})
		})
	})
}

func statusDot(p theme.Palette, online bool) {
	color := p.TextMuted
	if online {
		color = p.GreenSolid
	}
	ui.Box().Style(s.Width(7), s.Height(7), s.NoShrink(true), s.Background(color), s.Radius(4))
}

func (a *App) empty(p theme.Palette, text string, brand bool, body func()) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Padding(16), s.Gap(14), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		if brand && a.symbol != nil {
			ui.Image(a.symbol).Fit(ui.Contain).Style(s.Width(64), s.Height(64))
		}
		ui.Text(text).Style(s.FontSize(theme.BodySize), s.TextColor(p.TextSecondary))
		if body != nil {
			body()
		}
	})
}

func (a *App) filterBar(p theme.Palette) {
	ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill), s.Height(48), s.NoShrink(true)).Key("filters").Scrollbars(false).Children(func() {
		ui.Row().Style(s.Height(44), s.Gap(7), s.Align(s.Center)).Children(func() {
			ui.DynamicOn(func() int { a.revision.Get(); return a.filter }, func(filter int) {
				for i, name := range []string{"全部", "文本", "链接", "图片", "文件"} {
					components.FilterChip(p, name, filter == i, false, func() {
						a.filter = i
						a.scroll.ScrollTo(0, 0)
						a.invalidate()
						a.refreshFeed()
					}).Style(s.Shrink(0))
				}
			})
			label := func() string {
				a.revision.Get()
				if a.source != "" {
					return a.peerName(a.source)
				}
				return "来源设备"
			}
			button, arrow := choiceButton(p, "来源设备", func() ([]components.Action, int) {
				current := 0
				choices := []components.Action{{Label: "所有设备", Run: func() { a.filterSource("") }}}
				for _, row := range a.conversations {
					if a.source == row.PeerDeviceID {
						current = len(choices)
					}
					choices = append(choices, components.Action{Label: row.PeerDisplayName, Run: func() { a.filterSource(row.PeerDeviceID) }})
				}
				return choices, current
			})
			button.Style(s.NoShrink(true), s.Height(44), s.Align(s.Center)).Group().Children(func() {
				ui.Row().Style(s.Height(29), s.Width(112), s.Justify(s.SpaceBetween), s.Padding(0, 12), s.Gap(4), s.Radius(15), s.Align(s.Center), components.ControlColors, s.Background(p.BGHover), s.GroupPressed(s.Background(p.BGActive))).Children(func() {
					choiceValue(p, label, theme.ControlSize)
					arrow()
				})
			})
		})
	})
}

func (a *App) filterSource(source string) {
	a.source = source
	a.scroll.ScrollTo(0, 0)
	a.invalidate()
	a.refreshFeed()
}
