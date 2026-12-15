package desktop

import (
	"context"
	"errors"

	"net/netip"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/discovery"
	"localink/internal/core/pairing"
	"localink/internal/core/storage"
	"localink/internal/core/transport"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

type pairingView struct {
	session    pairing.Session
	qr         *ui.Bitmap
	input      string
	manualAddr string
	manualOpen bool
	codeOpen   bool
	selected   string
	pairedID   string
	target     netip.AddrPort
	until      time.Time
	scanning   bool
	scanUntil  time.Time
	operation  *pairOperation
	err        error
	revision   uint64
}

type pairOperation struct {
	cancel context.CancelFunc
	name   string
	sas    string
}

func (a *App) openPair() {
	if a.pair != nil {
		return
	}
	a.modal = nil
	a.pair = &pairingView{scanning: true}
	a.invalidate()
	a.nearby = a.engine.NearbyPeers()
	a.loadPair(a.engine.StartPairingSession, true)
}

func (a *App) closePair() {
	if a.pair == nil {
		return
	}
	a.cancelPairOperation()
	a.pair, a.modal = nil, nil
	a.invalidate()
	a.queuePair(a.engine.ClosePairingSession)
}

func (a *App) syncPair() {
	if a.pair != nil {
		a.loadPair(a.engine.PairingSession, false)
	}
}

// Keep start, refresh and close in order while keeping multicast I/O off the
// UI thread. Only the modal which requested a session can publish its result.
func (a *App) queuePair(work func()) {
	previous := a.pairWork
	done := make(chan struct{})
	a.pairWork = done
	a.run(func() {
		defer close(done)
		if previous != nil {
			select {
			case <-previous:
			case <-a.ctx.Done():
				return
			}
		}
		if a.ctx.Err() == nil {
			work()
		}
	})
}

func (a *App) loadPair(fetch func() (pairing.Session, error), report bool) {
	view := a.pair
	view.revision++
	revision := view.revision
	oldURI := view.session.QRURI
	a.queuePair(func() {
		session, err := fetch()
		var qr *ui.Bitmap
		if err == nil && session.QRURI != oldURI && len(session.QRPNG) > 0 {
			qr, _ = ui.DecodeBitmap(session.QRPNG)
		}
		a.main(func() {
			if a.pair != view || view.revision != revision {
				return
			}
			if report {
				view.err = err
			}
			if err == nil {
				if view.session.QRURI != session.QRURI {
					view.qr = qr
				}
				if !view.session.ExpiresAt.Equal(session.ExpiresAt) {
					view.until = time.Time{}
				}
				view.session = session
			}
			a.invalidate()
		})
	})
}

func (a *App) refreshPair() {
	a.loadPair(a.engine.RefreshPairingSession, true)
}

func (a *App) connect() {
	v := a.pair
	value := strings.TrimSpace(v.input)
	if value == "" {
		return
	}
	manualAddr, target := "", v.target
	if v.manualOpen {
		manualAddr = v.manualAddr
	}
	a.runPairing("", func(ctx context.Context, _ func(string)) (storage.Device, error) {
		return a.engine.PairByCode(ctx, value, manualAddr, target)
	})
}

func (a *App) requestPair(ad discovery.Advertisement) {
	a.runPairing(ad.DisplayName, func(ctx context.Context, onSAS func(string)) (storage.Device, error) {
		return a.engine.RequestPair(ctx, ad, onSAS)
	})
}

func (a *App) runPairing(name string, execute func(context.Context, func(string)) (storage.Device, error)) {
	v := a.pair
	if v == nil || v.operation != nil {
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	op := &pairOperation{cancel: cancel, name: name}
	v.operation, v.err = op, nil
	a.run(func() {
		defer cancel()
		d, err := execute(ctx, func(sas string) {
			a.main(func() {
				if a.pair == v && v.operation == op {
					op.sas = sas
					a.invalidate()
				}
			})
		})
		a.main(func() {
			if a.pair != v || v.operation != op {
				return
			}
			v.operation = nil
			retry := func() { a.runPairing(name, execute) }
			switch {
			case err == nil:
				a.openPairedChat(d)
			case errors.Is(err, transport.ErrAllTimeout):
				a.diagnostics(components.AllTimeout, retry)
			case errors.Is(err, transport.ErrConnRefused):
				a.diagnostics(components.ConnectionRefused, retry)
			case name != "" && errors.Is(err, pairing.ErrAuthentication):
				v.err = errors.New("对方当前无法接收配对请求")
			default:
				v.err = err
			}
			a.invalidate()
		})
	})
	a.invalidate()
}

func (a *App) cancelPairOperation() {
	if a.pair != nil && a.pair.operation != nil {
		a.pair.operation.cancel()
		a.pair.operation = nil
		a.invalidate()
	}
}

func (a *App) openPairedChat(d storage.Device) {
	a.closePair()
	a.modal = nil
	a.preview.Close()
	if a.device(d.DeviceID).DeviceID == "" {
		a.devices = append(a.devices, device{Device: d})
	}
	a.navigate(d.DeviceID, "")
}

func (a *App) probe() {
	if a.pair != nil {
		a.pair.scanning, a.pair.scanUntil = true, time.Time{}
		a.invalidate()
	}
	a.do("刷新附近设备", a.engine.TriggerProbe)
}

func (a *App) diagnostics(kind components.Diagnostic, retry func()) {
	defer a.invalidate()
	a.modal = func() {
		c := ui.Current()
		p := theme.Resolve(setting[string](a.settings, "ui.theme"), c.Theme().Dark)
		close := a.closeModal
		components.DiagnosticModal(p, kind, close, func() {
			close()
			retry()
		})
	}
}

func countdown(until time.Time) *ui.Signal[int] {
	c := ui.Current()
	seconds := ui.NewSignal(0)
	var tick, cancel func()
	tick = func() {
		left := until.Sub(c.Now())
		seconds.Set(int((max(0, left) + time.Second - 1) / time.Second))
		if left > 0 {
			cancel = c.After((left-1)%time.Second+1, tick)
		}
	}
	tick()
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	return seconds
}

func (a *App) pairView(p theme.Palette, v *pairingView) {
	close := func() {
		if a.modal == nil && a.incoming == nil {
			a.closePair()
		}
	}
	body := func() {
		a.changed.Get()
		if !v.session.ExpiresAt.IsZero() && v.until.IsZero() {
			v.until = ui.Current().Now().Add(time.Duration(v.session.RemainingSeconds) * time.Second)
		}
		seconds := countdown(v.until)
		ui.Column().Style(s.Gap(8), s.Align(s.Stretch)).Children(func() {
			ui.Row().Style(s.Height(28), s.Gap(6), s.Align(s.Center)).Children(func() {
				pairSectionLabel(p, "附近设备").Style(s.Grow(1))
				ui.Dynamic(func() { ui.Text(pairScanStatus(v)).Style(s.FontSize(theme.MetadataSize), s.TextColor(p.TextSecondary)) })
				components.IconButton(p, components.Refresh, 28, "刷新附近设备", false, false, a.probe)
			})
			a.nearbyList(p, v)
			if op := v.operation; op != nil && op.name != "" {
				a.pairWaitingCard(p, op)
			}
		})
		ui.Column().Style(s.Gap(8), s.Align(s.Stretch)).Children(func() {
			pairSectionLabel(p, "使用手机扫码配对")
			ui.Row().Style(s.Padding(10), s.Gap(10), s.Align(s.Center), s.Radius(12), s.Background(p.BGSidebar), s.BorderWidth(1), s.BorderColor(p.Divider)).Children(func() {
				const qrSize, qrPadding = 144, 6
				ui.Column().Style(s.Width(qrSize), s.Height(qrSize), s.Padding(qrPadding), s.NoShrink(true), s.Radius(9), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center), s.Background(p.Paper)).Label("本机配对二维码").Children(func() {
					ui.DynamicOn(func() bool { return seconds.Get() > 0 }, func(valid bool) {
						switch {
						case valid && v.qr != nil:
							ui.Image(v.qr).Fit(ui.Contain).Style(s.Width(qrSize-2*qrPadding), s.Height(qrSize-2*qrPadding))
						case v.session.ExpiresAt.IsZero():
							ui.Text("二维码不可用").Style(s.FontSize(theme.ControlSize), s.TextColor(theme.Resolve(theme.Light, false).TextSecondary))
						default:
							ui.Text("二维码已过期").Style(s.FontSize(theme.ControlSize), s.TextColor(theme.Resolve(theme.Light, false).TextSecondary))
						}
					})
				})
				a.pairCodeControls(p, v, seconds)
			})
		})
		if v.err != nil {
			ui.Text(pairingError(v.err)).Key("pair-error").Style(s.FontSize(theme.ControlSize), s.TextColor(p.RedText))
		}
		components.ToolButton(p, components.Info, "找不到设备？", func() {
			a.modal = func() {
				components.DiscoveryModal(p, a.closeModal, func() {
					a.closeModal()
					a.probe()
				}, func() {
					v.codeOpen, v.manualOpen = true, true
					v.selected, v.target = "", netip.AddrPort{}
					a.closeModal()
				})
			}
			a.invalidate()
		}).Style(s.AlignSelf(s.Start), s.Height(28))
	}
	components.Modal(p, "添加设备", 460, close, func() { ui.Dynamic(body) })
}

func pairSectionLabel(p theme.Palette, label string) ui.Element {
	return ui.Text(label).Style(s.FontSize(theme.ControlSize), s.FontWeight(600), s.TextColor(p.TextSecondary))
}

func pairScanStatus(v *pairingView) string {
	c := ui.Current()
	if v.scanning {
		if v.scanUntil.IsZero() {
			v.scanUntil = c.Now().Add(600 * time.Millisecond)
		}
		if left := v.scanUntil.Sub(c.Now()); left > 0 {
			done := ui.NewSignal(false)
			done.Get()
			ui.OnCleanup(c.After(left, func() { done.Set(true) }))
			return "扫描中…"
		}
		v.scanning = false
	}
	return "扫描完成"
}

func (a *App) pairWaitingCard(p theme.Palette, op *pairOperation) {
	ui.Row().Style(s.Padding(8, 10), s.Gap(8), s.Align(s.Center), s.Radius(9), s.Background(p.AccentSoft)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Text("正在等待 "+op.name+" 确认配对…").Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(theme.BodySize), s.FontWeight(600))
			if op.sas != "" {
				pairSASLabel(p, op.sas)
			}
		})
		components.Button(p, "取消", false, false, a.cancelPairOperation)
	})
}

func (a *App) pairCodeControls(p theme.Palette, v *pairingView, seconds *ui.Signal[int]) {
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6), s.Align(s.Stretch)).Children(func() {
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			ui.Dynamic(func() {
				code := v.session.Code
				if seconds.Get() == 0 {
					code = ""
				}
				pairSectionLabel(p, "本机配对码").Style(s.NoShrink(true))
				digits := code
				if digits == "" {
					digits = "—"
				}
				theme.Technical(ui.Text(digits)).Style(s.FontSize(23), s.FontWeight(700), s.NoShrink(true))
				components.IconButton(p, components.Copy, 26, "复制本机配对码", false, false, func() {
					a.copyText(code)
				}).Disabled(code == "")
				ui.Spacer()
				if seconds.Get() > 0 {
					theme.Technical(ui.Textf("%ds", seconds.Get())).Style(s.FontSize(theme.MetadataSize), s.TextColor(p.TextSecondary))
				}
				components.IconButton(p, components.Refresh, 26, "刷新配对码", false, false, a.refreshPair)
			})
		})
		if !v.codeOpen {
			components.ToolButton(p, components.ChevronDown, "输入对方配对码", func() {
				v.codeOpen = true
				a.invalidate()
			}).Style(s.AlignSelf(s.Start))
			return
		}
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			input := ui.NewSignal(v.input)
			theme.Technical(ui.TextInput(input).OnChange(func() { v.input = input.Peek() }).OnSubmit(a.connect).Placeholder("输入对方 4 位配对码").Label("对方配对码或配对链接")).Style(s.Grow(1), s.MinWidth(0), s.Height(34), s.FontSize(theme.ControlSize), components.Field(p))
			label := "配对"
			if v.operation != nil && v.operation.name == "" {
				label = "配对中…"
			}
			components.Button(p, label, true, false, a.connect).Style(s.Height(34), s.Radius(7)).
				Disabled(func() bool { return v.operation != nil || strings.TrimSpace(input.Get()) == "" })
		})
		if v.manualOpen {
			addr := ui.NewSignal(v.manualAddr)
			theme.Technical(ui.TextInput(addr).OnChange(func() { v.manualAddr = addr.Peek() }).OnSubmit(a.connect).Placeholder("对方 IP（如 192.168.1.105）").Label("对方 IP")).Style(s.Width(s.Fill), s.MinWidth(0), s.Height(33), s.FontSize(theme.ControlSize), components.Field(p), components.RevealTransition)
		}
		label := "收起配对码输入"
		if v.manualOpen {
			label = "关闭手动输入"
		}
		components.ToolButton(p, components.Close, label, func() {
			v.manualOpen, v.codeOpen = false, false
			v.selected, v.target = "", netip.AddrPort{}
			a.invalidate()
		}).Style(s.AlignSelf(s.Start), s.Height(28), s.Padding(0, 4))
	})
}

func pairingError(err error) string {
	switch {
	case errors.Is(err, pairing.ErrAuthentication):
		return "配对验证失败，请核对对方当前的配对码。"
	case errors.Is(err, pairing.ErrPairBusy):
		return "对方正在处理另一条配对请求，请稍后重试。"
	case errors.Is(err, pairing.ErrPairCooldown):
		return "对方刚拒绝了配对请求，请稍后重试。"
	case errors.Is(err, pairing.ErrPairRejected):
		return "对方已拒绝配对请求。"
	case errors.Is(err, pairing.ErrPairTimeout):
		return "对方未在规定时间内确认配对。"
	default:
		return "无法配对 · " + err.Error()
	}
}

func (a *App) nearbyList(p theme.Palette, v *pairingView) {
	count := 0
	// Reserve two rows so discovery never shifts the QR code under the camera.
	const rowHeight = 52
	const listHeight = 2*rowHeight + 1 // includes the separator
	scroll := ui.ScrollView().Style(s.Height(listHeight+2), s.NoShrink(true), s.Radius(12), s.Overflow(s.Clip), s.Background(p.BGSidebar), s.BorderWidth(1), s.BorderColor(p.Divider)).ScrollbarInsets(s.Pad(4, 2, 4, 0))
	scroll.Children(func() {
		group := ui.Column().Style(s.Width(s.Fill), s.Align(s.Stretch))
		group.Children(func() {
			track := hoverTrack(group, p.BGHover, 42, 7)
			for _, ad := range a.nearby {
				trusted := false
				for _, d := range a.devices {
					trusted = trusted || ad.DeviceID == d.DeviceID || len(ad.DeviceID) == 16 && strings.HasPrefix(d.DeviceID, ad.DeviceID)
				}
				if trusted || ad.Port < 1 || ad.Port > 65535 {
					continue
				}
				var target netip.AddrPort
				for _, raw := range ad.CandidateIPs {
					ip, err := netip.ParseAddr(raw)
					if err == nil && ip.IsValid() && !ip.IsUnspecified() && !ip.IsMulticast() {
						target = netip.AddrPortFrom(ip, uint16(ad.Port))
						if ip.Is4() {
							break
						}
					}
				}
				if !target.IsValid() {
					continue
				}
				if count > 0 {
					ui.Box().Style(s.Width(s.Fill), s.Height(1), s.NoShrink(true), s.Background(p.Divider))
				}
				count++
				ui.Row().Key(ad.DeviceID).Style(s.Height(rowHeight), s.NoShrink(true), s.Padding(0, 8), s.Gap(8), s.Align(s.Center)).Children(func() {
					icon := components.DeviceIcon(ad.DeviceType)
					if strings.Contains(strings.ToLower(ad.DisplayName), "macbook") {
						icon = components.Laptop
					}
					selected := v.selected == ad.DeviceID
					selectTarget := ui.ButtonBase().Style(s.Grow(1), s.MinWidth(0), s.Height(42), s.Padding(0, 6), s.Gap(8), s.Radius(7), s.Justify(s.Start), s.Align(s.Center)).FocusRingColor(p.BlueFocus).
						Label("选择 " + ad.DisplayName + " 作为配对码目标").Selected(selected).Disabled(v.operation != nil).
						OnClick(func() {
							if selected {
								v.selected, v.target = "", netip.AddrPort{}
							} else {
								v.selected, v.target = ad.DeviceID, target
								v.codeOpen, v.manualOpen = true, false
							}
							a.invalidate()
						})
					if v.operation == nil {
						track(selectTarget)
					}
					bg, hover := s.Transparent, s.Transparent
					if selected {
						bg, hover = p.BGActive, p.BorderSubtle
					}
					components.ControlFeedback(selectTarget, bg, hover, p.BorderStrong, false, .97).Children(func() {
						components.Icon(icon, 16, p.TextSecondary)
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
							ui.Text(ad.DisplayName).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(theme.BodySize), s.FontWeight(600))
							if selected {
								theme.Technical(ui.Text(target.Addr().String())).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(theme.MetadataSize), s.TextColor(p.TextSecondary))
							}
						})
					})
					components.Button(p, "配对", true, false, func() { a.requestPair(ad) }).
						Label("配对 " + ad.DisplayName).Style(s.Radius(7)).Disabled(v.operation != nil)
				})
			}
			if count == 0 {
				ui.Box().Style(s.Height(listHeight), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
					ui.Text("暂无附近设备").Style(s.FontSize(theme.ControlSize), s.TextColor(p.TextSecondary))
				})
			}
		})
	})
}
