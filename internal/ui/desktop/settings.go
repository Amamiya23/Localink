package desktop

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/engine"
	"localink/internal/platform"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

// Release builds can provide these values with go build -ldflags -X.
var ReleasesURL string
var License string

// Windows draws hidden-title-bar controls independently of the MyGo view.
func (a *App) syncButtonsTheme() {
	if a.setButtonsTheme != nil {
		a.setButtonsTheme(mygo.ThemeSource(setting[string](a.settings, "ui.theme")))
	}
}

func (a *App) refreshSettings() {
	a.settingsRevision++
	revision := a.settingsRevision
	stats := a.page == settingsPage
	a.run(func() {
		settings, err := a.engine.Settings()
		if err != nil {
			a.main(func() { a.fail("读取设置", err) })
			return
		}
		var usage engine.StorageStats
		if stats {
			usage, err = a.engine.StorageStats()
		}
		a.main(func() {
			if revision != a.settingsRevision {
				return
			}
			stealthChanged := setting[bool](a.settings, "network.stealth_mode") != setting[bool](settings, "network.stealth_mode")
			a.settings = settings
			a.settingsLoaded = revision
			a.syncButtonsTheme()
			if stats && err == nil {
				a.stats = usage
			}
			if stealthChanged && a.tray != nil {
				a.tray.SetMenu(a.trayMenu())
			}
			a.fail("读取存储用量", err)
			a.invalidate()
		})
	})
}

func (a *App) set(key string, value any) {
	a.do("保存设置", func() error {
		err := a.engine.SetSetting(a.ctx, key, value)
		a.main(a.refreshSettings)
		return err
	})
}

func (a *App) settingsView(p theme.Palette) {
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Background(p.Canvas())).
		ScrollbarInsets(style.Pad(14, 4, 14, 0)).
		TrackScroll(a.settingsScroll).Label("设置内容").Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.MaxWidth(768), style.Gap(20), style.Align(style.Stretch), style.Padding(16, 24, 24, 24)).Children(func() {
				components.SettingsGroup(p, components.Settings, "常规", func() {
					key := "device.display_name"
					const nameLabel = "本机名称"
					name := func() string { a.changed.Get(); return setting[string](a.settings, key) }
					components.SettingValueRow(p, nameLabel, name, false, func() {
						components.OutlinedButton(p, "修改", func() {
							a.editSetting(nameLabel, name(), func(value string) error {
								a.set(key, strings.TrimSpace(value))
								return nil
							})
						}).Label("修改本机名称")
					})
					components.SettingRow(p, "外观", "", false, func() {
						a.appearance(p)
					})
					a.toggle(p, "desktop.launch_at_login", "开机自启动", "", !a.canLaunchAtLogin, a.launchAtLogin)
					a.toggle(p, "desktop.close_to_tray", "关闭窗口时最小化至托盘", "", false, nil)
				})
				components.SettingsGroup(p, components.Folder, "传输与存储", func() {
					receive := func() string { a.changed.Get(); return setting[string](a.settings, "storage.receive_dir") }
					defaultDir := platform.DefaultReceiveDir()
					components.SettingValueRow(p, "接收文件夹", receive, true, func() {
						ui.Show(func() bool { return receive() != defaultDir }, func() {
							components.OutlinedButton(p, "恢复默认", func() { a.set("storage.receive_dir", defaultDir) })
						})
						components.OutlinedButton(p, "更改", func() {
							a.choose(mygo.OpenDialogOptions{Title: "接收文件夹", DefaultPath: receive(), Directory: true,
								CreateDirectories: true}, func(paths []string) error {
								a.main(func() { a.set("storage.receive_dir", paths[0]) })
								return nil
							})
						})
					})
					a.numericSetting(p, "storage.safety_valve_max_file_gb", "自动下载文件大小上限", "", "GB", []int64{0, 1, 5, 10})
					components.SettingRow(p, "存储管理", "", false, func() {
						theme.Technical(ui.Text(func() string {
							a.changed.Get()
							return components.Size(a.stats.DownloadedBytes + a.stats.ThumbnailBytes + a.stats.StagingBytes)
						})).Style(style.FontSize(theme.MetadataSize), style.TextColor(p.TextSecondary))
						components.OutlinedButton(p, "管理", func() { a.storageOpen = true; a.invalidate() }).Label("管理存储")
					})
				})
				components.SettingsGroup(p, components.Key, "隐私与网络", func() {
					a.toggle(p, "network.stealth_mode", "隐身模式", "不在附近设备中显示", false, nil)
					ui.Show(func() bool { a.changed.Get(); return setting[bool](a.settings, "network.stealth_mode") }, func() {
						a.toggle(p, "network.stealth_allow_trusted_probe", "允许已配对设备发现我", "", false, nil).
							Style(components.RevealTransition)
					})
					a.toggle(p, "network.prefer_physical_nic", "排除虚拟网卡", "", false, nil)
				})
				components.SettingsGroup(p, components.Info, "关于", func() {
					license := ""
					if License != "" {
						license = "开源协议 · " + License
					}
					components.SettingRow(p, "Localink "+Version, license, false, func() {
						components.OutlinedButton(p, "连接信息", func() {
							a.modal = func() {
								components.ConnectionInfo(p, a.identity.DeviceID, a.engine.Port(), a.copyText, a.closeModal)
							}
							a.invalidate()
						})
						if ReleasesURL != "" {
							components.OutlinedButton(p, "检查更新", func() {
								a.fail("检查更新", mygo.Shell.OpenExternal(ReleasesURL))
							})
						}
					})
				})
			})
		})
	})
}

// Match keeps the selection moving even when the palette remounts the page.
type appearanceIndicator struct{}

func (a *App) appearance(p theme.Palette) {
	const width = 72
	modes := []string{theme.System, theme.Light, theme.Dark}
	index := func() int { return max(0, slices.Index(modes, setting[string](a.settings, "ui.theme"))) }
	selected := ui.NewSignal(index())
	ui.Watch(a.loadedSettings, func(_, _ uint64) { selected.Set(index()) })
	segments := ui.SegmentedBase(selected)
	segments.Group.Label("切换外观").OnChange(func() { a.set("ui.theme", modes[selected.Peek()]) }).
		Style(style.NoShrink(true), style.Height(36), style.Padding(3), style.Radius(10), style.Background(p.BGHover)).Children(func() {
		ui.Box().Style(style.Position(style.Absolute), style.Top(3), style.Left(func() float32 { return float32(3 + width*selected.Get()) }),
			style.Width(width), style.Height(30), style.Radius(7), style.Background(p.BGSurface),
			style.Shadow(style.BoxShadow{Y: 1, Blur: 3, Color: p.Shadow}),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Spring: ui.SpringOptions{Duration: 260 * time.Millisecond}}, Position: true, Match: appearanceIndicator{}}))
		for i, label := range []string{"跟随系统", "浅色", "深色"} {
			segments.Segment().Group().Label(label).FocusRingColor(p.BlueFocus).Style(style.Width(width), style.Height(30), style.Radius(7), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Text(label).Style(style.FontSize(theme.ControlSize), components.ControlColors, style.TextColor(p.TextSecondary),
					style.GroupHover(style.TextColor(p.TextPrimary)),
					style.When(func() bool { return selected.Get() == i }, style.TextColor(p.TextPrimary), style.FontWeight(550)))
			})
		}
	})
}

func (a *App) loadedSettings() uint64 {
	a.changed.Get()
	return a.settingsLoaded
}

func (a *App) storageDialog(p theme.Palette) {
	components.ModalWithIcon(p, components.Folder, "存储管理", 460, func() { a.storageOpen = false; a.invalidate() }, func() {
		ui.DynamicOn(func() [3]int64 {
			a.changed.Get()
			return [3]int64{a.stats.DownloadedBytes, a.stats.ThumbnailBytes, a.stats.StagingBytes}
		}, func(values [3]int64) { components.StorageBreakdown(p, values) })
		components.SettingsPanel(p, func() {
			a.numericSetting(p, "storage.safety_valve_min_free_gb", "最低剩余空间",
				"空间不足时暂停自动下载", "GB", []int64{1, 5, 10, 20})
			a.numericSetting(p, "storage.thumb_cache_limit_mb", "缩略图缓存上限",
				"", "MiB", []int64{100, 200, 500, 1024})
			components.SettingRow(p, "缩略图缓存", "", false, func() {
				components.OutlinedButton(p, "清除缓存", func() {
					a.do("清除缓存", func() error {
						if err := a.engine.ClearCache(); err != nil {
							return err
						}
						a.main(func() {
							a.toast.Show("缓存已清除")
							a.refreshSettings()
						})
						return nil
					})
				})
			})
		})
	})
}

func (a *App) editSetting(label, value string, save func(string) error) {
	defer a.invalidate()
	a.storageOpen = false
	input := ui.NewSignal(value)
	var validation error
	commit := func() {
		if input.Peek() == value {
			return
		}
		validation = save(input.Peek())
		if validation == nil {
			a.closeModal()
		} else {
			a.invalidate()
		}
	}
	a.modal = func() {
		c := ui.Current()
		p := theme.Resolve(setting[string](a.settings, "ui.theme"), c.Theme().Dark)
		components.ModalWithIcon(p, components.Settings, label, 400, a.closeModal, func() {
			ui.TextInput(input).OnSubmit(commit).Style(components.Field(p), style.Width(style.Fill), style.Height(34), style.FontSize(theme.ControlSize)).Label(label).Lang("zh-CN").AutoFocus()
			if validation != nil {
				ui.Text(validation.Error()).Style(style.FontSize(12), style.TextColor(p.RedText))
			}
			components.SettingsActions(p, a.closeModal, commit, func() bool { return input.Get() == value })
		})
	}
}

func (a *App) numericSetting(p theme.Palette, key, label, subtitle, unit string, presets []int64) {
	value := func() int64 { a.changed.Get(); return setting[int64](a.settings, key) }
	display := func(n int64) string {
		if n == 0 && key == "storage.safety_valve_max_file_gb" {
			return "不限"
		}
		return fmt.Sprintf("%d %s", n, unit)
	}
	options := func() []components.Action {
		current := value()
		values := presets
		if !slices.Contains(presets, current) {
			values = append(slices.Clone(presets), current)
			slices.Sort(values)
		}
		items := make([]components.Action, 0, len(values)+1)
		for _, n := range values {
			items = append(items, components.Action{Label: display(n), Run: func() { a.set(key, n) }})
		}
		items = append(items, components.Action{Label: "自定义…", Run: func() {
			a.editSetting(label+"（"+unit+"）", strconv.FormatInt(current, 10), func(s string) error {
				n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
				if err != nil || n < 0 {
					return fmt.Errorf("%s需要非负整数", label)
				}
				a.set(key, n)
				return nil
			})
		}})
		return items
	}
	components.SettingRow(p, label, subtitle, key == "storage.thumb_cache_limit_mb", func() {
		components.SettingsSelect(p, func() string { return display(value()) }, label+"（"+unit+"）", 120, options)
	})
}

func (a *App) toggle(p theme.Palette, key, label, subtitle string, disabled bool, save func(bool)) ui.Element {
	on := ui.NewSignal(setting[bool](a.settings, key))
	ui.Watch(a.loadedSettings, func(_, _ uint64) { on.Set(setting[bool](a.settings, key)) })
	return components.SettingRow(p, label, subtitle, false, func() {
		control := components.Switch(p, key, label, on).Disabled(disabled)
		control.OnChange(func() {
			if save == nil {
				a.set(key, on.Peek())
			} else {
				save(on.Peek())
			}
		})
	})
}

func (a *App) launchAtLogin(on bool) {
	if err := mygo.App.SetOpenAtLogin(on); err != nil {
		a.fail("更改开机自启动", err)
		a.refreshSettings()
		return
	}
	a.set("desktop.launch_at_login", on)
}
