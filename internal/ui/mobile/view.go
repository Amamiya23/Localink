package mobile

import (
	"fmt"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/storage"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

func (a *App) palette(c *ui.Context) theme.Palette {
	return theme.Resolve(setting[string](a, "ui.theme"), c.Theme().Dark)
}

func (a *App) view(c *ui.Context) {
	if a.page == chatScreen && !a.searchOpen && !a.quick && !a.picker && a.modal == nil && a.pairPending == nil && !a.preview.Active() {
		if c.Shortcut(0, ui.KeyBack) {
			a.navigate(a.returnTab)
		}
	}
	p := a.palette(c)
	widgets := *p.Widgets()
	widgets.Background = p.BGSidebar
	c.SetTheme(&widgets)
	// MyGo insets the content root and paints its theme behind the system bars.
	_, _, bottom, _ := c.SafeArea()
	if a.window != nil {
		style := mygo.BarStyleDark
		if widgets.Dark || a.preview.Active() || a.previewBars {
			style = mygo.BarStyleLight
		}
		if style != a.barStyle {
			a.barStyle = style
			mygo.SystemBars.SetStyle(style)
		}
	}
	root := ui.Column(c).Fill().AlignItems(ui.Stretch).Padding(6, 16, 8)
	a.modalBlur = components.ModalBackdrop(c, root, p, a.quick || a.picker || a.modal != nil || a.pairPending != nil || a.preview.Active())
	a.previewBars = (a.preview.Active() || a.previewBars) && a.modalBlur
	root.Children(func() {
		cc := c.Key(a.page)
		switch a.page {
		case devicesScreen:
			a.header(cc, p, "设备", "", nil, func() {
				a.searchButton(cc, p, "搜索全部内容")
				components.IconButton(cc, p, components.Plus, 36, "添加设备", true, false, a.openAdd).Radius(18)
			})
			a.searchField(cc, p)
			if a.query != "" {
				a.timeline(cc, p)
			} else {
				a.devices(cc, p)
			}
		case allScreen:
			a.header(cc, p, "全部内容", "", nil, func() { a.searchButton(cc, p, "搜索全部内容") })
			a.searchField(cc, p)
			if a.query == "" {
				a.filterBar(cc, p)
			}
			a.timeline(cc, p)
		case settingsScreen:
			a.header(cc, p, "设置", "", nil, nil)
			a.settingsView(cc, p)
		case chatScreen:
			a.chat(cc, p)
		case addScreen:
			a.addDevice(cc, p)
		case qrScreen:
			a.myQR(cc, p)
		}
		if a.page <= settingsScreen {
			a.dock(c.Key("dock"), p)
		}
	})
	if a.quick || a.picker {
		a.drawSheet(c.Key("send-sheet"), p, bottom)
	}
	if a.modal != nil {
		a.modal(c.Key("dialog"))
	}
	if a.preview.Active() {
		a.drawPreview(c.Key("preview"))
	} else {
		a.fullKey, a.fullPhoto, a.photos = photoKey{}, components.PhotoFrame{}, nil
	}
	if a.pairPending != nil {
		a.incomingPair(c.Key(a.pairPending.RequestID), p)
	}
	a.toast.Draw(c, p)
}

func (a *App) header(c *ui.Context, p theme.Palette, title, subtitle string, back func(), actions func()) {
	ui.Row(c.Key("header")).Height(54).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
		if back != nil {
			components.IconButton(c, p, components.Back, 40, "返回", false, false, back).Radius(20)
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			size := float32(30)
			if back != nil {
				size = 19
			}
			ui.Text(c, title).SingleLine().Ellipsis("…").FontSize(size).Bold().TextColor(p.TextPrimary)
			if subtitle != "" {
				theme.Technical(ui.Text(c, subtitle)).SingleLine().Ellipsis("…").FontSize(11).TextColor(p.TextSecondary)
			}
		})
		if actions != nil {
			actions()
		}
	})
}

func (a *App) searchButton(c *ui.Context, p theme.Palette, label string) {
	components.IconButton(c, p, components.Search, 36, label, true, false, func() { a.searchOpen = true }).Radius(18)
}

func (a *App) searchField(c *ui.Context, p theme.Palette) {
	if !a.searchOpen {
		return
	}
	closeSearch := func() {
		a.clearSearch()
		a.feedSeq++
		a.feed, a.feedErr = nil, nil
		a.refreshFeed()
	}
	ui.Row(c.Key("search")).Height(44).Shrink(0).Padding(0, 7, 0, 12).Gap(8).Radius(22).AlignItems(ui.Center).
		Border(1, p.BorderSubtle).Background(p.BGSurface).Children(func() {
		components.Icon(c, components.Search, 16, p.TextSecondary)
		ui.TextInput(c, &a.query).Grow(1).MinWidth(0).Height(40).Padding(0).Border(0, ui.Transparent).
			Background(ui.Transparent).Label("搜索内容").Placeholder("搜索内容").Lang("zh-CN").AutoFocus().
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyEscape {
					return false
				}
				closeSearch()
				return true
			})
		components.IconButton(c, p, components.Close, 32, "关闭搜索", false, false, closeSearch)
	})
	a.search(c)
}

func (a *App) dock(c *ui.Context, p theme.Palette) {
	ui.Row(c).Height(66).Shrink(0).Padding(8, 0, 0).Gap(10).AlignItems(ui.Center).Label("底部分体 Dock").Children(func() {
		ui.Row(c).Height(58).Grow(1).Padding(5).Gap(3).AlignItems(ui.Stretch).Radius(29).
			Border(1, p.BorderSubtle).Background(p.DockBG).Shadow(0, 3, 12, 0, p.Shadow).Children(func() {
			tabs := []struct {
				title string
				icon  *ui.SVG
			}{{"设备", components.Monitor}, {"全部", components.Inbox}, {"设置", components.Settings}}
			for index, tab := range tabs {
				page := screen(index)
				bg, fg := ui.Transparent, p.TextSecondary
				if page == a.page {
					bg, fg = p.AccentSoft, p.TextPrimary
				}
				button := ui.ButtonBase(c.Key(tab.title)).Grow(1).MinWidth(0).Radius(24).Label(tab.title).
					FocusRingColor(p.BlueFocus).AlignItems(ui.Center).Justify(ui.Center).OnClick(func() { a.navigate(page) })
				components.ControlFeedback(button, bg, p.BGHover, p.BGActive, false, .97).Children(func() {
					ui.Column(c).AlignItems(ui.Center).Gap(2).Children(func() {
						components.Icon(c, tab.icon, 19, fg)
						ui.Text(c, tab.title).FontSize(11).FontWeight(600).TextColor(fg)
					})
				})
			}
		})
		button := ui.ButtonBase(c).Size(58, 58).Shrink(0).Radius(29).Label("快速发送").
			FocusRingColor(p.BlueFocus).AlignItems(ui.Center).Justify(ui.Center).Shadow(0, 3, 12, 0, p.Shadow).OnClick(a.openQuick)
		components.ControlFeedback(button, p.Accent, p.AccentHover, p.AccentHover, false, .96).Children(func() {
			components.Icon(c, components.Plus, 24, p.AccentFG)
		})
	})
}

func (a *App) devices(c *ui.Context, p theme.Palette) {
	if len(a.conversations) == 0 {
		a.empty(c, p, "在另一台设备上打开 Localink 扫码配对", true, func() {
			components.Button(c, p, "添加第一台设备", true, false, a.openAdd).Radius(20).Height(42)
		})
		return
	}
	ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Gap(1).Radius(18).Clip().AlignItems(ui.Stretch).Background(p.Divider).Children(func() {
			for _, row := range a.conversations {
				a.conversationRow(c.Key(row.ConvID), p, row)
			}
		})
	})
}

func (a *App) conversationRow(c *ui.Context, p theme.Palette, row storage.ConversationSummary) {
	peer := row.PeerDeviceID
	button := ui.ButtonBase(c).FillWidth().MinHeight(72).Padding(12, 14).Gap(12).AlignItems(ui.Center).
		Label(row.PeerDisplayName).FocusRingColor(p.BlueFocus).OnClick(func() { a.openChat(peer, "") })
	components.ControlFeedback(button, p.BGSurface, p.BGHover, p.BGActive, false, 1).Children(func() {
		ui.Row(c).Size(44, 44).Shrink(0).Radius(14).Background(p.BGHover).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			components.Icon(c, components.DeviceIcon(row.PeerDeviceType), 20, p.TextPrimary)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).AlignItems(ui.Stretch).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				statusDot(c, p, a.online[peer])
				ui.Text(c, row.PeerDisplayName).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").FontSize(15).Bold()
				if m := row.LastMessage; m != nil {
					theme.Technical(ui.Text(c, clockLabel(m.CreatedAt))).FontSize(11).TextColor(p.TextSecondary)
				}
			})
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				preview := a.previews[peer]
				if m := row.LastMessage; m != nil && preview == "" {
					preview = m.TextContent
				}
				ui.Text(c, preview).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").FontSize(13).TextColor(p.TextSecondary)
				if row.UnreadCount > 0 {
					ui.Text(c, fmt.Sprint(row.UnreadCount)).MinWidth(20).Height(20).Padding(0, 5).Radius(10).
						Background(p.Accent).TextColor(p.AccentFG).FontSize(11)
				}
			})
		})
	})
}

func statusDot(c *ui.Context, p theme.Palette, online bool) {
	color := p.TextMuted
	if online {
		color = p.GreenSolid
	}
	ui.Box(c).Size(7, 7).Shrink(0).Background(color).Radius(4)
}

func (a *App) empty(c *ui.Context, p theme.Palette, text string, brand bool, body func()) {
	ui.Column(c).Grow(1).MinHeight(0).Padding(16).Gap(14).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		if brand && a.symbol != nil {
			ui.Image(c, a.symbol).Size(64, 64).Fit(ui.Contain)
		}
		ui.Text(c, text).FontSize(14).TextColor(p.TextSecondary)
		if body != nil {
			body()
		}
	})
}

func (a *App) filterBar(c *ui.Context, p theme.Palette) {
	ui.ScrollHorizontal(c.Key("filters")).FillWidth().Height(48).Shrink(0).Scrollbars(false).Children(func() {
		ui.Row(c).Height(44).Gap(7).AlignItems(ui.Center).Children(func() {
			for i, name := range []string{"全部", "文本", "链接", "图片", "文件"} {
				components.FilterChip(c.Key(name), p, name, a.filter == i, false, func() {
					a.filter = i
					a.list = ui.ListState{}
					a.refreshFeed()
				}).Shrink(0)
			}
			choices := []components.Action{{Label: "所有设备", Run: func() { a.filterSource("") }}}
			for _, row := range a.conversations {
				choices = append(choices, components.Action{Label: row.PeerDisplayName, Run: func() { a.filterSource(row.PeerDeviceID) }})
			}
			label := "来源设备"
			if a.source != "" {
				label = a.peerName(a.source)
			}
			components.Select(c, p, label, "来源设备", 100, false, choices).Shrink(0)
		})
	})
}

func (a *App) filterSource(source string) {
	a.source, a.list = source, ui.ListState{}
	a.refreshFeed()
}
