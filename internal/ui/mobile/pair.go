package mobile

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/camera"
	native "github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/mobilebridge"
	"localink/internal/core/pairing"
	"localink/internal/core/storage"
	"localink/internal/core/transport"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

type pairOperation struct {
	name, sas string
	cancel    context.CancelFunc
}

func (a *App) openAdd() {
	if a.page == addScreen || a.page == qrScreen {
		return
	}
	if a.page <= settingsScreen {
		a.returnTab = a.page
	}
	a.navigate(addScreen)
	a.refreshPair()
}

func (a *App) refreshPair() {
	if a.engine == nil {
		return
	}
	a.pairErr = nil
	session, err := a.engine.RefreshPairingSession()
	if err != nil {
		a.pairErr = err
		return
	}
	a.setPairSession(session)
	a.nearby = a.engine.NearbyPeers()
}

func (a *App) setPairSession(session pairing.Session) {
	if a.session.QRURI != session.QRURI {
		a.qr = nil
		if len(session.QRPNG) > 0 {
			a.qr, _ = ui.DecodeBitmap(session.QRPNG)
		}
	}
	a.session = session
}

func (a *App) syncPair() {
	if a.engine == nil {
		return
	}
	pending := a.engine.PendingPairRequest()
	if a.pairPending == nil || pending == nil || a.pairPending.RequestID != pending.RequestID {
		a.responding = false
	}
	a.pairPending = pending
	if a.page == addScreen || a.page == qrScreen {
		if session, err := a.engine.PairingSession(); err == nil {
			a.setPairSession(session)
		}
		a.nearby = a.engine.NearbyPeers()
	}
}

func (a *App) leavePair() {
	a.closeCamera()
	a.cancelPair()
	a.session, a.qr = pairing.Session{}, nil
	a.pairCode, a.manual, a.pairTarget = "", "", ""
	a.showManual, a.pairErr = false, nil
	if a.engine != nil {
		a.engine.ClosePairingSession()
	}
}

func (a *App) cancelPair() {
	if a.pairOp != nil {
		a.pairOp.cancel()
		a.pairOp = nil
	}
}

func (a *App) pairByQR(uri string) {
	a.runPair("配对链接", func(ctx context.Context, _ func(string)) (storage.Device, error) {
		return a.engine.PairByQR(ctx, uri)
	})
}

func (a *App) pairByCode() {
	if a.engine == nil {
		return
	}
	input, manual := a.pairCode, a.manual
	var selected netip.AddrPort
	for _, d := range a.nearby {
		if d.DeviceID == a.pairTarget && len(d.CandidateIPs) > 0 {
			selected, _ = netip.ParseAddrPort(net.JoinHostPort(d.CandidateIPs[0], strconv.Itoa(d.Port)))
			break
		}
	}
	a.runPair("验证码配对", func(ctx context.Context, _ func(string)) (storage.Device, error) {
		return a.engine.PairByCode(ctx, input, manual, selected)
	})
}

func (a *App) runPair(name string, execute func(context.Context, func(string)) (storage.Device, error)) {
	if a.engine == nil || a.pairOp != nil {
		return
	}
	a.pairErr = nil
	ctx, cancel := context.WithCancel(a.ctx)
	op := &pairOperation{name: name, cancel: cancel}
	a.pairOp = op
	go func() {
		defer cancel()
		d, err := execute(ctx, func(code string) {
			a.post(func() {
				if a.pairOp == op {
					op.sas = code
				}
			})
		})
		a.post(func() {
			if a.pairOp != op {
				return
			}
			a.pairOp = nil
			if err != nil {
				a.pairErr = err
				switch {
				case errors.Is(err, transport.ErrAllTimeout):
					a.diagnostics(components.AllTimeout, func() { a.runPair(name, execute) })
				case errors.Is(err, transport.ErrConnRefused):
					a.diagnostics(components.ConnectionRefused, func() { a.runPair(name, execute) })
				}
				return
			}
			if a.deviceInfo == nil {
				a.deviceInfo = make(map[string]storage.Device)
			}
			a.deviceInfo[d.DeviceID] = d
			a.openChat(d.DeviceID, "")
			a.refresh()
		})
	}()
}

func (a *App) pastePairLink() {
	a.work("读取配对链接", func() error {
		text, err := mygo.Clipboard.ReadFormat(native.Text)
		if err != nil {
			return err
		}
		uri := strings.TrimSpace(string(text))
		if !strings.HasPrefix(uri, "localink://pair?") {
			return errors.New("剪贴板中没有 Localink 配对链接")
		}
		a.post(func() { a.pairByQR(uri) })
		return nil
	})
}

func (a *App) scanQR() {
	scanner, ok := a.bridge.(mobilebridge.CameraQR)
	if !ok {
		cam, err := camera.New(a.window, camera.Options{OnCode: func(code camera.Code) {
			if a.page == addScreen && strings.HasPrefix(code.Text, "localink://pair?") {
				a.closeCamera()
				a.pairByQR(code.Text)
				a.invalidate()
			}
		}})
		if err != nil {
			a.notify("相机不可用，可粘贴配对链接")
			return
		}
		a.camera = cam
		return
	}
	a.work("扫描二维码", func() error {
		uri, err := scanner.ScanPairingQR(a.ctx)
		if err != nil || uri == "" {
			return err
		}
		a.post(func() {
			if a.page == addScreen {
				a.pairByQR(uri)
			}
		})
		return nil
	})
}

func (a *App) closeCamera() {
	if a.camera != nil {
		a.camera.Destroy()
		a.camera = nil
	}
}

func (a *App) addDevice(c *ui.Context, p theme.Palette) {
	a.header(c, p, "添加设备", "", func() { a.navigate(a.returnTab) }, func() {
		components.Button(c, p, "我的二维码", false, false, func() {
			a.closeCamera()
			a.navigate(qrScreen)
		}).Radius(17)
	})
	ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Gap(13).AlignItems(ui.Stretch).Children(func() {
			if a.camera != nil {
				ui.WebView(c, a.camera).Height(206).FillWidth().Radius(24).Clip().Label("相机扫码预览")
				components.Button(c, p, "关闭相机", false, false, a.closeCamera).AlignSelf(ui.Center)
			} else {
				a.scannerPlaceholder(c, p)
			}
			a.nearbyList(c, p)
			if op := a.pairOp; op != nil {
				surface(c, p, "等待配对", func() {
					ui.Text(c, "等待 "+op.name).FontSize(14).Bold()
					if op.sas != "" {
						a.sas(c, p, op.sas)
					}
					components.Button(c, p, "取消", false, false, a.cancelPair).AlignSelf(ui.End)
				})
			}
			a.codePair(c, p)
			if a.pairErr != nil {
				ui.Text(c, pairError(a.pairErr)).FontSize(13).TextColor(p.RedText)
			}
			components.Button(c, p, "AP 隔离与防火墙排障", false, false, func() {
				a.diagnostics(components.DiscoveryHelp, a.probe)
			}).AlignSelf(ui.Start)
		})
	})
}

func (a *App) scannerPlaceholder(c *ui.Context, p theme.Palette) {
	ui.Column(c).Height(206).Radius(24).Gap(12).AlignItems(ui.Center).Justify(ui.Center).
		Background(p.Accent).Label("扫码框").Children(func() {
		components.Icon(c, components.Scan, 88, p.AccentFG)
		if runtime.GOOS == "android" || runtime.GOOS == "ios" || a.bridge != nil && a.bridge.SupportsCameraQR() {
			components.TintedButton(c, p, "打开相机扫码", p.AccentFG, p.Accent, false, a.scanQR).Radius(17)
		}
		components.TintedButton(c, p, "粘贴配对链接", p.AccentFG, p.Accent, false, a.pastePairLink).Radius(17)
	})
}

func (a *App) probe() {
	if a.engine != nil {
		a.work("刷新附近设备", a.engine.TriggerProbe)
	}
}

func (a *App) nearbyList(c *ui.Context, p theme.Palette) {
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		sectionTitle(c, p, "附近设备").Grow(1)
		components.IconButton(c, p, components.Refresh, 32, "刷新附近设备", false, false, a.probe)
	})
	surface(c, p, "附近设备列表", func() {
		count := 0
		for _, ad := range a.nearby {
			if _, trusted := a.deviceInfo[ad.DeviceID]; trusted {
				continue
			}
			count++
			name := ad.DisplayName
			if name == "" {
				name = "附近设备"
			}
			ui.Row(c.Key(ad.DeviceID)).FillWidth().Gap(9).MinHeight(42).AlignItems(ui.Center).Children(func() {
				components.Icon(c, components.DeviceIcon(ad.DeviceType), 21, p.TextSecondary)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).OnClick(func() {
					a.pairTarget = ad.DeviceID
				}).Label("选择 " + name + " 为验证码目标").Children(func() {
					ui.Text(c, name).SingleLine().Ellipsis("…").FontSize(14).Bold()
					if a.pairTarget == ad.DeviceID {
						ui.Text(c, "验证码配对目标").FontSize(11).TextColor(p.BlueText)
					} else if len(ad.CandidateIPs) > 0 {
						theme.Technical(ui.Text(c, ad.CandidateIPs[0])).FontSize(11).TextColor(p.TextSecondary)
					}
				})
				components.Button(c, p, "配对", true, false, func() {
					a.runPair(name+" 确认", func(ctx context.Context, sas func(string)) (storage.Device, error) {
						return a.engine.RequestPair(ctx, ad, sas)
					})
				}).Radius(17).Disabled(a.pairOp != nil)
			})
		}
		if count == 0 {
			ui.Text(c, "暂无附近设备").FontSize(13).TextColor(p.TextSecondary)
		}
	})
}

func (a *App) codePair(c *ui.Context, p theme.Palette) {
	sectionTitle(c, p, "验证码配对")
	surface(c, p, "验证码配对表单", func() {
		a.codeRow(c, p)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c, &a.pairCode).Height(40).Grow(1).MinWidth(0).
				Label("对方配对码").Placeholder("输入对方 4 位配对码").OnSubmit(a.pairByCode)
			components.Button(c, p, "连接", true, false, a.pairByCode).Height(40).Radius(20).
				Disabled(a.pairOp != nil || strings.TrimSpace(a.pairCode) == "")
		})
		components.Button(c, p, "手动输入 IP", false, false, func() { a.showManual = !a.showManual }).AlignSelf(ui.Start)
		if a.showManual {
			ui.TextInput(c, &a.manual).Height(39).FillWidth().Label("对方 IP 和端口").Placeholder("IP[:端口]").OnSubmit(a.pairByCode)
		}
	})
}

func countdown(c *ui.Context, expiry time.Time) int {
	left := expiry.Sub(c.Now())
	if left <= 0 {
		return 0
	}
	c.After((left-1)%time.Second + 1)
	return int((left + time.Second - 1) / time.Second)
}

func (a *App) codeRow(c *ui.Context, p theme.Palette) {
	seconds := countdown(c, a.session.ExpiresAt)
	code := a.session.Code
	if seconds == 0 {
		code = "— — — —"
	}
	ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, "本机配对码").FontSize(13).TextColor(p.TextSecondary)
			theme.Technical(ui.Text(c, code)).FontSize(33).Bold().Label("本机 4 位配对码")
		})
		theme.Technical(ui.Text(c, fmt.Sprintf("%ds", seconds))).FontSize(12).TextColor(p.TextSecondary)
		components.IconButton(c, p, components.Copy, 36, "复制本机配对码", true, false, func() { a.copyText(code) }).
			Radius(18).Disabled(seconds == 0)
		components.IconButton(c, p, components.Refresh, 36, "刷新配对码", false, false, a.refreshPair)
	})
}

func (a *App) myQR(c *ui.Context, p theme.Palette) {
	a.header(c, p, "我的二维码", "", func() { a.navigate(addScreen) }, nil)
	ui.Column(c).Grow(1).MinHeight(0).Gap(19).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		visible := a.qr != nil && c.Now().Before(a.session.ExpiresAt)
		ui.Column(c).Size(244, 244).AlignItems(ui.Center).Justify(ui.Center).Radius(24).Background(p.Paper).
			Label("本机配对二维码").Children(func() {
			if visible {
				ui.Image(c, a.qr).Size(220, 220).Fit(ui.Contain)
			} else {
				ui.Text(c, "二维码已过期").TextColor(theme.Resolve(theme.Light, false).TextSecondary)
			}
		})
		ui.Column(c).Width(282).Padding(14).Radius(18).Background(p.BGSurface).Children(func() { a.codeRow(c, p) })
		components.Button(c, p, "复制配对链接", false, false, func() { a.copyText(a.session.QRURI) }).Disabled(!visible)
	})
}

func (a *App) closeModal() { a.modal = nil }

func (a *App) diagnostics(kind components.Diagnostic, retry func()) {
	a.modal = func(c *ui.Context) {
		components.DiagnosticModal(c, a.palette(c), kind, a.closeModal, func() {
			a.closeModal()
			retry()
		})
	}
}

func (a *App) incomingPair(c *ui.Context, p theme.Palette) {
	req := *a.pairPending
	seconds := countdown(c, req.ExpiresAt)
	reject := func() { a.respondPair(req, false) }
	kind := "桌面端"
	if req.DeviceType == "mobile" {
		kind = "移动端"
	}
	components.Modal(c, p, "收到配对请求", 360, reject, func() {
		ui.Text(c, req.DisplayName+"（"+kind+"）").FontSize(15).Bold()
		a.sas(c, p, req.SASCode)
		theme.Technical(ui.Text(c, fmt.Sprintf("%ds", seconds))).FontSize(12).TextColor(p.TextSecondary).AlignSelf(ui.Center)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			components.Button(c, p, "拒绝", false, false, reject).Disabled(a.responding)
			components.Button(c, p, "确认配对", true, false, func() { a.respondPair(req, true) }).Disabled(a.responding || seconds == 0)
		})
	})
}

func (a *App) sas(c *ui.Context, p theme.Palette, code string) {
	ui.Row(c).Height(48).Gap(10).Radius(14).Background(p.AccentSoft).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		ui.Text(c, "安全核对码").FontSize(12).TextColor(p.TextSecondary)
		theme.Technical(ui.Text(c, code)).FontSize(25).Bold()
	})
}

func (a *App) respondPair(req pairing.IncomingRequest, accept bool) {
	if a.responding || a.engine == nil {
		return
	}
	a.responding = true
	a.work("处理配对请求", func() error {
		err := a.engine.RespondPairRequest(req.RequestID, accept)
		a.post(func() {
			a.syncPair()
			if err == nil && accept {
				if a.deviceInfo == nil {
					a.deviceInfo = make(map[string]storage.Device)
				}
				a.deviceInfo[req.DeviceID] = storage.Device{DeviceID: req.DeviceID, DisplayName: req.DisplayName, DeviceType: req.DeviceType}
				a.closeSheet()
				a.closeModal()
				a.preview.Close()
				a.openChat(req.DeviceID, "")
				a.refresh()
			}
		})
		return err
	})
}

func pairError(err error) string {
	switch {
	case errors.Is(err, pairing.ErrAuthentication):
		return "配对验证失败，请核对对方当前的配对码"
	case errors.Is(err, pairing.ErrPairBusy):
		return "对方正在处理另一条配对请求"
	case errors.Is(err, pairing.ErrPairCooldown), errors.Is(err, pairing.ErrPairRejected):
		return "对方已拒绝配对请求"
	case errors.Is(err, pairing.ErrPairTimeout):
		return "对方未在规定时间内确认配对"
	default:
		return err.Error()
	}
}
