package desktop

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/engine"
	"localink/internal/platform"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

// Release builds can provide these values with go build -ldflags -X.
var ReleasesURL string
var License = "待定（开源发布前确定）"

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

func (a *App) settingsView(c *ui.Context, p theme.Palette) {
	ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Background(p.BGSidebar).
		TrackScroll(&a.settingsScroll).Label("设置内容").Children(func() {
		ui.Column(c).FillWidth().Padding(16, 24, 24).Gap(20).AlignItems(ui.Stretch).Children(func() {
			settingsGroup(c, p, "常规", func() {
				key := "device.display_name"
				const nameLabel = "本机名称"
				name := setting[string](a.settings, key)
				settingsRow(c.Key(key), p, nameLabel, name, false, func() {
					components.OutlinedButton(c, p, "修改", func() {
						a.editSetting(nameLabel, name, func(value string) error {
							a.set(key, strings.TrimSpace(value))
							return nil
						})
					}).Label("修改本机名称")
				})
				settingsRow(c, p, "外观", "", false, func() {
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
					components.Select(c, p, label, "切换外观", 120, false, items)
				})
				a.toggle(c, p, "desktop.launch_at_login", "开机自启动", "", !a.canLaunchAtLogin, a.launchAtLogin)
				a.toggle(c, p, "desktop.close_to_tray", "关闭窗口时最小化至托盘", "", false, nil)
			})
			settingsGroup(c, p, "传输与存储", func() {
				a.numericSetting(c, p, "storage.thumb_cache_limit_mb", "缩略图缓存上限",
					"已用 "+components.Size(a.stats.ThumbnailBytes), "MiB", []int64{100, 200, 500, 1024})
				receive := setting[string](a.settings, "storage.receive_dir")
				settingsRow(c, p, "接收文件目录", receive, true, func() {
					components.OutlinedButton(c, p, "恢复默认", func() { a.set("storage.receive_dir", platform.DefaultReceiveDir()) })
					components.OutlinedButton(c, p, "更改", func() {
						a.choose(mygo.OpenDialogOptions{Title: "接收文件目录", DefaultPath: receive, Directory: true,
							CreateDirectories: true}, func(paths []string) error {
							a.main(func() { a.set("storage.receive_dir", paths[0]) })
							return nil
						})
					})
				})
				a.numericSetting(c, p, "storage.safety_valve_min_free_gb", "磁盘空间安全阀",
					"低于剩余空间下限时暂停自动拉取", "GB", []int64{1, 5, 10, 20})
				a.numericSetting(c, p, "storage.safety_valve_max_file_gb", "单文件上限", "", "GB", []int64{0, 1, 5, 10})
				settingsRow(c, p, "清除缓存", "", false, func() {
					components.OutlinedButton(c, p, "清除", func() {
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
					}).Label("清除缓存")
				})
			})
			settingsGroup(c, p, "网络与安全", func() {
				a.toggle(c, p, "network.stealth_mode", "隐身模式", "仅已信任设备可见", false, nil)
				if setting[bool](a.settings, "network.stealth_mode") {
					a.toggle(c, p, "network.stealth_allow_trusted_probe", "允许已信任设备局域网重连探测", "", false, nil).
						Transition(components.RevealTransition)
				}
				a.toggle(c, p, "network.prefer_physical_nic", "物理网卡优先", "排除 VPN / TUN 虚拟网卡", false, nil)
				port := strconv.Itoa(a.engine.Port())
				settingsRow(c.Key("local-fingerprint"), p, "本机 SPKI 指纹", a.identity.Fingerprint+" · 端口 "+port, true, func() {
					components.OutlinedButton(c, p, "复制指纹", func() { a.copyText(a.identity.DeviceID) }).Label("复制本机 SPKI 指纹")
					components.OutlinedButton(c, p, "复制端口", func() { a.copyText(port) }).Label("复制当前监听端口")
				})
			})
			settingsGroup(c, p, "关于", func() {
				settingsRow(c, p, "当前版本 "+Version, "开源协议 · "+License, false, func() {
					components.OutlinedButton(c, p, "检查更新", func() {
						if ReleasesURL == "" {
							a.toast.Show("尚未配置发布地址")
							return
						}
						a.fail("打开 Releases 页面", mygo.Shell.OpenExternal(ReleasesURL))
					})
				})
			})
		})
	})
}

func settingsGroup(c *ui.Context, p theme.Palette, title string, body func()) {
	ui.Column(c.Key(title)).FillWidth().Gap(8).AlignItems(ui.Stretch).Children(func() {
		ui.Text(c, title).Padding(0, 2).FontSize(14).FontWeight(600).TextColor(p.TextSecondary)
		ui.Column(c).Gap(1).Radius(12).Clip().Background(p.Divider).Border(1, p.BorderSubtle).
			AlignItems(ui.Stretch).Children(body)
	})
}

func settingsRow(c *ui.Context, p theme.Palette, label, subtitle string, technical bool, body func()) ui.Element {
	return ui.Row(c).MinHeight(48).Padding(7, 19).Gap(10).AlignItems(ui.Center).Background(p.BGSurface).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, label).MinWidth(0).FontSize(theme.BodySize).FontWeight(500)
			if subtitle != "" {
				hint := ui.Text(c, subtitle).MinWidth(0).SingleLine().Ellipsis("…").FontSize(13).TextColor(p.TextSecondary)
				if technical {
					theme.Technical(hint).Selectable()
				}
			}
		})
		body()
	})
}

func (a *App) editSetting(label, value string, save func(string) error) {
	original := value
	var validation error
	commit := func() {
		if value == original {
			return
		}
		validation = save(value)
		if validation == nil {
			a.closeModal()
		}
	}
	a.modal = func(c *ui.Context) {
		p := theme.Resolve(setting[string](a.settings, "ui.theme"), c.Theme().Dark)
		components.Modal(c, p, label, 400, a.closeModal, func() {
			ui.TextInput(c, &value).FillWidth().Height(34).FontSize(theme.ControlSize).Label(label).Lang("zh-CN").AutoFocus().OnSubmit(commit)
			if validation != nil {
				ui.Text(c, validation.Error()).FontSize(12).TextColor(p.RedText)
			}
			ui.Row(c).Justify(ui.End).Children(func() {
				components.Button(c, p, "保存", true, false, commit).Disabled(value == original)
			})
		})
	}
}

func (a *App) numericSetting(c *ui.Context, p theme.Palette, key, label, subtitle, unit string, presets []int64) {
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
	settingsRow(c.Key(key), p, label, subtitle, key == "storage.thumb_cache_limit_mb", func() {
		components.Select(c, p, display(value), label+"（"+unit+"）", 120, false, items)
	})
}

func (a *App) toggle(c *ui.Context, p theme.Palette, key, label, subtitle string, disabled bool, save func(bool)) ui.Element {
	on := setting[bool](a.settings, key)
	return settingsRow(c.Key(key), p, label, subtitle, false, func() {
		control := ui.SwitchBase(c, &on).Size(44, 24).Shrink(0).Label("切换" + label).
			Disabled(disabled).FocusRingColor(p.BlueFocus)
		if control.Changed() && !disabled {
			if save == nil {
				a.set(key, on)
			} else {
				save(on)
			}
		}
		track, target := p.ControlBorder, float32(0)
		if setting[bool](a.settings, key) {
			track, target = p.GreenSolid, 1
		}
		knob := control.Animate("thumb", target, 145*time.Millisecond)
		control.Background(control.AnimateColor("track", track, ui.Animation{Duration: 110 * time.Millisecond})).
			Radius(12).Draw(func(painter *ui.Painter, r ui.Rect) {
			painter.Fill(ui.Rect{X: r.X + 2 + knob*(r.W-r.H), Y: r.Y + 2, W: 20, H: 20}, p.Paper, 10)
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
