package desktop

import (
	"net"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

func (a *App) deviceMenu(c *ui.Context, p theme.Palette, d device) {
	components.IconButton(c, p, components.More, 32, "设备菜单", false, false, nil).
		PopoverMenuButton(components.Actions([]components.Action{
			{Label: "设备详情", Run: func() { a.deviceDetails(d) }},
			{Label: "重命名", Run: func() { a.renameDevice(d) }},
			{Label: "解除信任", Run: func() { a.confirmUnpair(d) }},
		}), components.MenuButtonMotion(p))
}

func (a *App) deviceDetails(d device) {
	a.modal = func(c *ui.Context) {
		p := theme.Resolve(setting[string](a.settings, "ui.theme"), c.Theme().Dark)
		components.Modal(c, p, "设备详情", 430, a.closeModal, func() {
			components.DevicePill(c, p, d.DisplayName, d.DeviceType, d.online)
			theme.Technical(ui.Text(c, endpoint(d))).FontSize(theme.MetadataSize).TextColor(p.TextSecondary)
			if d.LastKnownIP != "" && d.LastKnownPort != 0 {
				theme.Technical(ui.Text(c, net.JoinHostPort(d.LastKnownIP, strconv.Itoa(d.LastKnownPort)))).
					FontSize(theme.MetadataSize).TextColor(p.TextSecondary).Selectable()
			}
			ui.Text(c, "SPKI 指纹").FontWeight(650)
			theme.Technical(ui.Text(c, d.DeviceID)).FontSize(theme.MetadataSize).TextColor(p.TextSecondary).Selectable()
			ui.Row(c).Gap(8).Children(func() {
				components.Button(c, p, "复制指纹", false, false, func() { a.copyText(d.DeviceID) })
				components.Button(c, p, "重命名", false, false, func() { a.renameDevice(d) })
				ui.Spacer(c)
				components.TintedButton(c, p, "解除信任", p.RedBG, p.RedText, false, func() { a.confirmUnpair(d) })
			})
		})
	}
}

func (a *App) renameDevice(d device) {
	name := d.DisplayName
	save := func() {
		name := strings.TrimSpace(name)
		a.closeModal()
		a.do("重命名设备", func() error { return a.engine.RenameDevice(a.ctx, d.DeviceID, name) })
	}
	a.modal = func(c *ui.Context) {
		p := theme.Resolve(setting[string](a.settings, "ui.theme"), c.Theme().Dark)
		components.Modal(c, p, "重命名设备", 400, a.closeModal, func() {
			ui.TextInput(c, &name).FillWidth().Height(34).FontSize(theme.ControlSize).Label("设备名称").OnSubmit(save).Lang("zh-CN")
			ui.Row(c).Justify(ui.End).Children(func() {
				components.Button(c, p, "保存", true, false, save).Disabled(strings.TrimSpace(name) == "")
			})
		})
	}
}

func (a *App) confirmUnpair(d device) {
	a.modal = func(c *ui.Context) {
		p := theme.Resolve(setting[string](a.settings, "ui.theme"), c.Theme().Dark)
		components.ConfirmModal(c, p, "解除信任", "解除与 "+d.DisplayName+" 的信任将断开连接并停止接收，日后可重新扫码配对。",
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
