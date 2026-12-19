package desktop

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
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
	c.Root().Style(style.Background(style.Transparent))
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
	root := ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch))
	components.BindBackdrop(root, p, func() bool { a.changed.Get(); return a.dialogOpen() }, func(blur bool) { a.modalBlur = blur })
	over := ui.NewSignal(false)
	root.OnFileDrop(a.drop).OnFileDragOver(over.Set)
	root.Children(func() {
		a.sidebar(p)
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Background(p.BGApp), style.Align(style.Stretch)).Children(func() {
			ui.DynamicOn(func() string { a.changed.Get(); return a.page }, func(string) { ui.Dynamic(func() { a.header(p) }) })
			ui.DynamicOn(func() bool { a.changed.Get(); return a.page == settingsPage }, func(settings bool) {
				if settings {
					components.SettingsPage(func() { a.settingsView(p) })
					return
				}
				ui.Show(func() bool {
					a.changed.Get()
					return a.page == allPage && len(a.devices) > 0 && strings.TrimSpace(a.search.input) == ""
				}, func() {
					f := a.feed()
					ui.Row().Style(style.Height(filterHeight), style.Padding(0, contentInset), style.Align(style.Center), style.Gap(6), style.NoShrink(true)).
						Draw(func(painter *ui.Painter, r ui.Rect) {
							painter.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, p.Divider, 0)
						}).Children(func() {
						a.filterControls(p, f)
					})
				})
				a.bindTimeline(p)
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
	ui.Show(func() bool { a.changed.Get(); return a.storageOpen }, func() { a.storageDialog(p) })
	ui.DynamicOn(func() *pairingView { a.changed.Get(); return a.pair }, func(v *pairingView) {
		if v != nil {
			a.pairView(p, v)
		}
	})
	ui.Dynamic(func() {
		a.changed.Get()
		if a.modal != nil {
			a.modal()
		}
		a.drawPreview()
		if a.incoming != nil {
			a.incomingPairView(p)
		}
	})
	a.sendProgress(p)
	a.toast.Draw(p)
}

func (a *App) dialogOpen() bool {
	return a.pair != nil || a.modal != nil || a.incoming != nil || a.storageOpen
}

func (a *App) modalOpen() bool {
	return a.dialogOpen() || a.preview.Active()
}

func (a *App) sidebar(p theme.Palette) {
	material := ui.Current().Vibrancy()
	ui.DynamicOn(func() mygo.Vibrancy {
		a.changed.Get()
		if !material.Get() {
			return mygo.VibrancyNone
		}
		return a.sidebarMaterial().native
	}, func(native mygo.Vibrancy) {
		colors := p
		switch native {
		case mygo.VibrancyNone:
		case mygo.VibrancyAcrylic:
			colors = p.AcrylicSidebar()
		default:
			colors.BGSidebar = style.Transparent
		}
		a.sidebarContent(colors)
	})
}

func (a *App) sidebarContent(p theme.Palette) {
	ui.Column().Style(style.Width(sidebarWidth), style.NoShrink(true), style.Background(p.BGSidebar), style.Align(style.Stretch)).DragWindow().Children(func() {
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
			ui.Text(Name).Style(style.FontSize(theme.TitleSize), style.FontWeight(600))
			ui.Box().Style(style.Grow(1)).DragWindow()
			a.sidebarUpdateButton(p)
		})
		ui.Column().Style(style.Padding(0, 8, 10, 8), style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
			a.navItem(p, components.Inbox, "全部内容", func() bool { return a.page == allPage }, func() { a.navigate(allPage, "") }, nil).
				Style(style.When(func() bool { a.changed.Get(); return a.page != allPage }, style.Hover(style.Background(p.NavHover))))
			ui.Row().Style(style.Height(28), style.NoShrink(true), style.Padding(0, 3, 0, navInset), style.Align(style.Center), style.Margin(12, 0, 0, 0)).DragWindow().Children(func() {
				ui.Text("已配对设备").Style(style.FontSize(theme.MetadataSize), style.FontWeight(500), style.TextColor(p.TextSecondary))
				ui.Box().Style(style.Grow(1)).DragWindow()
				components.IconButton(p, components.Plus, 28, "添加设备", false, false, a.openPair)
			})
			ui.ScrollView().Style(style.MaxHeight(320), style.MinHeight(0)).ScrollbarInsets(style.Pad(2, 2, 2, 0)).Children(func() {
				group := ui.Column().Style(style.Width(style.Fill), style.Align(style.Stretch), style.Gap(2))
				group.Children(func() {
					track := hoverTrack(group, p.NavHover, 35, 8)
					ui.ForStore(func() []device { a.changed.Get(); return a.devices }, func(d device) string { return d.DeviceID }, func(peer *ui.Store[device]) {
						d := peer.Peek()
						row := a.navItem(p, components.DeviceIcon(d.DeviceType), d.DisplayName, func() bool { return a.page == d.DeviceID }, func() { a.navigate(d.DeviceID, "") }, peer)
						track(row.PopoverMenu(func(menu *ui.Menu) { a.deviceMenu(menu, peer.Peek()) }))
					})
				})
			})
			ui.Box().Style(style.Grow(1)).DragWindow()
			a.navItem(p, components.Settings, "设置", func() bool { return a.page == settingsPage }, func() { a.navigate(settingsPage, "") }, nil).
				Style(style.When(func() bool { a.changed.Get(); return a.page != settingsPage }, style.Hover(style.Background(p.NavHover))))
		})
	})
}

const navInset = 10

func (a *App) navItem(p theme.Palette, icon *ui.SVG, label string, active func() bool, click func(), peer *ui.Store[device]) ui.Element {
	selected := ui.NewMemo(func() bool { a.changed.Get(); return active() })
	name := func() string { return label }
	if peer != nil {
		name = func() string { return peer.Get().DisplayName }
	}
	// Checked retains the accessible state without Selected's solid accent fill.
	b := ui.ButtonBase().Style(style.Height(35), style.NoShrink(true), style.Padding(0, 14, 0, navInset), style.Gap(8), style.Radius(8), style.Align(style.Center), style.Justify(style.Start)).Label(name).Checked(selected).OnClick(click).FocusRingColor(p.BlueFocus)
	return components.ControlFeedback(b, style.Transparent, style.Transparent, p.NavPressed, false, .98).Style(
		style.When(selected, style.Background(p.NavSelected), style.Hover(style.Background(p.NavSelected)), style.Pressed(style.Background(p.NavPressed))),
	).Children(func() {
		ink := style.When(func() bool { return selected.Get() || peer != nil && peer.Get().online }, style.TextColor(p.TextPrimary))
		components.Icon(icon, 16, p.TextSecondary).Style(ink, components.ControlColors, style.When(selected, style.TextColor(p.BlueText)))
		ui.Text(name).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…"), style.FontSize(13), style.TextColor(p.TextSecondary), ink, style.When(selected, style.FontWeight(550)))
		if peer == nil {
			return
		}
		ui.DynamicOn(func() int64 { return peer.Get().unread }, func(count int64) {
			if count <= 0 {
				return
			}
			text := fmt.Sprint(count)
			if count > 99 {
				text = "99+"
			}
			ui.Row().Style(style.Height(18), style.MinWidth(18), style.NoShrink(true), style.Padding(0, 5), style.Radius(9), style.Align(style.Center), style.Justify(style.Center), style.Background(p.BGHover)).
				Label(fmt.Sprintf("%d 条未读", count)).Children(func() {
				theme.Technical(ui.Text(text)).Style(style.FontSize(10), style.FontWeight(600), style.TextColor(p.TextSecondary))
			})
		})
		status := func() string {
			if peer.Get().online {
				return "在线"
			}
			return "离线"
		}
		b.Description(status)
		ui.Box().Style(style.Width(6), style.Height(6), style.NoShrink(true), style.Radius(3), style.Background(p.TextMuted),
			style.When(func() bool { return peer.Get().online }, style.Background(p.GreenSolid))).Label(status)
	})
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
		bg = p.BGSettings
	}
	ui.Row().Style(style.Height(titlebarHeight), style.NoShrink(true), style.Padding(0, bar.Right+6, 0, left), style.Gap(6), style.Background(bg), style.Align(style.Center)).DragWindow().Children(func() {
		if a.page == settingsPage {
			ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Right(0), style.Bottom(0), style.Height(1),
				components.ControlColors, style.Background(style.Transparent), style.When(func() bool { return a.settingsScroll.Y() > .5 }, style.Background(p.Divider))).DragWindow()
		}
		title := style.Of(style.FontSize(theme.TitleSize), style.FontWeight(550))
		ui.Row().Style(style.Height(style.Fill), style.MinWidth(0), style.Grow(1), style.Gap(8), style.Align(style.Center)).DragWindow().Children(func() {
			switch a.page {
			case allPage:
				ui.Text("全部内容").Style(title)
			case settingsPage:
				ui.Text("设置").Style(title)
			default:
				peer := func() device { a.changed.Get(); return a.device(a.page) }
				online := ui.NewMemo(func() bool { return peer().online })
				ui.Show(online, func() {
					ui.Box().Style(style.Width(7), style.Height(7), style.Radius(4), style.NoShrink(true), style.Background(p.GreenSolid)).Label("在线")
				})
				ui.Text(func() string { return peer().DisplayName }).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.MaxWidth(168), title)
				ui.Show(func() bool { return !online.Get() }, func() {
					ui.Text(func() string { return endpoint(peer()) }).Style(style.MinWidth(0), style.FontSize(theme.MetadataSize), style.SingleLine(true), style.Ellipsis("…"), style.TextColor(p.TextSecondary))
				})
			}
		})
		if a.page != settingsPage {
			a.searchControl(p)
		}
	})
}

func (a *App) searchControl(p theme.Palette) {
	label := "搜索全部内容"
	if a.page != allPage {
		label = "搜索此会话"
	}
	open := ui.NewMemo(func() bool { a.changed.Get(); return a.search.open })
	ui.Row().Style(style.Height(34), style.NoShrink(true), style.Overflow(style.Clip), style.Align(style.Center), style.Justify(style.End),
		style.Width(34), style.Radius(8), style.BorderWidth(1), style.BorderColor(style.Transparent),
		style.When(open, style.Width(184), components.FieldFrame(p)),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 170 * time.Millisecond}, Width: true, Colors: true})).Children(func() {
		ui.Show(func() bool { return !open.Get() }, func() {
			components.IconButton(p, components.Search, 32, label, false, false, func() { a.search.open = true; a.invalidate() })
		}, func() {
			close := func() { a.search.open, a.search.input = false, ""; a.observeSearch(); a.invalidate() }
			ui.Row().Key("field").Style(style.Width(182), style.NoShrink(true), style.Height(32), style.Gap(2), style.Padding(0, 2, 0, 9), style.Align(style.Center)).Children(func() {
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
	})
}

func (a *App) filterControls(p theme.Palette, f *feedState) {
	ui.DynamicOn(func() contentFilter { a.changed.Get(); return f.filter }, func(filter contentFilter) {
		ui.Dynamic(func() {
			quiet := f.quiet.Get()
			group := ui.Row().Style(style.Gap(6), style.Align(style.Center))
			group.Children(func() {
				track := hoverTrack(group, p.BGActive, 29, 15)
				for i, label := range filters {
					kind := contentFilter(i)
					chip := components.FilterChip(p, label, kind == filter, quiet, func() { a.filter(kind, f.source) })
					if kind != filter {
						chip.Style(style.Background(style.Transparent), style.Hover(style.Background(style.Transparent)))
					}
					if !quiet {
						track(chip)
					}
				}
			})
		})
	})
	ui.Spacer()
	label := func() string {
		a.changed.Get()
		if f.source != "" {
			return a.device(f.source).DisplayName
		}
		return "来源设备"
	}
	components.Select(p, label, "来源设备", 112, func() ([]components.Action, int) {
		current := 0
		items := []components.Action{{Label: "全部设备", Run: func() { a.filter(f.filter, "") }}}
		for _, d := range a.devices {
			if f.source == d.DeviceID {
				current = len(items)
			}
			items = append(items, components.Action{Label: d.DisplayName, Run: func() { a.filter(f.filter, d.DeviceID) }})
		}
		return items, current
	}).Style(style.When(f.quiet, style.Hover(style.Background(p.BGSurface), style.BorderColor(p.BorderSubtle))))
}

func (a *App) bindTimeline(p theme.Palette) {
	// Keep the measured rows and scroll anchor across data and overlay updates.
	type view struct {
		feed          *feedState
		scroll        *ui.ScrollState
		emptyRevision uint64
	}
	ui.DynamicOn(func() view {
		rev := a.changed.Get()
		f := a.feed()
		if a.search.query != "" {
			if len(a.search.cards) > 0 && a.search.err == nil {
				return view{feed: f, scroll: a.search.scroll}
			}
		} else if f.loaded && f.err == nil && len(f.cards) > 0 && (a.page != allPage || len(a.devices) > 0) {
			return view{feed: f, scroll: f.scroll}
		}
		return view{feed: f, emptyRevision: rev}
	}, func(v view) { a.timeline(p, v.feed) })
}

func (a *App) timeline(p theme.Palette, f *feedState) {
	s := &a.search
	cards, list, scroll, err := f.cards, &f.list, f.scroll, f.err
	if s.query != "" {
		cards, list, scroll, err = s.cards, &s.list, s.scroll, s.err
	} else if a.page == allPage && a.devices == nil {
		if a.devicesErr != nil {
			a.empty(p, "读取设备失败", a.devicesErr.Error(), func() {
				components.Button(p, "重试", false, false, a.refreshDevices)
			})
		}
		return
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
		if a.page == allPage && f.cards == nil {
			return
		}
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
	searching := s.query != ""
	items := ui.NewMemoFunc(func() []card {
		a.changed.Get()
		if searching {
			return s.cards
		}
		return f.cards
	}, components.SameSnapshot[card])
	hasMore := func() bool { a.changed.Get(); return f.more }
	more := func() {
		components.Button(p, "加载更早的内容", false, f.quiet.Get(), func() {
			f.count += pageSize
			f.list.HoldPlace()
			a.refreshFeed("")
		}).Disabled(func() bool { a.changed.Get(); return f.loading })
	}
	layout := ui.Column().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch))
	layout.Children(func() {
		moreRow := func() {
			ui.Row().Style(style.Padding(4), style.Justify(style.Center)).Children(func() { ui.Dynamic(more) })
		}
		if chat {
			ui.Show(hasMore, moreRow)
		}
		l := ui.List(items, func(item card) string { return item.MsgID }, func(item card, row ui.ListRow) {
			a.cardRow(p, f.quiet, item, chat, s.match)
		}).Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Padding(5, 0)).Label("内容列表")
		l.ScrollbarInsets(style.Pad(6, 4, 8, 0))
		l.TrackScroll(scroll)
		components.BindScrollQuiet(scroll, f.quiet)
		*list = l
		ui.OnCleanup(func() { *list = nil })
		if chat {
			lastID := ""
			ui.Effect(func() {
				a.changed.Get()
				if len(f.cards) == 0 {
					return
				}
				last := len(f.cards) - 1
				if f.target != "" {
					if i := slices.IndexFunc(f.cards, func(item card) bool { return item.MsgID == f.target }); i >= 0 {
						l.ScrollTo(i, style.Center)
					}
				} else if f.follow {
					if lastID != "" && lastID != f.cards[last].MsgID {
						l.ScrollTo(last, style.End, components.ChatFollow)
					} else {
						l.ScrollToEnd()
					}
				}
				lastID = f.cards[last].MsgID
				f.target, f.follow = "", false
			})
		}
		ui.Effect(func() {
			scroll.Y()
			scroll.MaxY()
			first, last := l.Visible()
			a.verifyViewport(items.Get(), first, last, f)
		})
		if a.page == allPage && !searching {
			ui.Show(hasMore, moreRow)
		}
	})
}

func (a *App) empty(p theme.Palette, title, caption string, action func()) {
	ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(12), style.Padding(14)).Children(func() {
		if a.symbol != nil && a.page == allPage && a.devices != nil && len(a.devices) == 0 && a.search.query == "" {
			ui.Image(a.symbol).Fit(ui.Contain).Style(style.Width(72), style.Height(72))
		}
		ui.Text(title).Style(style.FontSize(16), style.FontWeight(600))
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
		ui.Text(label).Style(style.FontSize(18), style.FontWeight(600), style.TextColor(p.BlueText))
	})
}
