package mobile

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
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

func (a *App) settingsView(c *ui.Context, p theme.Palette) {
	ui.Scroll(c.Key("settings-scroll")).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Gap(11).AlignItems(ui.Stretch).Children(func() {
			sectionTitle(c, p, "存储空间")
			a.storagePanel(c, p)
			sectionTitle(c, p, "传输偏好")
			settingsSurface(c, p, func() {
				a.toggle(c, p, "mobile.media_save_to_album", "媒体直写系统相册")
				threshold := setting[int64](a, "mobile.lazy_pull_threshold_mb")
				settingRow(c, p, "按需拉取阈值", func() {
					choices := make([]components.Action, 0, 5)
					for _, value := range []int64{10, 20, 50, 100, 0} {
						choices = append(choices, components.Action{Label: thresholdLabel(value), Run: func() {
							a.set("mobile.lazy_pull_threshold_mb", value)
						}})
					}
					components.Select(c, p, thresholdLabel(threshold), "更改按需拉取阈值", 101, false, choices)
				})
			})
			sectionTitle(c, p, "常规与安全")
			settingsSurface(c, p, func() {
				name := setting[string](a, "device.display_name")
				settingRow(c, p, "本机名称", func() {
					components.Button(c, p, name, false, false, func() {
						a.editName("本机名称", name, func(value string) error {
							return a.engine.SetSetting(a.ctx, "device.display_name", value)
						})
					}).MaxWidth(155).Label("编辑本机名称")
				})
				settingRow(c, p, "外观", func() {
					labels := []string{"跟随系统", "浅色", "深色"}
					var choices []components.Action
					selected := labels[0]
					for i, value := range []string{theme.System, theme.Light, theme.Dark} {
						if setting[string](a, "ui.theme") == value {
							selected = labels[i]
						}
						choices = append(choices, components.Action{Label: labels[i], Run: func() { a.set("ui.theme", value) }})
					}
					components.Select(c, p, selected, "外观", 110, false, choices)
				})
				a.toggle(c, p, "network.stealth_mode", "隐身模式")
				if setting[bool](a, "network.stealth_mode") {
					a.toggle(c, p, "network.stealth_allow_trusted_probe", "允许已信任设备局域网重连探测")
				}
				a.toggle(c, p, "network.prefer_physical_nic", "排除 VPN 网卡")
				a.copySetting(c.Key("spki"), p, "SPKI 指纹", shorten(a.self, 12), a.self)
				port := strconv.Itoa(a.port)
				a.copySetting(c.Key("port"), p, "监听端口", port, port)
			})
			sectionTitle(c, p, "关于")
			settingsSurface(c, p, func() {
				settingRow(c, p, "版本 "+desktop.Version, func() {
					components.Button(c, p, "检查更新", false, false, func() {
						if desktop.ReleasesURL == "" {
							a.notify("尚未配置发布地址")
							return
						}
						a.work("检查更新", func() error { return mygo.Shell.OpenExternal(desktop.ReleasesURL) })
					}).Radius(16)
				})
				settingRow(c, p, "开源协议", func() { ui.Text(c, desktop.License).FontSize(12).TextColor(p.TextSecondary) })
			})
		})
	})
}

func thresholdLabel(value int64) string {
	if value == 0 {
		return "始终自动"
	}
	return "> " + strconv.FormatInt(value, 10) + " MB"
}

func (a *App) storagePanel(c *ui.Context, p theme.Palette) {
	surface(c, p, "存储空间面板", func() {
		values := [3]int64{a.stats.DownloadedBytes, a.stats.ThumbnailBytes, a.stats.StagingBytes}
		total := values[0] + values[1] + values[2]
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, "本地占用 "+components.Size(total)).FontSize(16).Bold()
				ui.Text(c, "系统相册 0 MB · 零双份").FontSize(12).TextColor(p.GreenText)
			})
			components.Button(c, p, "清除缓存", false, false, func() {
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
			}).Radius(16)
		})
		colors := [3]ui.Color{p.Accent, p.TextMuted, p.AmberSolid}
		ui.Box(c).FillWidth().Height(7).Radius(4).Clip().Background(p.BGHover).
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
			ui.Row(c.Key(title)).Gap(7).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(7, 7).Radius(4).Background(colors[i])
				ui.Text(c, title).Grow(1).FontSize(12).TextColor(p.TextSecondary)
				theme.Technical(ui.Text(c, components.Size(values[i]))).FontSize(11).TextColor(p.TextSecondary)
			})
		}
	})
}

func sectionTitle(c *ui.Context, p theme.Palette, title string) ui.Element {
	return ui.Text(c.Key(title), title).FontSize(13).FontWeight(600).TextColor(p.TextSecondary)
}

func surface(c *ui.Context, p theme.Palette, label string, body func()) {
	ui.Column(c.Key(label)).FillWidth().Padding(12, 14).Gap(8).Radius(18).Background(p.BGSurface).
		AlignItems(ui.Stretch).Label(label).Children(body)
}

func settingsSurface(c *ui.Context, p theme.Palette, body func()) {
	ui.Column(c).FillWidth().Gap(1).Radius(18).Clip().Background(p.Divider).
		AlignItems(ui.Stretch).Children(body)
}

func settingRow(c *ui.Context, p theme.Palette, label string, body func()) {
	ui.Row(c.Key(label)).FillWidth().MinHeight(47).Padding(6, 14).Gap(8).Background(p.BGSurface).
		AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).Grow(1).MinWidth(0).FontSize(14)
		body()
	})
}

func (a *App) toggle(c *ui.Context, p theme.Palette, key, label string) {
	on := setting[bool](a, key)
	settingRow(c, p, label, func() {
		control := ui.SwitchBase(c.Key(key), &on).Size(44, 24).Shrink(0).Label("切换" + label).FocusRingColor(p.BlueFocus)
		if control.Changed() {
			a.set(key, on)
		}
		bg, target := p.ControlBorder, float32(0)
		if on {
			bg, target = p.GreenSolid, 1
		}
		position := control.Animate("switch-thumb", target, 145*time.Millisecond)
		control.Background(bg).Radius(12).Draw(func(painter *ui.Painter, r ui.Rect) {
			painter.Fill(ui.Rect{X: r.X + 2 + position*(r.W-r.H), Y: r.Y + 2, W: 20, H: 20}, p.Paper, 10)
		})
	})
}

func (a *App) copySetting(c *ui.Context, p theme.Palette, label, display, value string) {
	settingRow(c, p, label, func() {
		theme.Technical(ui.Text(c, display)).FontSize(12).TextColor(p.TextSecondary)
		components.IconButton(c, p, components.Copy, 32, "复制"+label, false, false, func() { a.copyText(value) })
	})
}

func (a *App) editName(label, value string, save func(string) error) {
	a.modal = func(c *ui.Context) {
		p := a.palette(c)
		components.Modal(c, p, label, 360, a.closeModal, func() {
			commit := func() {
				edited := strings.TrimSpace(value)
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
			ui.TextInput(c, &value).Height(42).FillWidth().Label(label).AutoFocus().Lang("zh-CN").OnSubmit(commit)
			components.Button(c, p, "保存", true, false, commit).AlignSelf(ui.End).Disabled(strings.TrimSpace(value) == "")
		})
	}
}
