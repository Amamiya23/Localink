package desktop

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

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
	selected   string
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
	a.nearby = a.engine.NearbyPeers()
	a.loadPair(a.engine.StartPairingSession, true)
}

func (a *App) closePair() {
	if a.pair == nil {
		return
	}
	a.cancelPairOperation()
	a.pair, a.modal = nil, nil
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
	}
	a.do("刷新附近设备", a.engine.TriggerProbe)
}

func (a *App) diagnostics(kind components.Diagnostic, retry func()) {
	a.modal = func(c *ui.Context) {
		p := theme.Resolve(setting[string](a.settings, "ui.theme"), c.Theme().Dark)
		close := func() { a.modal = nil }
		components.DiagnosticModal(c, p, kind, close, func() {
			close()
			retry()
		})
	}
}

func (a *App) pairView(c *ui.Context, p theme.Palette) {
	v := a.pair
	if !v.session.ExpiresAt.IsZero() && v.until.IsZero() {
		v.until = c.Now().Add(time.Duration(v.session.RemainingSeconds) * time.Second)
	}
	left := v.until.Sub(c.Now())
	if left > 0 && a.modal == nil && a.incoming == nil {
		c.After((left-1)%time.Second + 1)
	}
	seconds := int((max(0, left) + time.Second - 1) / time.Second)
	close := func() {
		if a.modal == nil && a.incoming == nil {
			a.closePair()
		}
	}
	components.Modal(c, p, "添加设备", 460, close, func() {
		ui.Column(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
			ui.Row(c).Height(28).Gap(6).AlignItems(ui.Center).Children(func() {
				pairSectionLabel(c, p, "附近设备").Grow(1)
				ui.Text(c, pairScanStatus(c, v)).FontSize(theme.MetadataSize).TextColor(p.TextSecondary)
				components.IconButton(c, p, components.Refresh, 28, "刷新附近设备", false, false, a.probe)
			})
			a.nearbyList(c, p, v)
			if op := v.operation; op != nil && op.name != "" {
				a.pairWaitingCard(c, p, op)
			}
		})
		ui.Column(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
			pairSectionLabel(c, p, "扫码或输入验证码配对")
			ui.Row(c).Padding(10).Gap(10).AlignItems(ui.Center).Radius(12).
				Background(p.BGSidebar).Border(1, p.Divider).Children(func() {
				const qrSize, qrPadding = 144, 6
				ui.Column(c).Size(qrSize, qrSize).Padding(qrPadding).Shrink(0).Radius(9).Clip().
					AlignItems(ui.Center).Justify(ui.Center).Background(p.Paper).Label("本机配对二维码").Children(func() {
					switch {
					case seconds > 0 && v.qr != nil:
						ui.Image(c, v.qr).Size(qrSize-2*qrPadding, qrSize-2*qrPadding).Fit(ui.Contain)
					case v.session.ExpiresAt.IsZero():
						ui.Text(c, "二维码不可用").FontSize(13).TextColor(theme.Resolve(theme.Light, false).TextSecondary)
					default:
						ui.Text(c, "二维码已过期").FontSize(13).TextColor(theme.Resolve(theme.Light, false).TextSecondary)
					}
				})
				a.pairCodeControls(c, p, v, seconds)
			})
		})
		if v.err != nil {
			ui.Text(c.Key("pair-error"), pairingError(v.err)).FontSize(13).TextColor(p.RedText)
		}
		components.ToolButton(c, p, components.Info, "AP 隔离与防火墙排障", func() {
			a.diagnostics(components.DiscoveryHelp, a.probe)
		}).AlignSelf(ui.Start).Height(28)
	})
}

func pairSectionLabel(c *ui.Context, p theme.Palette, label string) ui.Element {
	return ui.Text(c, label).FontSize(13).FontWeight(600).TextColor(p.TextSecondary)
}

func pairScanStatus(c *ui.Context, v *pairingView) string {
	if v.scanning {
		if v.scanUntil.IsZero() {
			v.scanUntil = c.Now().Add(600 * time.Millisecond)
		}
		if left := v.scanUntil.Sub(c.Now()); left > 0 {
			c.After(left)
			return "扫描中…"
		}
		v.scanning = false
	}
	return "扫描完成"
}

func (a *App) pairWaitingCard(c *ui.Context, p theme.Palette, op *pairOperation) {
	ui.Row(c).Padding(8, 10).Gap(8).AlignItems(ui.Center).Radius(9).Background(p.AccentSoft).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, "正在等待 "+op.name+" 确认配对…").MinWidth(0).SingleLine().Ellipsis("…").FontSize(14).FontWeight(600)
			if op.sas != "" {
				pairSASLabel(c, p, op.sas)
			}
		})
		components.Button(c, p, "取消", false, false, a.cancelPairOperation)
	})
}

func (a *App) pairCodeControls(c *ui.Context, p theme.Palette, v *pairingView, seconds int) {
	code := v.session.Code
	if seconds == 0 {
		code = ""
	}
	ui.Column(c).Grow(1).MinWidth(0).Gap(6).AlignItems(ui.Stretch).Children(func() {
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			pairSectionLabel(c, p, "本机配对码").Shrink(0)
			digits := code
			if digits == "" {
				digits = "—"
			}
			theme.Technical(ui.Text(c, digits)).FontSize(23).FontWeight(700).Shrink(0)
			components.IconButton(c, p, components.Copy, 26, "复制本机配对码", false, false, func() {
				a.copyText(code)
			}).Disabled(code == "")
			ui.Spacer(c)
			if seconds > 0 {
				theme.Technical(ui.Text(c, fmt.Sprintf("%ds", seconds))).FontSize(theme.MetadataSize).TextColor(p.TextSecondary)
			}
			components.IconButton(c, p, components.Refresh, 26, "刷新配对码", false, false, a.refreshPair)
		})
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			theme.Technical(ui.TextInput(c, &v.input)).Grow(1).MinWidth(0).Height(34).
				FontSize(theme.ControlSize).Padding(0, 8).Radius(7).Background(p.BGSurface).Border(1, p.BorderSubtle).
				Placeholder("输入对方 4 位配对码").Label("对方配对码或配对链接").OnSubmit(a.connect)
			label := "配对"
			if v.operation != nil && v.operation.name == "" {
				label = "配对中…"
			}
			components.Button(c, p, label, true, false, a.connect).Height(34).Radius(7).
				Disabled(v.operation != nil || strings.TrimSpace(v.input) == "")
		})
		components.ToolButton(c, p, components.ChevronDown, "局域网未发现？手动输入 IP", func() {
			v.manualOpen = !v.manualOpen
		}).AlignSelf(ui.Start).Height(28).Padding(0, 4).Selected(v.manualOpen)
		if v.manualOpen {
			theme.Technical(ui.TextInput(c.Key("manual-address"), &v.manualAddr)).FillWidth().MinWidth(0).Height(33).
				FontSize(theme.ControlSize).Padding(0, 8).Radius(7).Background(p.BGSurface).Border(1, p.BorderSubtle).
				Placeholder("对方 IP（如 192.168.1.105）").Label("对方 IP").OnSubmit(a.connect).
				Transition(components.RevealTransition)
		}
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

func (a *App) nearbyList(c *ui.Context, p theme.Palette, v *pairingView) {
	count := 0
	scroll := ui.Scroll(c).MaxHeight(108).MinHeight(36).Radius(12).Clip().Background(p.BGSidebar).Border(1, p.Divider)
	scroll.Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Stretch).Children(func() {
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
					ui.Box(c).FillWidth().Height(1).Shrink(0).Background(p.Divider)
				}
				count++
				row := c.Key(ad.DeviceID)
				ui.Row(row).Height(52).Shrink(0).Padding(0, 8).Gap(8).AlignItems(ui.Center).Children(func() {
					icon := components.DeviceIcon(ad.DeviceType)
					if strings.Contains(strings.ToLower(ad.DisplayName), "macbook") {
						icon = components.Laptop
					}
					selected := v.selected == ad.DeviceID
					selectTarget := ui.ButtonBase(row.Key("target")).Grow(1).MinWidth(0).Height(42).Padding(0, 6).
						Gap(8).Radius(7).Justify(ui.Start).AlignItems(ui.Center).FocusRingColor(p.BlueFocus).
						Label("选择 " + ad.DisplayName + " 作为配对码目标").Selected(selected).Disabled(v.operation != nil).
						OnClick(func() {
							if selected {
								v.selected, v.target = "", netip.AddrPort{}
							} else {
								v.selected, v.target = ad.DeviceID, target
							}
						})
					bg, hover := ui.Transparent, p.BGHover
					if selected {
						bg, hover = p.BGActive, p.BorderSubtle
					}
					components.ControlFeedback(selectTarget, bg, hover, p.BorderStrong, false, .97).Children(func() {
						components.Icon(c, icon, 16, p.TextSecondary)
						ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
							ui.Text(c, ad.DisplayName).MinWidth(0).SingleLine().Ellipsis("…").FontSize(14).FontWeight(600)
							theme.Technical(ui.Text(c, target.Addr().String())).MinWidth(0).SingleLine().Ellipsis("…").
								FontSize(theme.MetadataSize).TextColor(p.TextSecondary)
						})
						if ad.Pairable {
							components.StateBadge(c, p, components.Neutral, "可输码")
						}
					})
					components.Button(row.Key("request"), p, "配对", true, false, func() { a.requestPair(ad) }).
						Label("配对 " + ad.DisplayName).Radius(7).Disabled(v.operation != nil)
				})
			}
			if count == 0 {
				ui.Text(c, "暂无附近设备").Padding(11, 14).FontSize(13).TextColor(p.TextSecondary)
			}
		})
	})
}
