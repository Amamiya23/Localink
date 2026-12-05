package desktop

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"time"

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

func (a *App) view(c *ui.Context) {
	p := theme.Resolve(setting[string](a.settings, "ui.theme"), c.Theme().Dark)
	c.SetTheme(p.Widgets())
	if a.page != settingsPage {
		a.feed().updateQuietHover(c)
	}
	root := ui.Row(c).Fill().Background(p.BGApp).AlignItems(ui.Stretch)
	a.modalBlur = components.ModalBackdrop(c, root, p, a.pair != nil || a.modal != nil || a.incoming != nil)
	if paths := root.DroppedFiles(); len(paths) > 0 {
		a.drop(paths)
	}
	over := root.FileDragOver()
	root.Children(func() {
		a.sidebar(c, p)
		ui.Column(c).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
			hasFilters := a.page == allPage && len(a.devices) > 0 && strings.TrimSpace(a.search.input) == ""
			a.header(c, p)
			a.observeSearch(c)
			if a.page == settingsPage {
				a.settingsView(c, p)
				return
			}
			f := a.feed()
			if hasFilters {
				ui.Row(c).Height(filterHeight).Padding(0, contentInset).AlignItems(ui.Center).Gap(6).Shrink(0).
					Draw(func(painter *ui.Painter, r ui.Rect) {
						painter.Fill(ui.Rect{X: r.X, Y: r.Y + r.H - 1, W: r.W, H: 1}, p.Divider, 0)
					}).Children(func() {
					a.filterControls(c, p, f)
				})
			}
			a.timeline(c.Key("feed-"+a.page), p, f)
			if a.page != allPage {
				a.composer(c.Key("composer-"+a.page), p)
			}
		})
		if over && !a.modalOpen() && !a.modalBlur {
			a.dropzone(c, p)
		}
	})
	if a.pair != nil {
		a.pairView(c.Key("pairing"), p)
	}
	if a.modal != nil {
		a.modal(c.Key("dialog"))
	}
	a.drawPreview(c.Key("preview"))
	if a.incoming != nil {
		a.incomingPairView(c.Key(a.incoming.request.RequestID), p)
	}
	a.toast.Draw(c, p)
}

func (a *App) modalOpen() bool {
	return a.pair != nil || a.modal != nil || a.incoming != nil || a.preview.Active()
}

func (a *App) sidebar(c *ui.Context, p theme.Palette) {
	ui.Column(c).Width(sidebarWidth).Shrink(0).Background(p.BGSidebar).AlignItems(ui.Stretch).DragWindow().
		Draw(func(painter *ui.Painter, r ui.Rect) {
			painter.Fill(ui.Rect{X: r.X + r.W - 1, Y: r.Y, W: 1, H: r.H}, p.Divider, 0)
		}).Children(func() {
		if runtime.GOOS == "darwin" {
			ui.Row(c).Height(38).Shrink(0).Children(func() {
				ui.Box(c).Width(76)
				ui.Box(c).FillHeight().Grow(1).DragWindow()
			})
		}
		ui.Row(c).Height(titlebarHeight).Padding(0, 16).Gap(7).AlignItems(ui.Center).Shrink(0).DragWindow().Children(func() {
			if a.symbol != nil {
				ui.Image(c, a.symbol).Size(22, 22).Fit(ui.Contain)
			}
			ui.Text(c, Name).FontSize(16).FontWeight(650)
		})
		ui.Column(c).Padding(0, 8, 10).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			a.navItem(c.Key("all"), p, "全部内容", a.page == allPage, func() { a.navigate(allPage, "") }, func() {
				navLabel(c, p, components.Inbox, "全部内容", a.page == allPage)
			})
			ui.Row(c).Height(26).Shrink(0).Margin(14, 0, 0).Padding(0, 8).AlignItems(ui.Center).DragWindow().Children(func() {
				ui.Text(c, "已配对设备").FontSize(12).FontWeight(600).TextColor(p.TextSecondary)
			})
			ui.Scroll(c).MaxHeight(320).MinHeight(0).Children(func() {
				ui.Column(c).FillWidth().AlignItems(ui.Stretch).Gap(2).Children(func() {
					for _, peer := range a.devices {
						a.navItem(c.Key(peer.DeviceID), p, peer.DisplayName, a.page == peer.DeviceID, func() {
							a.navigate(peer.DeviceID, "")
						}, func() {
							color, status := p.BorderStrong, "离线"
							if peer.online {
								color, status = p.GreenSolid, "在线"
							}
							ui.Box(c).Size(6, 6).Shrink(0).Radius(3).Background(color).Label(status)
							fg, weight := p.TextSecondary, 400
							if peer.online || a.page == peer.DeviceID {
								fg = p.TextPrimary
							}
							if a.page == peer.DeviceID {
								weight = 600
							}
							components.Icon(c, components.DeviceIcon(peer.DeviceType), 16, fg)
							ui.Text(c, peer.DisplayName).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").
								FontSize(14).FontWeight(weight).TextColor(fg)
							if peer.unread > 0 {
								label := fmt.Sprint(peer.unread)
								if peer.unread > 99 {
									label = "99+"
								}
								ui.Row(c).Height(18).MinWidth(18).Shrink(0).Padding(0, 5).Radius(9).
									AlignItems(ui.Center).Justify(ui.Center).Background(p.BGHover).
									Label(fmt.Sprintf("%d 条未读", peer.unread)).Children(func() {
									theme.Technical(ui.Text(c, label)).FontSize(10).FontWeight(600).TextColor(p.TextSecondary)
								})
							}
						})
					}
				})
			})
			ui.Box(c).Grow(1).DragWindow()
			ui.Box(c).Height(1).Shrink(0).Background(p.Divider).Margin(0, 0, 7).DragWindow()
			a.navItem(c.Key("add"), p, "添加设备", a.pair != nil, a.openPair, func() {
				navLabel(c, p, components.Plus, "添加设备", a.pair != nil)
			})
			a.navItem(c.Key(settingsPage), p, "设置", a.page == settingsPage, func() { a.navigate(settingsPage, "") }, func() {
				navLabel(c, p, components.Settings, "设置", a.page == settingsPage)
			})
		})
	})
}

func navLabel(c *ui.Context, p theme.Palette, icon *ui.SVG, label string, selected bool) {
	color, weight := p.TextSecondary, 500
	if selected {
		color, weight = p.TextPrimary, 600
	}
	components.Icon(c, icon, 16, color)
	ui.Text(c, label).FontSize(14).FontWeight(weight).TextColor(color)
}

func (a *App) navItem(c *ui.Context, p theme.Palette, label string, selected bool, click, body func()) {
	b := ui.ButtonBase(c).Height(35).Shrink(0).Padding(0, 9).Gap(8).Radius(8).
		Label(label).Selected(selected).AlignItems(ui.Center).Justify(ui.Start).OnClick(click).FocusRingColor(p.BlueFocus)
	quiet := a.page != settingsPage && a.feed().quiet
	bg, hover, pressed := ui.Transparent, p.BGHover, p.BGActive
	if selected {
		bg, hover, pressed = p.AccentSoft, p.BGActive, p.BorderSubtle
	}
	components.ControlFeedback(b, bg, hover, pressed, quiet, .97).Children(body)
}

func (a *App) header(c *ui.Context, p theme.Palette) {
	bar := c.TitleBar()
	left := float32(contentInset)
	if runtime.GOOS != "darwin" {
		left += bar.Left
	}
	bg := p.BGApp
	if a.page == settingsPage {
		bg = p.BGSidebar
	}
	ui.Row(c).Height(titlebarHeight).Shrink(0).Padding(0, bar.Right+6, 0, left).Gap(6).
		Background(bg).AlignItems(ui.Center).DragWindow().Children(func() {
		ui.Row(c).FillHeight().MinWidth(0).Grow(1).Gap(8).AlignItems(ui.Center).DragWindow().Children(func() {
			switch a.page {
			case allPage:
				ui.Text(c, "全部内容").FontSize(16).FontWeight(600)
			case settingsPage:
				ui.Text(c, "设置").FontSize(16).FontWeight(600)
			default:
				d := a.device(a.page)
				if d.online {
					ui.Box(c).Size(7, 7).Radius(4).Shrink(0).Background(p.GreenSolid).Label("在线")
				}
				ui.Text(c, d.DisplayName).SingleLine().Ellipsis("…").MinWidth(0).MaxWidth(168).FontSize(16).FontWeight(600)
				theme.Technical(ui.Text(c, endpoint(d))).MinWidth(0).FontSize(theme.MetadataSize).SingleLine().Ellipsis("…").TextColor(p.TextSecondary)
			}
		})
		if a.page != settingsPage {
			a.searchControl(c.Key("search"), p)
		}
		if a.page != allPage && a.page != settingsPage {
			a.deviceMenu(c, p, a.device(a.page))
		}
		if a.page != settingsPage && bar.Right > 0 {
			ui.Box(c).Size(1, 14).Shrink(0).Background(p.Divider).DragWindow()
		}
	})
}

func (a *App) searchControl(c *ui.Context, p theme.Palette) {
	label := "搜索全部内容"
	if a.page != allPage {
		label = "搜索此会话"
	}
	width := float32(32)
	if a.search.open {
		width = 184
	}
	search := ui.Row(c).Height(34).Shrink(0).Clip().AlignItems(ui.Center).Justify(ui.End)
	search.Width(search.Animate("width", width, 160*time.Millisecond)).Children(func() {
		if !a.search.open {
			components.IconButton(c.Key("open"), p, components.Search, 32, label, false, false, func() { a.search.open = true })
			return
		}
		close := func() { a.search.open, a.search.input = false, "" }
		ui.Row(c.Key("field")).FillWidth().Height(34).Gap(2).Padding(0, 2, 0, 9).Radius(8).
			Border(1, p.Divider).Background(p.BGSidebar).AlignItems(ui.Center).Children(func() {
			components.Icon(c, components.Search, 14, p.TextSecondary)
			ui.TextInput(c.Key(a.page), &a.search.input).Grow(1).MinWidth(0).Height(32).Padding(0, 3).Label(label).
				Placeholder(label).FontSize(theme.ControlSize).Lang("zh-CN").Background(ui.Transparent).Border(0, ui.Transparent).
				FocusRingColor(p.BlueFocus).AutoFocus().OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEscape && k.Mods == 0 {
					k.SetText("")
					close()
					return true
				}
				return false
			})
			components.IconButton(c, p, components.Close, 28, "关闭搜索", false, false, close)
		})
	})
}

func (a *App) filterControls(c *ui.Context, p theme.Palette, f *feedState) {
	for i, label := range filters {
		kind := contentFilter(i)
		components.FilterChip(c.Key(kind), p, label, kind == f.filter, f.quiet, func() { a.filter(kind, f.source) })
	}
	ui.Spacer(c)
	label := "来源设备"
	if f.source != "" {
		label = a.device(f.source).DisplayName
	}
	items := []components.Action{{Label: "全部设备", Run: func() { a.filter(f.filter, "") }}}
	for _, d := range a.devices {
		items = append(items, components.Action{Label: d.DisplayName, Run: func() { a.filter(f.filter, d.DeviceID) }})
	}
	components.Select(c, p, label, "来源设备", 112, f.quiet, items)
}

func (f *feedState) updateQuietHover(c *ui.Context) {
	if math.Abs(float64(f.scroll.Y-f.lastY)) > .5 {
		f.lastY, f.quietUntil = f.scroll.Y, c.Now().Add(160*time.Millisecond)
	}
	f.quiet = c.Now().Before(f.quietUntil)
	if f.quiet {
		c.After(f.quietUntil.Sub(c.Now()))
	}
}

func (a *App) timeline(c *ui.Context, p theme.Palette, f *feedState) {
	s := &a.search
	cards, list, err := f.cards, &f.list, f.err
	if s.query != "" {
		cards, list, err = s.cards, &s.list, s.err
	}
	switch {
	case err != nil:
		a.empty(c, p, "读取内容失败", err.Error(), func() {
			components.Button(c, p, "重试", false, false, func() { a.refreshFeed("") })
		})
		return
	case s.query != "" && s.busy && len(cards) == 0:
		a.empty(c, p, "正在搜索…", "", nil)
		return
	case s.query != "" && len(cards) == 0:
		a.empty(c, p, "没有匹配的内容", "", nil)
		return
	case s.query == "" && a.page == allPage && len(a.devices) == 0:
		a.empty(c, p, "在另一台设备上打开 Localink 扫码配对", "", func() {
			components.Button(c, p, "添加第一台设备", true, false, a.openPair)
		})
		return
	case s.query == "" && !f.loaded:
		a.empty(c, p, "正在加载…", "", nil)
		return
	case len(cards) == 0 && a.page != allPage:
		a.empty(c, p, fmt.Sprintf("已与 %s 建立加密局域网连接", a.device(a.page).DisplayName), "拖入文件或直接输入发送", nil)
		return
	case len(cards) == 0:
		a.empty(c, p, "暂无内容", "", nil)
		return
	}
	chat := a.page != allPage && s.query == ""
	more := func() {
		components.Button(c, p, "加载更早的内容", false, f.quiet, func() {
			f.count += pageSize
			f.list.HoldPlace()
			a.refreshFeed("")
		}).Disabled(f.loading)
	}
	layout := ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch)
	layout.Children(func() {
		if chat && f.more {
			ui.Row(c).Padding(4).Justify(ui.Center).Children(more)
		}
		ui.List(c.Key(s.query != ""), list, len(cards)).Grow(1).MinHeight(0).FillWidth().Padding(5, 0).
			TrackScroll(&f.scroll).Label("内容列表").ItemKey(func(i int) any { return cards[i].MsgID }).
			Rows(func(row ui.ListRow) { a.drawCard(row.Context, p, f.quiet, cards[row.Index], chat, s.match) })
		if a.page == allPage && s.query == "" && f.more {
			ui.Row(c).Padding(4).Justify(ui.Center).Children(more)
		}
	})
	first, last := list.Visible()
	a.verifyViewport(cards, first, last, f)
}

func (a *App) empty(c *ui.Context, p theme.Palette, title, caption string, action func()) {
	ui.Column(c).Grow(1).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Gap(12).Padding(14).Children(func() {
		if a.symbol != nil && a.page == allPage && len(a.devices) == 0 && a.search.query == "" {
			ui.Image(c, a.symbol).Size(72, 72).Fit(ui.Contain)
		}
		ui.Text(c, title).FontSize(17).FontWeight(650)
		if caption != "" {
			ui.Text(c, caption).TextColor(p.TextSecondary)
		}
		if action != nil {
			action()
		}
	})
}

func (a *App) dropzone(c *ui.Context, p theme.Palette) {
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
	ui.Column(c).Absolute().Top(50).Bottom(8).Left(8).Right(8).Radius(12).
		BorderStyle(ui.BorderDashed).Border(2, p.BlueFocus).Background(bg).
		AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(19).Bold().TextColor(p.BlueText)
	})
}
