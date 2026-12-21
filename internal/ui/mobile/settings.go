package mobile

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/engine"
	"localink/internal/ui/components"
	"localink/internal/ui/desktop"
	"localink/internal/ui/theme"
)

func (a *App) refreshSettings() {
	if a.engine == nil {
		return
	}
	a.settingsSeq++
	revision := a.settingsSeq
	loadStats := a.page == settingsScreen
	a.work("读取设置", func() error {
		settings, err := a.engine.Settings()
		if err != nil {
			return err
		}
		var stats engine.StorageStats
		if loadStats {
			stats, err = a.engine.StorageStats()
		}
		a.post(func() {
			if revision == a.settingsSeq {
				a.settings = settings
				a.settingsLoaded = revision
				a.checkAndroidUpdate(false)
				if loadStats && err == nil {
					a.stats = stats
				}
			}
		})
		return err
	})
}

func (a *App) set(key string, val any) {
	if a.engine != nil {
		a.work("保存设置", func() error {
			err := a.engine.SetSetting(a.ctx, key, val)
			a.post(a.refreshSettings)
			return err
		})
	}
}

func (a *App) settingsView(p theme.Palette) {
	safe := ui.Current().SafeArea()
	ui.ScrollView().Key("settings-scroll").Scrollbars(false).TrackScroll(a.pageScroll).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(
			s.Width(s.Fill), s.Gap(16), s.Align(s.Stretch),
			s.Dynamic(func() s.Attr {
				return s.Padding(contentTopInset(safe.Get().Top, mobileHeaderHeight)+4, 0, dockClearance, 0)
			}),
		).Children(func() {
			settingsGroup(p, "常规", func() {
				name := func() string { a.revision.Get(); return setting[string](a, "device.display_name") }
				actionRow(p, "本机名称", "编辑本机名称", name, func() {
					a.editName("本机名称", name(), func(value string) error {
						if err := a.engine.SetSetting(a.ctx, "device.display_name", value); err != nil {
							return err
						}
						a.post(a.refreshSettings)
						return nil
					})
				})
				divider(p)
				modes := []string{theme.System, theme.Light, theme.Dark}
				labels := []string{"跟随系统", "浅色", "深色"}
				choices := make([]components.Action, 0, len(modes))
				for i, value := range modes {
					choices = append(choices, components.Action{Label: labels[i], Run: func() { a.set("ui.theme", value) }})
				}
				selected := func() string {
					a.revision.Get()
					current := setting[string](a, "ui.theme")
					for i, value := range modes {
						if current == value {
							return labels[i]
						}
					}
					return labels[0]
				}
				choiceRow(p, "外观", "外观", selected, choices)
				divider(p)
				materials := make([]components.Action, 0, len(dockMaterialOptions))
				for _, option := range dockMaterialOptions {
					option := option
					materials = append(materials, components.Action{Label: option.label, Run: func() { a.set(dockMaterialKey, option.id) }})
				}
				materialLabel := func() string {
					a.revision.Get()
					current := a.dockMaterial()
					for _, option := range dockMaterialOptions {
						if option.id == current {
							return option.label
						}
					}
					return dockMaterialOptions[0].label
				}
				choiceRow(p, "底部玻璃", "更改底部玻璃", materialLabel, materials)
			})
			settingsGroup(p, "传输与存储", func() {
				a.toggle(p, "mobile.media_save_to_album", "自动保存到相册")
				divider(p)
				threshold := func() string {
					a.revision.Get()
					return thresholdLabel(setting[int64](a, "mobile.lazy_pull_threshold_mb"))
				}
				choices := make([]components.Action, 0, 5)
				for _, value := range []int64{10, 20, 50, 100, 0} {
					choices = append(choices, components.Action{Label: thresholdLabel(value), Run: func() {
						a.set("mobile.lazy_pull_threshold_mb", value)
					}})
				}
				choiceRow(p, "自动下载", "更改自动下载", threshold, choices)
			})
			a.storagePanel(p)
			settingsGroup(p, "隐私与网络", func() {
				a.toggle(p, "network.stealth_mode", "隐身模式")
				ui.Show(func() bool { a.revision.Get(); return setting[bool](a, "network.stealth_mode") }, func() {
					ui.Column().Style(s.Width(s.Fill), s.Align(s.Stretch), components.RevealTransition).Children(func() {
						divider(p)
						a.toggle(p, "network.stealth_allow_trusted_probe", "允许已配对设备发现我")
					})
				})
				divider(p)
				a.toggle(p, "network.prefer_physical_nic", "排除虚拟网卡")
			})
			settingsGroup(p, "关于", func() {
				actionRow(p, "连接信息", "查看连接信息", func() string { return "查看" }, func() {
					a.modal = func() {
						components.ConnectionInfo(a.palette(), a.self, a.port, a.copyText, a.closeModal)
					}
					a.updateDialog()
				})
				divider(p)
				if a.updates != nil {
					a.androidUpdateRows(p)
				} else if desktop.ReleasesURL != "" {
					actionRow(p, "Localink "+desktop.Version(), "检查更新", func() string { return "检查更新" }, func() {
						a.work("检查更新", func() error { return mygo.Shell.OpenExternal(desktop.ReleasesURL) })
					})
				} else {
					actionRow(p, "Localink", "", desktop.Version, nil)
				}
				if desktop.License != "" {
					divider(p)
					actionRow(p, "开源协议", "", func() string { return desktop.License }, nil)
				}
			})
		})
	})
}

func thresholdLabel(value int64) string {
	if value == 0 {
		return "全部"
	}
	return strconv.FormatInt(value, 10) + " MB 及以下"
}

func (a *App) storagePanel(p theme.Palette) {
	settingsCard(p).Label("存储空间面板").Children(func() {
		usage := func() [3]int64 {
			a.revision.Get()
			return [3]int64{a.stats.DownloadedBytes, a.stats.ThumbnailBytes, a.stats.StagingBytes}
		}
		ui.Row().Style(s.Padding(0, 16), s.MinHeight(56), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(func() string {
				values := usage()
				return "本地占用 " + components.Size(values[0]+values[1]+values[2])
			}).Style(s.Grow(1), s.MinWidth(0), s.FontSize(15), s.FontWeight(500), s.TextColor(p.TextPrimary))
			components.Button(p, "清除缓存", false, false, func() {
				if a.engine == nil {
					return
				}
				a.work("清除缓存", func() error {
					err := a.engine.ClearCache()
					if err == nil {
						a.post(func() {
							a.thumbRevision++
							a.refreshSettings()
							a.notify("已清除缩略图缓存")
						})
					}
					return err
				})
			})
		})
		ui.Column().Style(s.Padding(0, 16, 16, 16), s.Align(s.Stretch)).Children(func() {
			ui.DynamicOn(usage, func(values [3]int64) { components.StorageBreakdown(p, values) })
		})
	})
}

func sectionTitle(p theme.Palette, title string) ui.Element {
	return ui.Text(title).Key(title).Style(s.FontSize(theme.ControlSize), s.FontWeight(600), s.TextColor(p.TextSecondary))
}

func surface(p theme.Palette, label string, body func()) {
	ui.Column().Key(label).Style(s.Width(s.Fill), s.Padding(12, 14), s.Gap(8), s.Radius(18), s.Background(p.BGSurface), s.Align(s.Stretch)).Label(label).Children(body)
}

func (a *App) editName(label, value string, save func(string) error) {
	defer a.updateDialog()
	name := ui.NewSignal(value)
	a.modal = func() {
		p := a.palette()
		components.ModalWithIcon(p, components.Settings, label, 360, a.closeModal, func() {
			commit := func() {
				edited := strings.TrimSpace(name.Peek())
				if edited != "" {
					a.work("保存名称", func() error {
						err := save(edited)
						if err == nil {
							a.post(a.closeModal)
						}
						return err
					})
				}
			}
			ui.TextInput(name).OnSubmit(commit).Style(components.Field(p), s.Height(42), s.Width(s.Fill)).Label(label).AutoFocus().Lang("zh-CN")
			components.SettingsActions(p, a.closeModal, commit, func() bool { return strings.TrimSpace(name.Get()) == "" })
		})
	}
}
