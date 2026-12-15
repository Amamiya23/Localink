package mobile

import (
	"math"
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
			if err := a.engine.SetSetting(a.ctx, key, val); err != nil {
				return err
			}
			a.post(a.refreshSettings)
			return nil
		})
	}
}

func (a *App) settingsView(p theme.Palette) {
	ui.ScrollView().Key("settings-scroll").TrackScroll(a.pageScroll).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(16), s.Padding(4, 0, 16, 0), s.Align(s.Stretch)).Children(func() {
			components.SettingsGroup(p, components.Settings, "常规", func() {
				name := setting[string](a, "device.display_name")
				components.SettingRow(p, "本机名称", "", false, func() {
					components.Button(p, name, false, false, func() {
						a.editName("本机名称", name, func(value string) error {
							return a.engine.SetSetting(a.ctx, "device.display_name", value)
						})
					}).Style(s.MaxWidth(155)).Label("编辑本机名称")
				})
				components.SettingRow(p, "外观", "", false, func() {
					labels := []string{"跟随系统", "浅色", "深色"}
					var choices []components.Action
					selected := labels[0]
					for i, value := range []string{theme.System, theme.Light, theme.Dark} {
						if setting[string](a, "ui.theme") == value {
							selected = labels[i]
						}
						choices = append(choices, components.Action{Label: labels[i], Run: func() { a.set("ui.theme", value) }})
					}
					components.SettingsSelect(p, selected, "外观", 110, choices)
				})
			})
			components.SettingsGroup(p, components.Folder, "传输与存储", func() {
				a.toggle(p, "mobile.media_save_to_album", "自动保存到相册")
				threshold := setting[int64](a, "mobile.lazy_pull_threshold_mb")
				components.SettingRow(p, "自动下载", "", false, func() {
					choices := make([]components.Action, 0, 5)
					for _, value := range []int64{10, 20, 50, 100, 0} {
						choices = append(choices, components.Action{Label: thresholdLabel(value), Run: func() {
							a.set("mobile.lazy_pull_threshold_mb", value)
						}})
					}
					components.SettingsSelect(p, thresholdLabel(threshold), "更改自动下载", 146, choices)
				})
			})
			a.storagePanel(p)
			components.SettingsGroup(p, components.Key, "隐私与网络", func() {
				a.toggle(p, "network.stealth_mode", "隐身模式")
				if setting[bool](a, "network.stealth_mode") {
					a.toggle(p, "network.stealth_allow_trusted_probe", "允许已配对设备发现我")
				}
				a.toggle(p, "network.prefer_physical_nic", "排除虚拟网卡")
			})
			components.SettingsGroup(p, components.Info, "关于", func() {
				components.SettingRow(p, "连接信息", "", false, func() {
					components.Button(p, "查看", false, false, func() {
						a.modal = func() {
							components.ConnectionInfo(a.palette(), a.self, a.port, a.copyText, a.closeModal)
						}
						a.updateDialog()
					}).Label("查看连接信息")
				})
				components.SettingRow(p, "Localink "+desktop.Version, "", false, func() {
					if desktop.ReleasesURL != "" {
						components.Button(p, "检查更新", false, false, func() {
							a.work("检查更新", func() error { return mygo.Shell.OpenExternal(desktop.ReleasesURL) })
						}).Style(s.Radius(16))
					}
				})
				if desktop.License != "" {
					components.SettingRow(p, "开源协议", "", false, func() {
						ui.Text(desktop.License).Style(s.FontSize(12), s.TextColor(p.TextSecondary))
					})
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
	surface(p, "存储空间面板", func() {
		values := [3]int64{a.stats.DownloadedBytes, a.stats.ThumbnailBytes, a.stats.StagingBytes}
		total := values[0] + values[1] + values[2]
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Text("本地占用 "+components.Size(total)).Style(s.FontSize(16), s.FontWeight(s.Bold))
			})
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
			}).Style(s.Radius(16))
		})
		colors := [3]s.Color{p.Accent, p.TextMuted, p.AmberSolid}
		ui.Box().Style(s.Width(s.Fill), s.Height(7), s.Radius(4), s.Overflow(s.Clip), s.Background(p.BGHover)).
			Label("已下载文件、缩略图、临时暂存占比").Draw(func(painter *ui.Painter, rect ui.Rect) {
			if total <= 0 {
				return
			}
			var cumulative int64
			x := rect.X
			for i, value := range values {
				cumulative += value
				next := rect.X + float32(math.Round(float64(rect.W)*float64(cumulative)/float64(total)))
				if next > x {
					painter.Fill(ui.Rect{X: x, Y: rect.Y, W: next - x, H: rect.H}, colors[i], 0)
				}
				x = next
			}
		})
		for i, title := range []string{"已下载文件", "缩略图", "临时暂存"} {
			ui.Row().Key(title).Style(s.Gap(7), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(colors[i]))
				ui.Text(title).Style(s.Grow(1), s.FontSize(12), s.TextColor(p.TextSecondary))
				theme.Technical(ui.Text(components.Size(values[i]))).Style(s.FontSize(11)).Style(s.TextColor(p.TextSecondary))
			})
		}
	})
}

func sectionTitle(p theme.Palette, title string) ui.Element {
	return ui.Text(title).Key(title).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(p.TextSecondary))
}

func surface(p theme.Palette, label string, body func()) {
	ui.Column().Key(label).Style(s.Width(s.Fill), s.Padding(12, 14), s.Gap(8), s.Radius(18), s.Background(p.BGSurface), s.Align(s.Stretch)).Label(label).Children(body)
}

func (a *App) toggle(p theme.Palette, key, label string) {
	on := ui.NewSignal(setting[bool](a, key))
	components.SettingRow(p, label, "", false, func() {
		components.Switch(p, key, label, on).OnChange(func() { a.set(key, on.Peek()) })
	})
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
