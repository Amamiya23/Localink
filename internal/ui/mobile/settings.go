package mobile

import (
	"math"
	"strconv"
	"strings"
	"time"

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
		ui.Column().Style(s.Width(s.Fill), s.Gap(11), s.Align(s.Stretch)).Children(func() {
			sectionTitle(p, "存储空间")
			a.storagePanel(p)
			sectionTitle(p, "传输偏好")
			settingsSurface(p, func() {
				a.toggle(p, "mobile.media_save_to_album", "媒体直写系统相册")
				threshold := setting[int64](a, "mobile.lazy_pull_threshold_mb")
				settingRow(p, "按需拉取阈值", func() {
					choices := make([]components.Action, 0, 5)
					for _, value := range []int64{10, 20, 50, 100, 0} {
						choices = append(choices, components.Action{Label: thresholdLabel(value), Run: func() {
							a.set("mobile.lazy_pull_threshold_mb", value)
						}})
					}
					components.Select(p, thresholdLabel(threshold), "更改按需拉取阈值", 101, false, choices)
				})
			})
			sectionTitle(p, "常规与安全")
			settingsSurface(p, func() {
				name := setting[string](a, "device.display_name")
				settingRow(p, "本机名称", func() {
					components.Button(p, name, false, false, func() {
						a.editName("本机名称", name, func(value string) error {
							return a.engine.SetSetting(a.ctx, "device.display_name", value)
						})
					}).Style(s.MaxWidth(155)).Label("编辑本机名称")
				})
				settingRow(p, "外观", func() {
					labels := []string{"跟随系统", "浅色", "深色"}
					var choices []components.Action
					selected := labels[0]
					for i, value := range []string{theme.System, theme.Light, theme.Dark} {
						if setting[string](a, "ui.theme") == value {
							selected = labels[i]
						}
						choices = append(choices, components.Action{Label: labels[i], Run: func() { a.set("ui.theme", value) }})
					}
					components.Select(p, selected, "外观", 110, false, choices)
				})
				a.toggle(p, "network.stealth_mode", "隐身模式")
				if setting[bool](a, "network.stealth_mode") {
					a.toggle(p, "network.stealth_allow_trusted_probe", "允许已信任设备局域网重连探测")
				}
				a.toggle(p, "network.prefer_physical_nic", "排除 VPN 网卡")
				a.copySetting(p, "SPKI 指纹", shorten(a.self, 12), a.self)
				port := strconv.Itoa(a.port)
				a.copySetting(p, "监听端口", port, port)
			})
			sectionTitle(p, "关于")
			settingsSurface(p, func() {
				settingRow(p, "版本 "+desktop.Version, func() {
					components.Button(p, "检查更新", false, false, func() {
						if desktop.ReleasesURL == "" {
							a.notify("尚未配置发布地址")
							return
						}
						a.work("检查更新", func() error { return mygo.Shell.OpenExternal(desktop.ReleasesURL) })
					}).Style(s.Radius(16))
				})
				settingRow(p, "开源协议", func() {
					ui.Text(desktop.License).Style(s.FontSize(12), s.TextColor(p.TextSecondary))
				})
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

func (a *App) storagePanel(p theme.Palette) {
	surface(p, "存储空间面板", func() {
		values := [3]int64{a.stats.DownloadedBytes, a.stats.ThumbnailBytes, a.stats.StagingBytes}
		total := values[0] + values[1] + values[2]
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Text("本地占用 "+components.Size(total)).Style(s.FontSize(16), s.FontWeight(s.Bold))
				ui.Text("系统相册 0 MB · 零双份").Style(s.FontSize(12), s.TextColor(p.GreenText))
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

func settingsSurface(p theme.Palette, body func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(1), s.Radius(18), s.Overflow(s.Clip), s.Background(p.Divider), s.Align(s.Stretch)).Children(body)
}

func settingRow(p theme.Palette, label string, body func()) {
	ui.Row().Key(label).Style(s.Width(s.Fill), s.MinHeight(47), s.Padding(6, 14), s.Gap(8), s.Background(p.BGSurface), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.Grow(1), s.MinWidth(0), s.FontSize(14))
		body()
	})
}

func (a *App) toggle(p theme.Palette, key, label string) {
	on := ui.NewSignal(setting[bool](a, key))
	settingRow(p, label, func() {
		motion := ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 145 * time.Millisecond}})
		control := ui.SwitchBase(on).Key(key).Style(s.Width(44), s.Height(24), s.NoShrink(true), s.Padding(2), s.Radius(12), s.Background(p.ControlBorder), s.When(on, s.Background(p.GreenSolid)), motion).Label("切换" + label).FocusRingColor(p.BlueFocus)
		control.OnChange(func() { a.set(key, on.Peek()) }).Children(func() {
			ui.Box().Style(s.Width(20), s.Height(20), s.Radius(10), s.Background(p.Paper), s.When(on, s.X(20)), motion)
		})
	})
}

func (a *App) copySetting(p theme.Palette, label, display, value string) {
	settingRow(p, label, func() {
		theme.Technical(ui.Text(display)).Style(s.FontSize(12)).Style(s.TextColor(p.TextSecondary))
		components.IconButton(p, components.Copy, 32, "复制"+label, false, false, func() { a.copyText(value) })
	})
}

func (a *App) editName(label, value string, save func(string) error) {
	defer a.updateDialog()
	name := ui.NewSignal(value)
	a.modal = func() {
		p := a.palette()
		components.Modal(p, label, 360, a.closeModal, func() {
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
			ui.TextInput(name).OnSubmit(commit).Style(s.Height(42), s.Width(s.Fill)).Label(label).AutoFocus().Lang("zh-CN")
			components.Button(p, "保存", true, false, commit).Style(s.AlignSelf(s.End)).Disabled(func() bool { return strings.TrimSpace(name.Get()) == "" })
		})
	}
}
