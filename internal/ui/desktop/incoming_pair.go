package desktop

import (
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/egoist/mygo"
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

func (a *App) incomingPairView(c *ui.Context, p theme.Palette) {
	v := a.incoming
	req := v.request
	left := req.ExpiresAt.Sub(c.Now())
	seconds := int((max(0, left) + time.Second - 1) / time.Second)
	kind := "桌面端"
	if req.DeviceType == "mobile" {
		kind = "移动端"
	}
	reject := func() { a.respondIncomingPair(v, false) }
	components.Modal(c, p, "配对请求", 400, reject, func() {
		ui.Text(c, req.DisplayName+"（"+kind+"）请求与本机建立信任连接").FontSize(14).LineHeight(1.4).TextColor(p.TextSecondary)
		ui.Row(c).AlignSelf(ui.Center).AlignItems(ui.Center).Height(46).Padding(0, 14).
			Radius(12).Background(p.AccentSoft).Children(func() { pairSASLabel(c, p, req.SASCode) })
		theme.Technical(ui.Text(c, fmt.Sprintf("%ds", seconds))).AlignSelf(ui.Center).FontSize(theme.MetadataSize).TextColor(p.TextSecondary)
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			components.Button(c, p, "拒绝", false, false, reject).Disabled(v.responding)
			components.Button(c, p, "确认配对", true, false, func() { a.respondIncomingPair(v, true) }).
				Disabled(v.responding || seconds == 0)
		})
	})
	if a.incoming == v && left > 0 {
		c.After((left-1)%time.Second + 1)
	}
}

func pairSASLabel(c *ui.Context, p theme.Palette, sas string) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		pairSectionLabel(c, p, "安全核对码")
		theme.Technical(ui.Text(c, sas)).FontSize(23).FontWeight(700)
	})
}
