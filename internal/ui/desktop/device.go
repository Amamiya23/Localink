package desktop

import (
	"net"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

func (a *App) deviceMenu(p theme.Palette) {
	components.IconButton(p, components.More, 32, "设备菜单", false, false, nil).
		PopoverMenuButton(components.Actions([]components.Action{
			{Label: "设备详情", Run: func() { a.deviceDetails(a.device(a.page)) }},
			{Label: "重命名", Run: func() { a.renameDevice(a.device(a.page)) }},
			{Label: "解除信任", Run: func() { a.confirmUnpair(a.device(a.page)) }},
		}), components.MenuButtonMotion(p))
}

func (a *App) deviceDetails(d device) {
	defer a.invalidate()
	a.modal = func() {
		c := ui.Current()
		p := theme.Resolve(setting[string](a.settings, "ui.theme"), c.Theme().Dark)
		components.Modal(p, "设备详情", 430, a.closeModal, func() {
			components.DevicePill(p, d.DisplayName, d.DeviceType, d.online)
			theme.Technical(ui.Text(endpoint(d))).Style(s.FontSize(theme.MetadataSize), s.TextColor(p.TextSecondary))
			if d.LastKnownIP != "" && d.LastKnownPort != 0 {
				theme.Technical(ui.Text(net.JoinHostPort(d.LastKnownIP, strconv.Itoa(d.LastKnownPort)))).
					Style(s.FontSize(theme.MetadataSize), s.TextColor(p.TextSecondary)).Selectable()
			}
			ui.Text("设备指纹").Style(s.FontWeight(650))
			theme.Technical(ui.Text(d.DeviceID)).Style(s.FontSize(theme.MetadataSize), s.TextColor(p.TextSecondary)).Selectable()
			ui.Row().Style(s.Gap(8)).Children(func() {
				components.Button(p, "复制指纹", false, false, func() { a.copyText(d.DeviceID) })
				components.Button(p, "重命名", false, false, func() { a.renameDevice(d) })
				ui.Spacer()
				components.DangerButton(p, "解除信任", func() { a.confirmUnpair(d) })
			})
		})
	}
}

func (a *App) renameDevice(d device) {
	defer a.invalidate()
	name := ui.NewSignal(d.DisplayName)
	save := func() {
		name := strings.TrimSpace(name.Peek())
		a.closeModal()
		a.do("重命名设备", func() error { return a.engine.RenameDevice(a.ctx, d.DeviceID, name) })
	}
	a.modal = func() {
		c := ui.Current()
		p := theme.Resolve(setting[string](a.settings, "ui.theme"), c.Theme().Dark)
		components.Modal(p, "重命名设备", 400, a.closeModal, func() {
			ui.TextInput(name).OnSubmit(save).Style(components.Field(p), s.Width(s.Fill), s.Height(34), s.FontSize(theme.ControlSize)).Label("设备名称").Lang("zh-CN")
			ui.Row().Style(s.Justify(s.End)).Children(func() {
				components.Button(p, "保存", true, false, save).Disabled(func() bool { return strings.TrimSpace(name.Get()) == "" })
			})
		})
	}
}

func (a *App) confirmUnpair(d device) {
	defer a.invalidate()
	a.modal = func() {
		c := ui.Current()
		p := theme.Resolve(setting[string](a.settings, "ui.theme"), c.Theme().Dark)
		components.ConfirmModal(p, "解除信任", "解除与 "+d.DisplayName+" 的信任将断开连接并停止接收，日后可重新扫码配对。",
			"解除信任", true, a.closeModal, func() {
				a.closeModal()
				a.do("解除信任", func() error {
					if err := a.engine.UnpairDevice(a.ctx, d.DeviceID); err != nil {
						return err
					}
					a.main(func() {
						delete(a.feeds, d.DeviceID)
						delete(a.drafts, d.DeviceID)
						if a.page == d.DeviceID {
							a.navigate(allPage, "")
						}
					})
					return nil
				})
			})
	}
}
