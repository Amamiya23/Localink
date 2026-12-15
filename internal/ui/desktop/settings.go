package desktop

import (
	"fmt"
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
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Fill), style.Background(p.BGSidebar)).
		TrackScroll(a.settingsScroll).Label("设置内容").Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(20), style.Align(style.Stretch), style.Padding(16, 24, 24, 24)).Children(func() {
			settingsGroup(p, "常规", func() {
				key := "device.display_name"
				const nameLabel = "本机名称"
				name := setting[string](a.settings, key)
				settingsRow(p, nameLabel, name, false, func() {
					components.OutlinedButton(p, "修改", func() {
						a.editSetting(nameLabel, name, func(value string) error {
							a.set(key, strings.TrimSpace(value))
							return nil
						})
					}).Label("修改本机名称")
				})
				settingsRow(p, "外观", "", false, func() {
					modes := []string{theme.System, theme.Light, theme.Dark}
					labels := []string{"跟随系统", "浅色", "深色"}
					mode, label := setting[string](a.settings, "ui.theme"), labels[0]
					items := make([]components.Action, 0, len(modes))
					for i, value := range modes {
						name := labels[i]
						if value == mode {
							label = name
						}
						items = append(items, components.Action{Label: name, Run: func() { a.set("ui.theme", value) }})
					}
					components.Select(p, label, "切换外观", 120, false, items)
				})
				a.toggle(p, "desktop.launch_at_login", "开机自启动", "", !a.canLaunchAtLogin, a.launchAtLogin)
				a.toggle(p, "desktop.close_to_tray", "关闭窗口时最小化至托盘", "", false, nil)
			})
			settingsGroup(p, "传输与存储", func() {
				receive := setting[string](a.settings, "storage.receive_dir")
				settingsRow(p, "接收文件夹", receive, true, func() {
					if receive != platform.DefaultReceiveDir() {
						components.OutlinedButton(p, "恢复默认", func() { a.set("storage.receive_dir", platform.DefaultReceiveDir()) })
					}
					components.OutlinedButton(p, "更改", func() {
						a.choose(mygo.OpenDialogOptions{Title: "接收文件夹", DefaultPath: receive, Directory: true,
							CreateDirectories: true}, func(paths []string) error {
							a.main(func() { a.set("storage.receive_dir", paths[0]) })
							return nil
						})
					})
				})
				a.numericSetting(p, "storage.safety_valve_max_file_gb", "自动下载文件大小上限", "", "GB", []int64{0, 1, 5, 10})
				settingsRow(p, "存储管理", "", false, func() {
					theme.Technical(ui.Text(components.Size(a.stats.DownloadedBytes+a.stats.ThumbnailBytes+a.stats.StagingBytes))).Style(style.FontSize(theme.MetadataSize), style.TextColor(p.TextSecondary))
					components.OutlinedButton(p, "管理", a.manageStorage).Label("管理存储")
				})
			})
			settingsGroup(p, "隐私与网络", func() {
				a.toggle(p, "network.stealth_mode", "隐身模式", "不在附近设备中显示", false, nil)
				if setting[bool](a.settings, "network.stealth_mode") {
					a.toggle(p, "network.stealth_allow_trusted_probe", "允许已配对设备发现我", "", false, nil).
						Style(components.RevealTransition)
				}
				a.toggle(p, "network.prefer_physical_nic", "排除虚拟网卡", "", false, nil)
			})
			settingsGroup(p, "关于", func() {
				license := ""
				if License != "" {
					license = "开源协议 · " + License
				}
				settingsRow(p, "Localink "+Version, license, false, func() {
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
}

func (a *App) manageStorage() {
	a.modal = func() {
		p := theme.Resolve(setting[string](a.settings, "ui.theme"), ui.Current().Theme().Dark)
		components.Modal(p, "存储管理", 440, a.closeModal, func() {
			a.numericSetting(p, "storage.safety_valve_min_free_gb", "最低剩余空间",
				"空间不足时暂停自动下载", "GB", []int64{1, 5, 10, 20})
			a.numericSetting(p, "storage.thumb_cache_limit_mb", "缩略图缓存上限",
				"", "MiB", []int64{100, 200, 500, 1024})
			settingsRow(p, "缩略图缓存", components.Size(a.stats.ThumbnailBytes), true, func() {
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
	}
	a.invalidate()
}

func settingsGroup(p theme.Palette, title string, body func()) {
	ui.Column().Key(title).Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Stretch)).Children(func() {
		ui.Text(title).Style(style.Padding(0, 2), style.FontSize(14), style.FontWeight(600), style.TextColor(p.TextSecondary))
		ui.Column().Style(style.Gap(1), style.Radius(12), style.Overflow(style.Clip), style.Background(p.Divider), style.BorderWidth(1), style.BorderColor(p.BorderSubtle), style.Align(style.Stretch)).Children(body)
	})
}

func settingsRow(p theme.Palette, label, subtitle string, technical bool, body func()) ui.Element {
	return ui.Row().Style(style.MinHeight(48), style.Padding(7, 19), style.Gap(10), style.Align(style.Center), style.Background(p.BGSurface)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
			ui.Text(label).Style(style.MinWidth(0), style.FontSize(theme.BodySize), style.FontWeight(500))
			if subtitle != "" {
				hint := ui.Text(subtitle).Style(style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…"), style.FontSize(13), style.TextColor(p.TextSecondary))
				if technical {
					theme.Technical(hint).Selectable()
				}
			}
		})
		body()
	})
}

func (a *App) editSetting(label, value string, save func(string) error) {
	defer a.invalidate()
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
		components.Modal(p, label, 400, a.closeModal, func() {
			ui.TextInput(input).OnSubmit(commit).Style(style.Width(style.Fill), style.Height(34), style.FontSize(theme.ControlSize)).Label(label).Lang("zh-CN").AutoFocus()
			if validation != nil {
				ui.Text(validation.Error()).Style(style.FontSize(12), style.TextColor(p.RedText))
			}
			ui.Row().Style(style.Justify(style.End)).Children(func() {
				components.Button(p, "保存", true, false, commit).Disabled(func() bool { return input.Get() == value })
			})
		})
	}
}

func (a *App) numericSetting(p theme.Palette, key, label, subtitle, unit string, presets []int64) {
	value := setting[int64](a.settings, key)
	display := func(n int64) string {
		if n == 0 && key == "storage.safety_valve_max_file_gb" {
			return "不限"
		}
		return fmt.Sprintf("%d %s", n, unit)
	}
	items := make([]components.Action, 0, len(presets)+1)
	for _, n := range presets {
		items = append(items, components.Action{Label: display(n), Run: func() { a.set(key, n) }})
	}
	items = append(items, components.Action{Label: "自定义…", Run: func() {
		a.editSetting(label+"（"+unit+"）", strconv.FormatInt(value, 10), func(s string) error {
			n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
			if err != nil || n < 0 {
				return fmt.Errorf("%s需要非负整数", label)
			}
			a.set(key, n)
			return nil
		})
	}})
	settingsRow(p, label, subtitle, key == "storage.thumb_cache_limit_mb", func() {
		components.Select(p, display(value), label+"（"+unit+"）", 120, false, items)
	})
}

func (a *App) toggle(p theme.Palette, key, label, subtitle string, disabled bool, save func(bool)) ui.Element {
	on := ui.NewSignal(setting[bool](a.settings, key))
	return settingsRow(p, label, subtitle, false, func() {
		control := ui.SwitchBase(on).Style(style.Width(44), style.Height(24), style.NoShrink(true)).Label("切换" + label).
			Disabled(disabled).FocusRingColor(p.BlueFocus)
		control.OnChange(func() {
			if save == nil {
				a.set(key, on.Peek())
			} else {
				save(on.Peek())
			}
		})
		knob := ui.AnimateTo(func() float32 {
			if on.Get() {
				return 20
			}
			return 0
		}, ui.Animation{Duration: 145 * time.Millisecond})
		control.Style(style.Radius(12), style.Background(p.ControlBorder), style.Checked(style.Background(p.GreenSolid)), ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 110 * time.Millisecond}})).Children(func() {
			ui.Box().Style(style.Position(style.Absolute), style.Left(func() float32 { return 2 + knob.Get() }), style.Top(2), style.Width(20), style.Height(20), style.Radius(10), style.Background(p.Paper))
		})
	})
}

func (a *App) launchAtLogin(on bool) {
	if err := mygo.App.SetOpenAtLogin(on); err != nil {
		a.fail("更改开机自启动", err)
		return
	}
	a.set("desktop.launch_at_login", on)
}
