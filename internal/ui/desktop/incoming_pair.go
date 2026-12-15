package desktop

import (
	"errors"

	"log"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/pairing"
	"localink/internal/core/storage"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

type incomingPair struct {
	request    pairing.IncomingRequest
	responding bool
}

func (a *App) syncIncomingPair() {
	req := a.engine.PendingPairRequest()
	if req == nil {
		if a.incoming != nil {
			a.incoming = nil
			a.invalidate()
		}
		return
	}
	if a.incoming != nil && a.incoming.request.RequestID == req.RequestID {
		return
	}
	a.incoming = &incomingPair{request: *req}
	if a.window != nil && (!a.window.IsVisible() || a.window.IsMinimized()) {
		n := mygo.NewNotification(mygo.NotificationOptions{
			ID: "localink-pair-request", Title: "配对请求", Body: req.DisplayName + " 请求与本机配对",
		})
		a.run(func() {
			if err := n.Show(); err != nil {
				log.Printf("Localink notification: %v", err)
			}
		})
		a.Show()
	}
	a.invalidate()
}

func (a *App) respondIncomingPair(v *incomingPair, accept bool) {
	if a.incoming != v || v.responding {
		return
	}
	v.responding = true
	a.invalidate()
	req := v.request
	a.run(func() {
		err := a.engine.RespondPairRequest(req.RequestID, accept)
		a.main(func() {
			if a.incoming == v {
				a.incoming = nil
			}
			if err == nil && accept {
				a.openPairedChat(storage.Device{DeviceID: req.DeviceID, DisplayName: req.DisplayName,
					DeviceType: req.DeviceType, TrustLevel: storage.TrustTrusted})
			} else if err != nil && !errors.Is(err, pairing.ErrPairNotPending) && !errors.Is(err, pairing.ErrPairTimeout) {
				a.fail("配对", err)
			}
			a.invalidate()
		})
	})
}

func (a *App) incomingPairView(p theme.Palette) {
	v := a.incoming
	req := v.request
	seconds := countdown(req.ExpiresAt)
	kind := "桌面端"
	if req.DeviceType == "mobile" {
		kind = "移动端"
	}
	reject := func() { a.respondIncomingPair(v, false) }
	components.Modal(p, "配对请求", 400, reject, func() {
		ui.Text(req.DisplayName+"（"+kind+"）请求与本机建立信任连接").Style(s.FontSize(theme.BodySize), s.LineHeight(1.4), s.TextColor(p.TextSecondary))
		ui.Row().Style(s.AlignSelf(s.Center), s.Align(s.Center), s.Height(46), s.Padding(0, 14), s.Radius(12), s.Background(p.AccentSoft)).Children(func() { pairSASLabel(p, req.SASCode) })
		theme.Technical(ui.Textf("%ds", seconds)).Style(s.AlignSelf(s.Center), s.FontSize(theme.MetadataSize), s.TextColor(p.TextSecondary))
		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			components.Button(p, "拒绝", false, false, reject).Disabled(v.responding)
			components.Button(p, "确认配对", true, false, func() { a.respondIncomingPair(v, true) }).
				Disabled(func() bool { return v.responding || seconds.Get() == 0 })
		})
	})
}

func pairSASLabel(p theme.Palette, sas string) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		pairSectionLabel(p, "安全核对码")
		theme.Technical(ui.Text(sas)).Style(s.FontSize(23), s.FontWeight(700))
	})
}
