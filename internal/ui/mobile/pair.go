package mobile

import (
	"context"
	"errors"

	"net"
	"net/netip"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/camera"
	s "github.com/egoist/mygo/style"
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
	defer a.invalidate()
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
	a.pairCode.Set("")
	a.manual.Set("")
	a.pairTarget = ""
	a.showManual, a.pairErr = false, nil
	if a.engine != nil {
		a.engine.ClosePairingSession()
	}
}

func (a *App) cancelPair() {
	if a.pairOp != nil {
		a.pairOp.cancel()
		a.pairOp = nil
		a.invalidate()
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
	input, manual := a.pairCode.Peek(), ""
	if a.showManual {
		manual = a.manual.Peek()
	}
	var selected netip.AddrPort
	for _, d := range a.nearby {
		if d.DeviceID == a.pairTarget && len(d.CandidateIPs) > 0 {
			selected, _ = netip.ParseAddrPort(net.JoinHostPort(d.CandidateIPs[0], strconv.Itoa(d.Port)))
			break
		}
	}
	a.runPair("配对码验证", func(ctx context.Context, _ func(string)) (storage.Device, error) {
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
	a.invalidate()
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
		a.invalidate()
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
		a.invalidate()
	}
}

func (a *App) addDevice(p theme.Palette) {
	safe := ui.Current().SafeArea()
	ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.ScrollView().Scrollbars(false).TrackScroll(a.pageScroll).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(
				s.Width(s.Fill), s.Gap(13), s.Align(s.Stretch),
				s.Dynamic(func() s.Attr {
					return s.Padding(contentTopInset(safe.Get().Top, mobileHeaderHeight), 0, 0, 0)
				}),
			).Children(func() {
				ui.Dynamic(func() {
					a.revision.Get()
					a.nearbyList(p)
					if a.camera != nil {
						ui.WebView(a.camera).Style(s.Height(206), s.Width(s.Fill), s.Radius(24), s.Overflow(s.Clip)).Label("相机扫码预览")
						components.Button(p, "关闭相机", false, false, a.closeCamera).Style(s.AlignSelf(s.Center))
					} else {
						a.scannerPlaceholder(p)
					}
					if op := a.pairOp; op != nil {
						surface(p, "等待配对", func() {
							ui.Text("等待 "+op.name).Style(s.FontSize(theme.BodySize), s.FontWeight(s.Bold))
							if op.sas != "" {
								a.sas(p, op.sas)
							}
							components.Button(p, "取消", false, false, a.cancelPair).Style(s.AlignSelf(s.End))
						})
					}
				})
				a.codePair(p)
				ui.Dynamic(func() {
					a.revision.Get()
					if a.pairErr != nil {
						ui.Text(pairError(a.pairErr)).Style(s.FontSize(theme.ControlSize), s.TextColor(p.RedText))
					}
				})
				components.Button(p, "找不到设备？", false, false, func() {
					a.modal = func() {
						components.DiscoveryModal(a.palette(), a.closeModal, func() {
							a.closeModal()
							a.probe()
						}, func() {
							a.showManual, a.pairTarget = true, ""
							a.closeModal()
							a.invalidate()
						})
					}
					a.updateDialog()
				}).Style(s.AlignSelf(s.Start))
			})
		})
		a.mobileStatusScrim(p, a.pageScroll, func() float32 { return mobileHeaderHeight })
		topLayer(func() {
			a.header(p, "添加设备", "", func() { a.navigate(a.returnTab) }, func() {
				components.Button(p, "我的二维码", false, false, func() {
					a.closeCamera()
					a.navigate(qrScreen)
				})
			})
		})
	})
}

func (a *App) canScanQR() bool {
	return runtime.GOOS == "android" || runtime.GOOS == "ios" || a.bridge != nil && a.bridge.SupportsCameraQR()
}

func (a *App) scannerPlaceholder(p theme.Palette) {
	ui.Column().Style(s.Gap(8), s.Align(s.Stretch)).Label("扫码框").Children(func() {
		if a.canScanQR() {
			components.Button(p, "打开相机扫码", true, false, a.scanQR)
		} else {
			components.Button(p, "粘贴配对链接", false, false, a.pastePairLink)
		}
	})
}

func (a *App) probe() {
	if a.engine != nil {
		a.work("刷新附近设备", a.engine.TriggerProbe)
	}
}

func (a *App) nearbyList(p theme.Palette) {
	ui.Row().Style(s.Align(s.Center)).Children(func() {
		sectionTitle(p, "附近设备").Style(s.Grow(1))
		components.IconButton(p, components.Refresh, 32, "刷新附近设备", false, false, a.probe)
	})
	surface(p, "附近设备列表", func() {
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
			ui.Row().Key(ad.DeviceID).Style(s.Width(s.Fill), s.Gap(9), s.MinHeight(42), s.Align(s.Center)).Children(func() {
				components.Icon(components.DeviceIcon(ad.DeviceType), 21, p.TextSecondary)
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).OnClick(func() {
					a.pairTarget, a.showManual = ad.DeviceID, false
					a.invalidate()
				}).Label("选择 " + name + " 为配对码目标").Children(func() {
					ui.Text(name).Style(s.SingleLine(true), s.Ellipsis("…"), s.FontSize(theme.BodySize), s.FontWeight(s.Bold))
					if a.pairTarget == ad.DeviceID {
						ui.Text("已选择").Style(s.FontSize(11), s.TextColor(p.BlueText))
					}
				})
				components.Button(p, "配对", true, false, func() {
					a.runPair(name+" 确认", func(ctx context.Context, sas func(string)) (storage.Device, error) {
						return a.engine.RequestPair(ctx, ad, sas)
					})
				}).Disabled(a.pairOp != nil)
			})
		}
		if count == 0 {
			ui.Text("暂无附近设备").Style(s.FontSize(theme.ControlSize), s.TextColor(p.TextSecondary))
		}
	})
}

func (a *App) codePair(p theme.Palette) {
	open := ui.NewSignal(false)
	surface(p, "配对码", func() {
		ui.Dynamic(func() { a.revision.Get(); a.codeRow(p) })
		ui.DynamicOn(func() bool {
			a.revision.Get()
			return open.Get() || a.showManual || a.pairTarget != ""
		}, func(expanded bool) {
			if !expanded {
				components.Button(p, "输入对方配对码", false, false, func() { open.Set(true) })
				return
			}
			ui.Show(func() bool { a.revision.Get(); return a.showManual }, func() {
				ui.TextInput(a.manual).Placeholder("对方 IP 或 IP:端口").OnSubmit(a.pairByCode).Style(components.Field(p), s.Height(39), s.Width(s.Fill)).Label("对方 IP 和端口")
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.TextInput(a.pairCode).
					Placeholder("输入对方 4 位配对码").OnSubmit(a.pairByCode).Style(components.Field(p), s.Height(40), s.Grow(1), s.MinWidth(0)).
					Label("对方配对码")
				components.Button(p, "配对", true, false, a.pairByCode).
					Disabled(func() bool { a.revision.Get(); return a.pairOp != nil || strings.TrimSpace(a.pairCode.Get()) == "" })
			})
			ui.Row().Style(s.Gap(8)).Children(func() {
				if a.canScanQR() {
					components.Button(p, "粘贴配对链接", false, false, a.pastePairLink)
				}
				components.Button(p, "收起", false, false, func() {
					a.showManual, a.pairTarget = false, ""
					open.Set(false)
					a.invalidate()
				})
			})
		})
	})
}

func countdown(expiry time.Time) int {
	c := ui.Current()
	left := expiry.Sub(c.Now())
	if left <= 0 {
		return 0
	}
	tick := ui.NewSignal(false)
	tick.Get()
	ui.OnCleanup(c.After((left-1)%time.Second+1, func() { tick.Set(true) }))
	return int((left + time.Second - 1) / time.Second)
}

func (a *App) codeRow(p theme.Palette) {
	seconds := countdown(a.session.ExpiresAt)
	code := a.session.Code
	if seconds == 0 {
		code = "— — — —"
	}
	ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text("本机配对码").Style(s.FontSize(theme.ControlSize), s.TextColor(p.TextSecondary))
			theme.Technical(ui.Text(code)).Style(s.FontSize(33), s.FontWeight(s.Bold)).Label("本机 4 位配对码")
		})
		theme.Technical(ui.Textf("%ds", seconds)).Style(s.FontSize(12)).Style(s.TextColor(p.TextSecondary))
		components.IconButton(p, components.Copy, 36, "复制本机配对码", true, false, func() { a.copyText(code) }).
			Style(s.Radius(18)).Disabled(seconds == 0)
		components.IconButton(p, components.Refresh, 36, "刷新配对码", false, false, a.refreshPair)
	})
}

func (a *App) myQR(p theme.Palette) {
	c := ui.Current()
	safe := c.SafeArea()
	ui.Column().Style(
		s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Align(s.Stretch),
		s.Dynamic(func() s.Attr { return s.Padding(safe.Get().Top + mobileRootTop) }),
	).Children(func() {
		a.header(p, "我的二维码", "", func() { a.navigate(addScreen) }, nil)
		ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Gap(19), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			visible := a.qr != nil && c.Now().Before(a.session.ExpiresAt)
			ui.Column().Style(s.Width(244), s.Height(244), s.Align(s.Center), s.Justify(s.Center), s.Radius(24), s.Background(p.Paper)).
				Label("本机配对二维码").Children(func() {
				if visible {
					ui.Image(a.qr).Fit(ui.Contain).Style(s.Width(220), s.Height(220))
				} else {
					ui.Text("二维码已过期").Style(s.TextColor(theme.Resolve(theme.Light, false).TextSecondary))
				}
			})
			ui.Column().Style(s.Width(282), s.Padding(14), s.Radius(18), s.Background(p.BGSurface)).Children(func() { a.codeRow(p) })
			components.Button(p, "复制配对链接", false, false, func() { a.copyText(a.session.QRURI) }).Disabled(!visible)
		})
	})
}

func (a *App) updateDialog() { a.dialogRevision.Set(a.dialogRevision.Peek() + 1) }
func (a *App) closeModal()   { a.modal = nil; a.updateDialog() }

func (a *App) diagnostics(kind components.Diagnostic, retry func()) {
	defer a.updateDialog()
	a.modal = func() {
		components.DiagnosticModal(a.palette(), kind, a.closeModal, func() {
			a.closeModal()
			retry()
		})
	}
}

func (a *App) incomingPair(p theme.Palette) {
	req := *a.pairPending
	seconds := countdown(req.ExpiresAt)
	reject := func() { a.respondPair(req, false) }
	kind := "桌面端"
	if req.DeviceType == "mobile" {
		kind = "移动端"
	}
	components.Modal(p, "收到配对请求", 360, reject, func() {
		ui.Text(req.DisplayName+"（"+kind+"）").Style(s.FontSize(theme.GroupSize), s.FontWeight(s.Bold))
		a.sas(p, req.SASCode)
		theme.Technical(ui.Textf("%ds", seconds)).Style(s.FontSize(12)).Style(s.TextColor(p.TextSecondary)).Style(s.AlignSelf(s.Center))
		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			components.Button(p, "拒绝", false, false, reject).Disabled(a.responding)
			components.Button(p, "确认配对", true, false, func() { a.respondPair(req, true) }).Disabled(a.responding || seconds == 0)
		})
	})
}

func (a *App) sas(p theme.Palette, code string) {
	ui.Row().Style(s.Height(48), s.Gap(10), s.Radius(14), s.Background(p.AccentSoft), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Text("安全核对码").Style(s.FontSize(12), s.TextColor(p.TextSecondary))
		theme.Technical(ui.Text(code)).Style(s.FontSize(25), s.FontWeight(s.Bold))
	})
}

func (a *App) respondPair(req pairing.IncomingRequest, accept bool) {
	if a.responding || a.engine == nil {
		return
	}
	a.responding = true
	a.invalidate()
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
