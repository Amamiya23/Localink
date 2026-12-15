package desktop

import (
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

const (
	sidebarWidth   = 196
	titlebarHeight = 42
	contentInset   = 20
	filterHeight   = 42
)

func (a *App) view() {
	c := ui.Current()
	ui.DynamicOn(func() string {
		a.changed.Get()
		return setting[string](a.settings, "ui.theme")
	}, func(mode string) {
		if mode == theme.Dark || mode == theme.Light {
			c.SetTheme(theme.Resolve(mode, false).Widgets())
		} else {
			c.SetThemes(theme.Resolve(theme.Light, false).Widgets(), theme.Resolve(theme.Dark, true).Widgets())
		}
		ui.DynamicOn(func() bool { return c.Theme().Dark }, func(dark bool) {
			a.layout(theme.Resolve(mode, dark))
		})
	})
}

func (a *App) layout(p theme.Palette) {
	root := ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(p.BGApp), style.Align(style.Stretch))
	components.BindBackdrop(root, p, func() bool { a.changed.Get(); return a.pair != nil || a.modal != nil || a.incoming != nil }, func(blur bool) { a.modalBlur = blur })
	over := ui.NewSignal(false)
	root.OnFileDrop(a.drop).OnFileDragOver(over.Set)
	root.Children(func() {
		ui.Dynamic(func() { a.changed.Get(); a.sidebar(p) })
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Stretch)).Children(func() {
			type headerState struct {
				page    string
				open    bool
				devices uint64
			}
			ui.DynamicOn(func() headerState { a.changed.Get(); return headerState{a.page, a.search.open, a.devicesRevision} }, func(headerState) { ui.Dynamic(func() { a.header(p) }) })
			ui.DynamicOn(func() bool { a.changed.Get(); return a.page == settingsPage }, func(settings bool) {
				if settings {
					components.SettingsPage(func() {
						ui.Dynamic(func() { a.changed.Get(); a.settingsView(p) })
					})
					return
				}
				ui.Dynamic(func() {
					a.changed.Get()
					hasFilters := a.page == allPage && len(a.devices) > 0 && strings.TrimSpace(a.search.input) == ""
					f := a.feed()
					if hasFilters {
						ui.Row().Style(style.Height(filterHeight), style.Padding(0, contentInset), style.Align(style.Center), style.Gap(6), style.NoShrink(true)).
							Draw(func(painter *ui.Painter, r ui.Rect) {
								painter.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, p.Divider, 0)
							}).Children(func() {
							ui.Dynamic(func() { a.filterControls(p, f) })
						})
					}
					a.timeline(p, f)
				})
			})
			ui.DynamicOn(func() string { a.changed.Get(); return a.page }, func(page string) {
				if page != allPage && page != settingsPage {
					a.composer(p)
				}
			})
		})
		ui.Dynamic(func() {
			if over.Get() && !a.modalOpen() && !a.modalBlur {
				a.dropzone(p)
			}
		})
	})
	ui.Dynamic(func() {
		a.changed.Get()
		if a.pair != nil {
			a.pairView(p)
		}
		if a.modal != nil {
			a.modal()
		}
		a.drawPreview()
		if a.incoming != nil {
			a.incomingPairView(p)
		}
	})
	a.toast.Draw(p)
}

func (a *App) modalOpen() bool {
	return a.pair != nil || a.modal != nil || a.incoming != nil || a.preview.Active()
}

func (a *App) sidebar(p theme.Palette) {
	ui.Column().Style(style.Width(sidebarWidth), style.NoShrink(true), style.Background(p.BGSidebar), style.Align(style.Stretch)).DragWindow().
		Draw(func(painter *ui.Painter, r ui.Rect) {
			painter.Fill(ui.Rect{X: r.X + r.W - 1, Y: r.Y, W: 1, H: r.H}, p.Divider, 0)
		}).Children(func() {
		if runtime.GOOS == "darwin" {
			ui.Row().Style(style.Height(38), style.NoShrink(true)).Children(func() {
				ui.Box().Style(style.Width(76))
				ui.Box().Style(style.Height(style.Fill), style.Grow(1)).DragWindow()
			})
		}
		ui.Row().Style(style.Height(titlebarHeight), style.Padding(0, 16), style.Gap(7), style.Align(style.Center), style.NoShrink(true)).DragWindow().Children(func() {
			if a.symbol != nil {
				ui.Image(a.symbol).Fit(ui.Contain).Style(style.Width(22), style.Height(22))
			}
			ui.Text(Name).Style(style.FontSize(16), style.FontWeight(650))
		})
		ui.Column().Style(style.Padding(0, 8, 10, 8), style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
			a.navItem(p, "全部内容", a.page == allPage, func() { a.navigate(allPage, "") }, func() {
				navLabel(p, components.Inbox, "全部内容", a.page == allPage)
			})
			ui.Row().Style(style.Height(26), style.NoShrink(true), style.Padding(0, 8), style.Align(style.Center), style.Margin(14, 0, 0, 0)).DragWindow().Children(func() {
				ui.Text("已配对设备").Style(style.FontSize(12), style.FontWeight(600), style.TextColor(p.TextSecondary))
			})
			ui.ScrollView().Style(style.MaxHeight(320), style.MinHeight(0)).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Align(style.Stretch), style.Gap(2)).Children(func() {
					for _, peer := range a.devices {
						a.navItem(p, peer.DisplayName, a.page == peer.DeviceID, func() {
							a.navigate(peer.DeviceID, "")
						}, func() {
							color, status := p.BorderStrong, "离线"
							if peer.online {
								color, status = p.GreenSolid, "在线"
							}
							ui.Box().Style(style.Width(6), style.Height(6), style.NoShrink(true), style.Radius(3), style.Background(color)).Label(status)
							fg, weight := p.TextSecondary, 400
							if peer.online || a.page == peer.DeviceID {
								fg = p.TextPrimary
							}
							if a.page == peer.DeviceID {
								weight = 600
							}
							components.Icon(components.DeviceIcon(peer.DeviceType), 16, fg)
							ui.Text(peer.DisplayName).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…"), style.FontSize(14), style.FontWeight(style.Weight(
								weight)), style.TextColor(fg))
							if peer.unread > 0 {
								label := fmt.Sprint(peer.unread)
								if peer.unread > 99 {
									label = "99+"
								}
								ui.Row().Style(style.Height(18), style.MinWidth(18), style.NoShrink(true), style.Padding(0, 5), style.Radius(9), style.Align(style.Center), style.Justify(style.Center), style.Background(p.BGHover)).
									Label(fmt.Sprintf("%d 条未读", peer.unread)).Children(func() {
									theme.Technical(ui.Text(label)).Style(style.FontSize(10), style.FontWeight(600), style.TextColor(p.TextSecondary))
								})
							}
						})
					}
				})
			})
			ui.Box().Style(style.Grow(1)).DragWindow()
			ui.Box().Style(style.Height(1), style.NoShrink(true), style.Background(p.Divider), style.Margin(0, 0, 7, 0)).DragWindow()
			a.navItem(p, "添加设备", a.pair != nil, a.openPair, func() {
				navLabel(p, components.Plus, "添加设备", a.pair != nil)
			})
			a.navItem(p, "设置", a.page == settingsPage, func() { a.navigate(settingsPage, "") }, func() {
				navLabel(p, components.Settings, "设置", a.page == settingsPage)
			})
		})
	})
}

func navLabel(p theme.Palette, icon *ui.SVG, label string, selected bool) {
	color, weight := p.TextSecondary, 500
	if selected {
		color, weight = p.TextPrimary, 600
	}
	components.Icon(icon, 16, color)
	ui.Text(label).Style(style.FontSize(14), style.FontWeight(style.Weight(weight)), style.TextColor(color))
}

func (a *App) navItem(p theme.Palette, label string, selected bool, click, body func()) {
	// Checked retains the accessible state without Selected's solid accent fill.
	b := ui.ButtonBase().Style(style.Height(35), style.NoShrink(true), style.Padding(0, 9), style.Gap(8), style.Radius(8), style.Align(style.Center), style.Justify(style.Start)).Label(label).Checked(selected).OnClick(click).FocusRingColor(p.BlueFocus)
	bg, hover, pressed := style.Transparent, p.BGHover, p.BGActive
	if selected {
		bg, hover, pressed = p.BGActive, p.BGActive, p.BorderSubtle
	}
	components.ControlFeedback(b, bg, hover, pressed, false, .97).Children(body)
	if a.page != settingsPage {
		quiet := a.feed().quiet
		b.Style(style.Dynamic(func() style.Attr {
			if quiet.Get() {
				return style.Hover(style.Background(bg))
			}
			return style.Hover(style.Background(hover))
		}))
	}
}

func (a *App) header(p theme.Palette) {
	c := ui.Current()
	bar := c.TitleBar().Get()
	left := float32(contentInset)
	if runtime.GOOS != "darwin" {
		left += bar.Left
	}
	bg := p.BGApp
	if a.page == settingsPage {
		bg = p.BGSidebar
	}
	ui.Row().Style(style.Height(titlebarHeight), style.NoShrink(true), style.Padding(0, bar.Right+6, 0, left), style.Gap(6), style.Background(bg), style.Align(style.Center)).DragWindow().Children(func() {
		ui.Row().Style(style.Height(style.Fill), style.MinWidth(0), style.Grow(1), style.Gap(8), style.Align(style.Center)).DragWindow().Children(func() {
			switch a.page {
			case allPage:
				ui.Text("全部内容").Style(style.FontSize(16), style.FontWeight(600))
			case settingsPage:
				ui.Text("设置").Style(style.FontSize(16), style.FontWeight(600))
			default:
				d := a.device(a.page)
				if d.online {
					ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.NoShrink(true), style.Background(p.GreenSolid)).Label("在线")
				}
				ui.Text(d.DisplayName).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.MaxWidth(168), style.FontSize(16), style.FontWeight(600))
				if !d.online {
					ui.Text(endpoint(d)).Style(style.MinWidth(0), style.FontSize(theme.MetadataSize), style.SingleLine(true), style.Ellipsis("…"), style.TextColor(p.TextSecondary))
				}
			}
		})
		if a.page != settingsPage {
			a.searchControl(p)
		}
		if a.page != allPage && a.page != settingsPage {
			a.deviceMenu(p, a.device(a.page))
		}
		if a.page != settingsPage && bar.Right > 0 {
			ui.Box().Style(style.Width(1), style.Height(14), style.NoShrink(true), style.Background(p.Divider)).DragWindow()
		}
	})
}

func (a *App) searchControl(p theme.Palette) {
	label := "搜索全部内容"
	if a.page != allPage {
		label = "搜索此会话"
	}
	width := float32(32)
	if a.search.open {
		width = 184
	}
	search := ui.Row().Style(style.Height(34), style.NoShrink(true), style.Overflow(style.Clip), style.Align(style.Center), style.Justify(style.End))
	search.Style(style.Width(width)).Children(func() {
		if !a.search.open {
			components.IconButton(p, components.Search, 32, label, false, false, func() { a.search.open = true; a.invalidate() })
			return
		}
		close := func() { a.search.open, a.search.input = false, ""; a.observeSearch(); a.invalidate() }
		ui.Row().Key("field").Style(style.Width(style.Fill), style.Height(34), style.Gap(2), style.Padding(0, 2, 0, 9), style.Radius(8), components.FieldFrame(p), style.Align(style.Center)).Children(func() {
			components.Icon(components.Search, 14, p.TextSecondary)
			query := ui.NewSignal(a.search.input)
			ui.TextInput(query).OnChange(func() { a.search.input = query.Peek(); a.observeSearch(); a.invalidate() }).
				Placeholder(label).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyEscape && k.Mods == 0 {
						k.SetText("")
						close()
						return true
					}
					return false
				}).Key(a.page).Style(style.Grow(1), style.MinWidth(0), style.Height(32), style.Padding(0, 3), style.FontSize(theme.ControlSize), style.Background(style.Transparent), style.BorderWidth(0), style.BorderColor(style.Transparent)).Label(label).
				Lang("zh-CN").
				FocusRingColor(p.BlueFocus).AutoFocus()

			components.IconButton(p, components.Close, 28, "关闭搜索", false, false, close)
		})
	})
}

func (a *App) filterControls(p theme.Palette, f *feedState) {
	for i, label := range filters {
		kind := contentFilter(i)
		components.FilterChip(p, label, kind == f.filter, f.quiet.Get(), func() { a.filter(kind, f.source) })
	}
	ui.Spacer()
	label := "来源设备"
	if f.source != "" {
		label = a.device(f.source).DisplayName
	}
	items := []components.Action{{Label: "全部设备", Run: func() { a.filter(f.filter, "") }}}
	for _, d := range a.devices {
		items = append(items, components.Action{Label: d.DisplayName, Run: func() { a.filter(f.filter, d.DeviceID) }})
	}
	components.Select(p, label, "来源设备", 112, f.quiet.Get(), items)
}

func (a *App) timeline(p theme.Palette, f *feedState) {
	s := &a.search
	cards, list, scroll, err := f.cards, &f.list, f.scroll, f.err
	if s.query != "" {
		cards, list, scroll, err = s.cards, &s.list, s.scroll, s.err
	}
	switch {
	case err != nil:
		a.empty(p, "读取内容失败", err.Error(), func() {
			components.Button(p, "重试", false, false, func() { a.refreshFeed("") })
		})
		return
	case s.query != "" && s.busy && len(cards) == 0:
		a.empty(p, "正在搜索…", "", nil)
		return
	case s.query != "" && len(cards) == 0:
		a.empty(p, "没有匹配的内容", "", nil)
		return
	case s.query == "" && a.page == allPage && len(a.devices) == 0:
		a.empty(p, "在另一台设备上也打开 Localink", "", func() {
			components.Button(p, "添加第一台设备", true, false, a.openPair)
		})
		return
	case s.query == "" && !f.loaded:
		a.empty(p, "正在加载…", "", nil)
		return
	case len(cards) == 0 && a.page != allPage:
		a.empty(p, "拖入文件或输入消息", "", nil)
		return
	case len(cards) == 0:
		a.empty(p, "暂无内容", "", nil)
		return
	}
	chat := a.page != allPage && s.query == ""
	more := func() {
		components.Button(p, "加载更早的内容", false, f.quiet.Get(), func() {
			f.count += pageSize
			f.list.HoldPlace()
			a.refreshFeed("")
		}).Disabled(f.loading)
	}
	layout := ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch))
	layout.Children(func() {
		if chat && f.more {
			ui.Row().Style(style.Padding(4), style.Justify(style.Center)).Children(func() { ui.Dynamic(more) })
		}
		l := ui.List(cards, func(item card) string { return item.MsgID }, func(item card, row ui.ListRow) {
			ui.Dynamic(func() { a.drawCard(p, f.quiet.Get(), item, chat, s.match) })
		}).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Padding(5, 0)).Label("内容列表")
		l.TrackScroll(scroll)
		components.BindScrollQuiet(scroll, f.quiet)
		*list = l
		ui.OnCleanup(func() { *list = nil })
		if chat {
			if f.target != "" {
				if i := slices.IndexFunc(cards, func(item card) bool { return item.MsgID == f.target }); i >= 0 {
					l.ScrollTo(i, style.Center)
				}
			} else if f.follow {
				l.ScrollToEnd()
			}
			f.target, f.follow = "", false
		}
		ui.Effect(func() {
			scroll.Y()
			scroll.MaxY()
			first, last := l.Visible()
			a.verifyViewport(cards, first, last, f)
		})
		if a.page == allPage && s.query == "" && f.more {
			ui.Row().Style(style.Padding(4), style.Justify(style.Center)).Children(func() { ui.Dynamic(more) })
		}
	})
}

func (a *App) empty(p theme.Palette, title, caption string, action func()) {
	ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(12), style.Padding(14)).Children(func() {
		if a.symbol != nil && a.page == allPage && len(a.devices) == 0 && a.search.query == "" {
			ui.Image(a.symbol).Fit(ui.Contain).Style(style.Width(72), style.Height(72))
		}
		ui.Text(title).Style(style.FontSize(17), style.FontWeight(650))
		if caption != "" {
			ui.Text(caption).Style(style.TextColor(p.TextSecondary))
		}
		if action != nil {
			action()
		}
	})
}

func (a *App) dropzone(p theme.Palette) {
	label := "松手后选择接收设备"
	switch {
	case a.page != allPage && a.page != settingsPage:
		label = "松手发送给 " + a.device(a.page).DisplayName
	case len(a.devices) == 0:
		label = "请先添加设备"
	case len(a.devices) == 1:
		label = "松手后确认发送给 " + a.devices[0].DisplayName
	}
	bg := p.BlueBG
	bg.A = 0xea
	ui.Column().Style(style.Position(style.Absolute), style.Top(50), style.Bottom(8), style.Left(8), style.Right(8), style.Radius(12), style.BorderStyle(style.Dashed), style.BorderWidth(2), style.BorderColor(p.BlueFocus), style.Background(bg), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		ui.Text(label).Style(style.FontSize(19), style.FontWeight(style.Bold), style.TextColor(p.BlueText))
	})
}
