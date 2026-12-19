// Package desktop binds the Localink engine to the native desktop window.
package desktop

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"localink/assets"
	"localink/internal/core/discovery"
	"localink/internal/core/engine"
	"localink/internal/core/storage"
	blob "localink/internal/core/transfer"
	"localink/internal/ui/components"
)

const (
	Name          = "Localink"
	allPage       = ""
	settingsPage  = "settings"
	frameInterval = 16 * time.Millisecond
)

// Packaged builds get their version from mygo.json.
func Version() string { return cmp.Or(mygo.App.Version(), "dev") }

type device struct {
	storage.Device
	online bool
	unread int64
}

type App struct {
	engine           *engine.Engine
	ctx              context.Context
	cancel           context.CancelFunc
	run              func(func())
	post             func(func())
	window           *mygo.Window
	showNotification func(mygo.NotificationOptions) error
	setButtonsTheme  func(mygo.ThemeSource)
	setVibrancy      func(mygo.Vibrancy)
	tray             *mygo.Tray
	trayID           string
	canLaunchAtLogin bool
	symbol           *ui.Bitmap
	identity         engine.DeviceIdentity
	settings         map[string]json.RawMessage
	stats            engine.StorageStats
	devices          []device
	nearby           []discovery.Advertisement
	active           components.Transfers
	failed           map[string]bool

	page             string
	feeds            map[string]*feedState
	drafts           map[string]*draft
	sends            []*sendBatch
	batchSeq         uint64
	batchedFiles     map[string]struct{}
	earlySentFiles   map[string]struct{}
	earlyAckedMsgs   map[string]struct{}
	settingsScroll   *ui.ScrollState
	changed          *ui.Signal[uint64]
	search           searchState
	pair             *pairingView
	incoming         *incomingPair
	pairWork         chan struct{}
	modal            func()
	storageOpen      bool
	modalBlur        bool
	preview          components.Lightbox
	previewFiles     []storage.Attachment
	previewPhoto     components.PhotoFrame
	previewKey       string
	photoDecode      sync.Mutex
	galleryCache     galleryCache
	toast            components.Toast
	update           appUpdate
	clipboardWrite   func(transfer.Data) error
	openPath         func(string) error
	devicesRevision  uint64
	devicesErr       error
	settingsRevision uint64
	settingsLoaded   uint64
}

func New(e *engine.Engine) *App {
	ctx, cancel := context.WithCancel(context.Background())
	symbol, _ := ui.DecodeBitmap(assets.SymbolPNG)
	return &App{
		changed: ui.NewSignal(uint64(0)), settingsScroll: ui.NewScrollState(),
		update: newAppUpdate(),
		engine: e, ctx: ctx, cancel: cancel, symbol: symbol, trayID: "localink", canLaunchAtLogin: true,
		run: func(fn func()) { go fn() }, post: func(fn func()) { mygo.RunOnMain(fn) },
		feeds: make(map[string]*feedState), drafts: make(map[string]*draft),
		batchedFiles: make(map[string]struct{}), earlySentFiles: make(map[string]struct{}), earlyAckedMsgs: make(map[string]struct{}),
		active: make(components.Transfers), failed: make(map[string]bool),
		clipboardWrite: func(data transfer.Data) error { return mygo.Clipboard.Write(data) },
		openPath:       mygo.Shell.OpenPath,
	}
}

func (a *App) Open(instanceID string) {
	a.showNotification = func(options mygo.NotificationOptions) error {
		return mygo.NewNotification(options).ShowContext(a.ctx)
	}
	if instanceID != "" {
		a.trayID = "localink-" + instanceID
		a.canLaunchAtLogin = false
	}
	events, unsubscribe := a.engine.Subscribe()
	a.identity, _ = a.engine.Identity()
	a.settings, _ = a.engine.Settings()
	go a.events(events, unsubscribe)
	material := a.sidebarMaterial().native
	a.syncMaterialTheme()
	initial := material
	// Windows needs a backdrop-capable surface even when starting in solid mode.
	if runtime.GOOS == "windows" && initial == mygo.VibrancyNone {
		initial = mygo.VibrancyMica
	}

	style := mygo.TitleBarHidden
	if runtime.GOOS == "darwin" {
		style = mygo.TitleBarHiddenInset
	}
	startHidden := mygo.App.WasOpenedAtLogin()
	a.window = mygo.NewWindow(mygo.WindowOptions{
		Hidden: startHidden,
		Title:  Name, Width: 960, Height: 700, MinWidth: 800, MinHeight: 580,
		TitleBarStyle: style, TitleBarHeight: titlebarHeight, Content: ui.View(a.view),
		Vibrancy:        initial,
		BackgroundColor: "light-dark(#fcfcfd, #111113)",
	})
	a.setVibrancy = a.window.SetVibrancy
	if initial != material {
		a.setVibrancy(material)
	}
	if runtime.GOOS == "windows" {
		a.setButtonsTheme = a.window.SetWindowButtonsTheme
		a.syncButtonsTheme()
	}
	a.window.OnFileDrop(func(e *mygo.FileDropEvent) { a.drop(e.Paths) })
	a.window.OnClose(func(e *mygo.CloseEvent) {
		if a.ctx.Err() != nil {
			return
		}
		e.PreventDefault()
		if a.tray != nil && setting[bool](a.settings, "desktop.close_to_tray") {
			a.closePair()
			a.window.Hide()
		} else {
			mygo.App.Quit()
		}
	})
	var err error
	a.tray, err = mygo.NewTray(mygo.TrayOptions{
		ID: a.trayID, Icon: assets.TrayMonoPNG, IconIsTemplate: true, ToolTip: Name, Menu: a.trayMenu(),
	})
	if err != nil {
		a.tray = nil
		log.Printf("Localink tray: %v", err)
		if startHidden {
			a.Show()
		}
	} else if runtime.GOOS == "windows" {
		a.tray.OnClick(a.Show)
	}
	a.refreshDevices()
	a.refreshFeed("")
	a.syncIncomingPair()
	a.startUpdateChecks()
}

func (a *App) Show() {
	if a.window == nil || a.ctx.Err() != nil {
		return
	}
	a.window.Show()
	if a.window.IsMinimized() {
		a.window.Restore()
	}
	a.window.Focus()
	if a.page != allPage && a.page != settingsPage && a.device(a.page).unread > 0 {
		a.read(a.page)
	}
}

func (a *App) Close() {
	a.cancel()
	if a.update.timer != nil {
		a.update.timer.Stop()
		a.update.offResume()
		a.update.timer = nil
	}
	a.cancelSearch()
	if a.tray != nil {
		a.tray.Destroy()
		a.tray = nil
	}
}

func (a *App) OpenURL(uri string) {
	if !strings.HasPrefix(uri, "localink://pair?") || a.ctx.Err() != nil {
		return
	}
	a.Show()
	a.openPair()
	a.pair.input = uri
	a.connect()
}

func (a *App) events(events <-chan engine.Event, unsubscribe func()) {
	defer unsubscribe()
	for {
		select {
		case <-a.ctx.Done():
			return
		case first, ok := <-events:
			if !ok {
				return
			}
			batch := []engine.Event{first}
			timer := time.NewTimer(frameInterval)
		collect:
			for {
				select {
				case <-a.ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
					break collect
				case ev := <-events:
					batch = append(batch, ev)
				}
			}
			a.main(func() { a.applyEvents(batch) })
		}
	}
}

func (a *App) applyEvents(events []engine.Event) {
	var devices, feed, settings, nearby, pairing, pairRequest, progress, sendEvents, safety, read bool
	for _, ev := range events {
		switch ev.Type {
		case engine.EventDevices, engine.EventOnline:
			devices = true
		case engine.EventNearby:
			nearby = a.pair != nil
		case engine.EventPairing:
			if v := a.pair; v != nil {
				// Outgoing and confirmed requests already navigate in their callbacks.
				if ev.PeerID != "" && v.operation == nil && a.incoming == nil {
					v.pairedID = ev.PeerID
					devices = true
				}
				pairing = v.pairedID == ""
			}
		case engine.EventPairRequest:
			pairRequest = true
		case engine.EventSettings:
			settings = true
		case engine.EventMessages:
			if body := strings.TrimSpace(ev.IncomingText); body != "" {
				a.notify(mygo.NotificationOptions{ID: "localink-text-" + ev.MsgID,
					Title: "收到新消息", Body: notificationPreview(body)})
			}
			devices = true
			if !a.deferFeedFor(ev) {
				feed = feed || a.page == allPage || a.page == ev.PeerID || ev.PeerID == ""
			}
			read = read || a.page != allPage && a.page == ev.PeerID && ev.MsgID != ""
		case engine.EventAttachment:
			if !a.deferFeedFor(ev) {
				feed = feed || a.page != settingsPage
			}
		case engine.EventDelivery:
			sendEvents = true
			if !a.deferFeedFor(ev) {
				feed = feed || a.page != settingsPage
			}
		case engine.EventTransferDone:
			if ev.Transfer.Direction == blob.Receive {
				a.failed[ev.AttID] = ev.Err != nil
				if ev.Transfer.Received && ev.Err == nil {
					a.notify(mygo.NotificationOptions{ID: "localink-received-" + ev.AttID,
						Title: "已接收文件", Body: ev.Transfer.FileName})
				}
			}
			progress, sendEvents = true, true
			if !a.deferFeedFor(ev) {
				feed = a.page != settingsPage
			}
		case engine.EventProgress:
			progress, sendEvents = true, true
		case engine.EventSafetyValve:
			safety, feed = true, a.page != settingsPage
		case engine.EventError:
			log.Printf("Localink engine: %v", ev.Err)
		}
	}
	if devices {
		a.refreshDevices()
	}
	if settings {
		a.refreshSettings()
	}
	if read && (a.window == nil || a.window.IsVisible() && !a.window.IsMinimized()) {
		a.read(a.page)
	}
	if feed {
		a.refreshFeed("")
	}
	if nearby {
		a.nearby = a.engine.NearbyPeers()
	}
	if pairing {
		a.syncPair()
	}
	if pairRequest {
		a.syncIncomingPair()
	}
	if progress {
		changed := a.active.Sync(a.engine.ActiveTransfers())
		progress = (changed || feed) && a.page != settingsPage && a.feedHasTransfer(events)
	}
	batchChanged := false
	if sendEvents {
		batchChanged = a.updateSendBatches(events)
	}
	if safety {
		const title = "部分文件未自动下载"
		a.toast.Show(title)
		a.notify(mygo.NotificationOptions{ID: "localink-disk-protection", Title: title,
			Body: "在会话中仍可手动下载文件。", Silent: true})
	}
	if nearby || progress || batchChanged || safety {
		a.invalidate()
	}
}

func notificationPreview(text string) string {
	remaining := 100
	for i := range text {
		if remaining == 0 {
			return text[:i] + "…"
		}
		remaining--
	}
	return text
}

func (a *App) notify(options mygo.NotificationOptions) {
	if a.showNotification == nil {
		return
	}
	a.run(func() {
		if err := a.showNotification(options); err != nil {
			log.Printf("Localink notification: %v", err)
		}
	})
}

func (a *App) feedHasTransfer(events []engine.Event) bool {
	list := a.feed()
	cards, state := list.cards, list.list
	if a.search.query != "" {
		cards, state = a.search.cards, a.search.list
	}
	if state == nil {
		return false
	}
	first, last := state.Visible()
	for i := max(0, first); i < min(len(cards), last); i++ {
		card := cards[i]
		for _, att := range card.files {
			if a.isBatchedFile(att.AttID) {
				continue
			}
			for _, ev := range events {
				if att.AttID == ev.AttID && (ev.Type == engine.EventProgress || ev.Type == engine.EventTransferDone) {
					return true
				}
			}
		}
	}
	return false
}

func (a *App) main(fn func()) {
	if a.ctx.Err() == nil {
		a.post(func() {
			if a.ctx.Err() == nil {
				fn()
			}
		})
	}
}

func (a *App) invalidate() {
	a.changed.Set(a.changed.Peek() + 1)
}

func (a *App) do(label string, fn func() error) {
	a.run(func() {
		if err := fn(); err != nil {
			a.main(func() { a.fail(label, err) })
		}
	})
}

func (a *App) fail(label string, err error) {
	if err != nil && !errors.Is(err, context.Canceled) {
		a.toast.Show(label + "失败 · " + err.Error())
		a.invalidate()
	}
}

func (a *App) copy(data transfer.Data) {
	if err := a.clipboardWrite(data); err != nil {
		a.fail("复制", err)
		return
	}
	a.toast.Show("已复制")
	a.invalidate()
}

func (a *App) copyText(s string) { a.copy(transfer.TextData(s)) }

func (a *App) trayMenu() *mygo.Menu {
	count := 0
	for _, d := range a.devices {
		if d.online {
			count++
		}
	}
	stealth := setting[bool](a.settings, "network.stealth_mode")
	label := "开启隐身模式"
	if stealth {
		label = "关闭隐身模式"
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: "显示主窗口", Click: func(*mygo.MenuItem, *mygo.Window) { a.Show() }},
		{Label: fmt.Sprintf("%d 台设备在线", count), Disabled: true},
		{Label: label, Click: func(*mygo.MenuItem, *mygo.Window) { a.set("network.stealth_mode", !stealth) }},
		mygo.Separator(),
		{Label: "退出 Localink", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
}

func setting[T any](settings map[string]json.RawMessage, key string) T {
	var value T
	_ = json.Unmarshal(settings[key], &value)
	return value
}

func (a *App) read(peer string) {
	a.do("标记已读", func() error { return a.engine.MarkConversationRead(a.ctx, "peer_"+peer) })
}
