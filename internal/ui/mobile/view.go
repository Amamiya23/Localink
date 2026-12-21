package mobile

import (
	"fmt"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/storage"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

func (a *App) palette() theme.Palette {
	c := ui.Current()
	p := theme.Resolve(setting[string](a, "ui.theme"), c.Theme().Dark)
	p.Touch = true
	return p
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
	safe := c.SafeArea()
	// Fill the window so scrolling content reaches the system bars; the
	// status scrim paints across the top inset, and the flow keeps clear of
	// the side and bottom insets.
	root := ui.Column().Style(
		s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0),
		s.Align(s.Stretch), s.Background(p.Canvas()),
		s.Dynamic(func() s.Attr {
			in := safe.Get()
			return s.Padding(0, mobileSidePadding+in.Right, mobileBottomGap+in.Bottom, mobileSidePadding+in.Left)
		}),
	)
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
				searching := func() bool { a.revision.Get(); return a.query != "" }
				band := func() float32 { a.revision.Get(); return headerBand(a.searchOpen) }
				ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
					tabBody(func() {
						ui.DynamicOn(searching, func(searching bool) {
							if searching {
								a.timeline(p, band)
							} else {
								ui.DynamicOn(func() uint64 { a.revision.Get(); return a.devicesLoaded }, func(uint64) { a.devices(p, band) })
							}
						})
					})
					ui.DynamicOn(searching, func(searching bool) {
						scroll := a.pageScroll
						if searching {
							scroll = a.scroll
						}
						a.mobileStatusScrim(p, scroll, band)
					})
					topLayer(func() {
						a.header(p, "设备", "", nil, func() {
							a.searchButton(p, "搜索全部内容")
							components.IconButton(p, components.Plus, 36, "添加设备", true, false, a.openAdd).Style(s.Radius(18))
						})
						a.searchField(p)
					})
				})
			case allScreen:
				band := func() float32 {
					a.revision.Get()
					return listBand(a.searchOpen, a.query == "")
				}
				ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
					tabBody(func() { a.timeline(p, band) })
					a.mobileStatusScrim(p, a.scroll, band)
					topLayer(func() {
						a.header(p, "全部内容", "", nil, func() {
							a.searchButton(p, "搜索全部内容")
						})
						a.searchField(p)
						ui.Show(func() bool { a.revision.Get(); return a.query == "" }, func() { a.filterBar(p) })
					})
				})
			case settingsScreen:
				ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
					components.SettingsPage(func() { a.settingsView(p) })
					a.mobileStatusScrim(p, a.pageScroll, func() float32 { return mobileHeaderHeight })
					topLayer(func() { a.header(p, "设置", "", nil, nil) })
				})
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

func (a *App) header(p theme.Palette, title, subtitle string, back func(), actions func()) ui.Element {
	row := ui.Row().Key("header").PassThrough(true).Style(s.Height(mobileHeaderHeight), s.NoShrink(true), s.Gap(8), s.Align(s.Center))
	row.Children(func() {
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
	return row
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

var dockTabs = [...]struct {
	title string
	icon  *ui.SVG
}{{"设备", components.Monitor}, {"全部", components.Inbox}, {"设置", components.Settings}}

func (a *App) dock(p theme.Palette) {
	safe := ui.Current().SafeArea()
	shadow := s.Shadow(s.BoxShadow{Y: 3, Blur: 12, Color: p.Shadow})
	ui.Row().Style(
		s.Position(s.Absolute), s.Height(dockHeight), s.Gap(10), s.Align(s.Center),
		s.Left(func() float32 { return mobileSidePadding + safe.Get().Left }),
		s.Right(func() float32 { return mobileSidePadding + safe.Get().Right }),
		s.Bottom(func() float32 { return mobileBottomGap + safe.Get().Bottom }),
	).Label("底部分体 Dock").Children(func() {
		ui.DynamicOn(func() string { a.revision.Get(); return a.dockMaterial() }, func(material string) {
			a.dockNav(p, material != dockMaterialFrosted, shadow)
		})
		button := ui.ButtonBase().Style(s.Width(dockHeight), s.Height(dockHeight), s.NoShrink(true), s.Radius(29), s.Align(s.Center), s.Justify(s.Center), shadow).Label("快速发送").
			FocusRingColor(p.BlueFocus).OnClick(a.openQuick)
		components.ControlFeedback(button, p.Accent, p.AccentHover, p.AccentHover, false, .9).Children(func() {
			components.Icon(components.Plus, 24, p.AccentFG).Style(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut}, Pose: true}), s.When(func() bool { a.revision.Get(); return a.quick }, s.Rotate(45), s.Scale(.85)))
		})
	})
}

func (a *App) dockNav(p theme.Palette, liquid bool, shadow s.Attr) {
	c := ui.Current()
	index := ui.NewMemo(func() int { a.revision.Get(); return int(a.page) })
	pressed := ui.NewSignal(-1)
	emphasized := ui.NewMemo(func() int {
		if liquid {
			if i := pressed.Get(); i >= 0 {
				return i
			}
		}
		return index.Get()
	})
	lensMotion := ui.Animation{Spring: ui.SpringOptions{Duration: 300 * time.Millisecond, Bounce: .08}}
	if liquid {
		lensMotion = mobileDockLensMotion
	}
	slide := ui.AnimateTo(func() float32 { return float32(emphasized.Get()) }, lensMotion)
	var press *ui.Animated
	var iconPress []*ui.Animated
	var light *ui.Signal[ui.Point]
	if liquid {
		press = ui.NewAnimated(0, mobileDockPressMotion)
		ui.Watch(func() bool { return pressed.Get() >= 0 }, func(down, _ bool) {
			press.Set(b2f(down))
		})
		light = ui.NewSignal(ui.Point{X: .5, Y: .35})
		iconPress = make([]*ui.Animated, len(dockTabs))
		for i := range iconPress {
			iconPress[i] = ui.NewAnimated(0, mobileDockPressMotion)
		}
	}
	body := func() {
		track := ui.Row().Role(ui.RoleTabList).Label("底部导航").FocusGroup(ui.Horizontal).Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch))
		cellWidth := func() float32 {
			w := track.Size().Get().Width
			if w <= 0 {
				w = max(float32(0), c.Size().Get().Width-142)
			}
			return max(float32(44), w/float32(len(dockTabs)))
		}
		buttons := make([]ui.Element, len(dockTabs))
		choose := func(i int, focus bool) {
			if !focus {
				mygo.Haptics.Selection()
			}
			if focus && i < len(buttons) {
				buttons[i].Focus()
			}
			page := screen(i)
			if a.page != page {
				a.navigate(page)
			}
		}
		lensPose := func() s.Transform {
			cell := cellWidth()
			x := slide.Get() * cell
			if !liquid {
				return s.Transform{X: x}
			}
			k := press.Get()
			height := max(track.Size().Get().Height, 1)
			travel := clamp1(slide.Velocity() * cell / mobileDockTravelSpeed)
			stretch := abs32(travel) * mobileDockTravelStretch
			return s.Transform{
				X:      x,
				ScaleX: 1 + 2*mobileDockPressGrowX/cell*k + stretch,
				ScaleY: 1 + 2*mobileDockPressGrowY/height*k - stretch*.32,
			}
		}
		var glassLevel *ui.Animated
		if liquid {
			glassLevel = ui.AnimateTo(func() float32 {
				if c.Preferences().ReduceTransparency {
					return 0
				}
				distance := abs32(slide.Get() - float32(emphasized.Get()))
				moving := clamp01(distance / .16)
				return max(clamp01(press.Get()), moving)
			}, mobileDockGlassMotion)
		}
		restOpacity := func() float32 {
			if glassLevel == nil {
				return 1
			}
			return 1 - clamp01(glassLevel.Get())
		}
		track.Children(func() {
			rest := ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Width(cellWidth), s.Radius(24), s.BorderWidth(0), ui.LivePose(lensPose), ui.LiveOpacity(restOpacity))
			if liquid {
				rest.Material(glass.Glass{Tint: mobileDockRestTint(p)})
			} else {
				rest.Style(s.Background(p.AccentSoft))
			}
			for i, tab := range dockTabs {
				selected := func() bool { return index.Get() == i }
				focused := func() bool { return emphasized.Get() == i }
				buttonStyle := []s.Attr{
					s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill), s.Radius(24), s.Align(s.Center), s.Justify(s.Center), s.Background(s.Transparent),
					s.TextColor(func() s.Color {
						if focused() {
							return p.TextPrimary
						}
						return p.TextSecondary
					}),
				}
				if !liquid {
					buttonStyle = append(buttonStyle, ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 110 * time.Millisecond}, Pose: true}), s.Pressed(s.Scale(.92)))
				}
				button := ui.ButtonBase().Key(tab.title).Role(ui.RoleTab).Checked(selected).Label(tab.title).FocusRingColor(p.BlueFocus).Style(buttonStyle...)
				if liquid {
					button.OnPointer(func(ev ui.PointerEvent) {
						switch ev.Kind {
						case ui.PointerPress:
							for j := range iconPress {
								if j != i {
									iconPress[j].Set(0)
								}
							}
							pressed.Set(i)
							iconPress[i].Set(1)
							light.Set(dockPressPoint(ev, i, cellWidth(), track.Size().Get().Height))
						case ui.PointerRelease, ui.PointerCancel:
							if pressed.Peek() == i {
								pressed.Set(-1)
								iconPress[i].Set(0)
							}
						}
					})
				}
				button.OnClick(func() { choose(i, false) }).Children(func() {
					ui.Column().Style(s.Align(s.Center), s.Gap(2)).Children(func() {
						icon := components.Icon(tab.icon, 19, p.TextSecondary).Style(s.TextColor(func() s.Color {
							if focused() {
								return p.TextPrimary
							}
							return p.TextSecondary
						}), s.When(selected, s.Scale(1.08), s.Y(-1)))
						if liquid {
							icon.Style(ui.LivePose(func() s.Transform {
								return s.Transform{Scale: 1 + mobileDockIconPress*iconPress[i].Get()}
							}))
						} else {
							icon.Style(ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 180 * time.Millisecond}, Colors: true, Pose: true}))
						}
						text := ui.Text(tab.title).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(func() s.Color {
							if focused() {
								return p.TextPrimary
							}
							return p.TextSecondary
						}))
						if !liquid {
							text.Style(components.ControlColors)
						}
					})
				})
				buttons[i] = button
			}
			if liquid {
				lens := ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Width(cellWidth), s.Radius(24), ui.LivePose(lensPose), ui.LiveOpacity(func() float32 { return clamp01(glassLevel.Get()) }))
				lens.MaterialFunc(func() ui.Material {
					at := slide.Get()
					cell := cellWidth()
					height := max(track.Size().Get().Height, 1)
					travel := clamp1(slide.Velocity() * cell / mobileDockTravelSpeed)
					pressLevel := press.Get()
					return mobileLiquidLensMaterial{
						press:  pressLevel,
						travel: travel,
						light:  dockLensLight(light.Get(), at, pressLevel, travel, cell, height),
						dark:   c.Theme().Dark,
					}
				})
			}
		})
		track.OnKey(func(k ui.KeyEvent) bool {
			if k.Mods != 0 {
				return false
			}
			at := index.Peek()
			switch k.Key {
			case ui.KeyRight, ui.KeyDown:
				at = (at + 1) % len(dockTabs)
			case ui.KeyLeft, ui.KeyUp:
				at = (at - 1 + len(dockTabs)) % len(dockTabs)
			case ui.KeyHome:
				at = 0
			case ui.KeyEnd:
				at = len(dockTabs) - 1
			default:
				return false
			}
			choose(at, true)
			return true
		})
	}
	base := []s.Attr{s.Height(dockHeight), s.Grow(1), s.MinWidth(0), s.Padding(5), s.Align(s.Stretch), s.Radius(dockHeight / 2)}
	if liquid {
		base = append(base, s.BorderWidth(1), s.BorderColor(mobileDockBorder(p)))
		ui.Row().Style(base...).Material(glass.Glass{}).Children(body)
		return
	}
	base = append(base, shadow)
	ui.Row().Style(base...).Material(glass.Blur{Radius: 18}).Children(func() {
		tint := p.DockBG
		tint.A = 172
		ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Radius(dockHeight/2), s.Background(tint), s.BorderWidth(1), s.BorderColor(p.BorderSubtle))
		body()
	})
}

func (a *App) devices(p theme.Palette, band func() float32) {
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
			components.Button(p, "添加第一台设备", true, false, a.openAdd)
		})
		return
	}
	safe := ui.Current().SafeArea()
	ui.ScrollView().Scrollbars(false).TrackScroll(a.pageScroll).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Box().Style(s.Height(func() float32 { return contentTopInset(safe.Get().Top, band()) }), s.NoShrink(true))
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
