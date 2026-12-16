// Package mobile renders Localink's phone layout using MyGo UI.
package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/camera"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/assets"
	"localink/internal/core/discovery"
	"localink/internal/core/engine"
	"localink/internal/core/mobilebridge"
	"localink/internal/core/pairing"
	"localink/internal/core/storage"
	"localink/internal/ui/components"
)

type screen uint8

const (
	devicesScreen screen = iota
	allScreen
	settingsScreen
	chatScreen
	addScreen
	qrScreen
)

type feedCard struct {
	storage.Message
	files     []storage.Attachment
	delivered bool
	links     []string
}

type App struct {
	engine *engine.Engine
	bridge mobilebridge.Bridge
	ctx    context.Context
	cancel context.CancelFunc
	window *mygo.Window
	camera *camera.Camera
	symbol *ui.Bitmap
	self   string

	page, returnTab screen
	peer, target    string
	conversations   []storage.ConversationSummary
	deviceInfo      map[string]storage.Device
	online          map[string]bool
	active          components.Transfers
	failed          map[string]bool
	previews        map[string]string
	nearby          []discovery.Advertisement
	settings        map[string]json.RawMessage
	stats           engine.StorageStats
	updates         *androidUpdates
	deviceSeq       uint64
	settingsSeq     uint64
	devicesLoaded   uint64
	settingsLoaded  uint64
	port            int
	drafts          map[string]*ui.Signal[string]
	quickText       *ui.Signal[string]
	revision        *ui.Signal[uint64]
	dialogRevision  *ui.Signal[uint64]
	quick, picker   bool
	sheetTouch      ui.Touch
	sheetDragging   bool
	pendingShares   []mobilebridge.SharePayload
	consumingShares bool

	feed        []feedCard
	feedErr     error
	feedSeq     uint64
	feedLimit   int
	feedMore    bool
	list        *ui.ListElement[feedCard, string]
	scroll      *ui.ScrollState
	pageScroll  *ui.ScrollState
	scrollTo    int
	scrollAlign s.Alignment
	filter      int
	source      string
	searchOpen  bool
	query       string
	wanted      string
	searched    string
	searchMatch *regexp.Regexp
	searchDue   time.Time
	jumpMsgID   string

	session     pairing.Session
	qr          *ui.Bitmap
	pairCode    *ui.Signal[string]
	manual      *ui.Signal[string]
	showManual  bool
	pairTarget  string
	pairOp      *pairOperation
	pairPending *pairing.IncomingRequest
	responding  bool
	pairErr     error

	modal         func()
	modalBlur     bool
	toast         components.Toast
	preview       components.Lightbox
	barStyle      mygo.BarStyle
	photos        map[string]storage.Attachment
	thumbRevision uint64
	verified      map[string]bool
	fullPhoto     components.PhotoFrame
	fullKey       photoKey
	run           func(func())
	dispatch      func(func())
}

func New(e *engine.Engine) *App {
	ctx, cancel := context.WithCancel(context.Background())
	symbol, _ := ui.DecodeBitmap(assets.SymbolPNG)
	a := &App{engine: e, ctx: ctx, cancel: cancel, symbol: symbol, feedLimit: 60,
		drafts: make(map[string]*ui.Signal[string]), failed: make(map[string]bool), verified: make(map[string]bool),
		quickText: ui.NewSignal(""), pairCode: ui.NewSignal(""), manual: ui.NewSignal(""),
		revision: ui.NewSignal(uint64(0)), dialogRevision: ui.NewSignal(uint64(0)),
		scroll: ui.NewScrollState(), pageScroll: ui.NewScrollState(), scrollTo: -1,
		run: func(fn func()) { go fn() }, dispatch: mygo.RunOnMain}
	if e != nil {
		a.bridge = e.MobileBridge()
	}
	return a
}

func (a *App) Open(_ string) {
	a.updates = newAndroidUpdates()
	events, unsubscribe := a.engine.Subscribe()
	if id, err := a.engine.Identity(); err == nil {
		a.self = id.DeviceID
	}
	a.window = mygo.NewWindow(mygo.WindowOptions{
		Title: "Localink", Width: 390, Height: 844, MinWidth: 360, MinHeight: 500,
		Content: ui.View(a.view),
	})
	if preview, ok := a.bridge.(*mobilebridge.Preview); ok {
		preview.Parent = a.window
	}
	a.window.OnClose(func(*mygo.CloseEvent) { mygo.App.Quit() })
	a.refresh()
	a.syncPair()
	a.consumeShares()
	go func() {
		defer unsubscribe()
		for {
			select {
			case <-a.ctx.Done():
				return
			case ev, ok := <-events:
				if !ok {
					return
				}
				batch := []engine.Event{ev}
				for len(batch) < 64 {
					select {
					case ev, ok := <-events:
						if !ok {
							return
						}
						batch = append(batch, ev)
					default:
						goto dispatch
					}
				}
			dispatch:
				a.dispatch(func() {
					if a.ctx.Err() == nil {
						a.onEvents(batch)
					}
				})
			}
		}
	}()
}

func (a *App) Show() {
	if a.window != nil && a.ctx.Err() == nil {
		a.window.Show()
		a.window.Focus()
		a.Resume()
	}
}

func (a *App) Resume() {
	a.checkAndroidUpdate(false)
	a.consumeShares()
	a.work("刷新连接", a.engine.OnForeground)
}

func (a *App) Close() {
	a.cancel()
	a.closeCamera()
}

func (a *App) OpenURL(uri string) {
	if strings.HasPrefix(uri, "localink://pair?") && a.engine != nil {
		a.Show()
		a.openAdd()
		a.pairByQR(uri)
	}
}

func (a *App) invalidate() {
	a.revision.Set(a.revision.Peek() + 1)
}

func (a *App) post(fn func()) {
	a.dispatch(func() {
		if a.ctx.Err() == nil {
			fn()
			a.invalidate()
		}
	})
}

func (a *App) work(label string, fn func() error) {
	a.run(func() {
		if err := fn(); err != nil && !errors.Is(err, context.Canceled) {
			a.post(func() { a.toast.Show(label + "：" + err.Error()) })
		}
	})
}

func (a *App) onEvents(events []engine.Event) {
	var devices, feed, settings, stats, pair, progress, read bool
	for _, event := range events {
		switch event.Type {
		case engine.EventPairRequest, engine.EventPairing, engine.EventNearby:
			pair = true
		case engine.EventProgress:
			progress = true
			delete(a.failed, event.AttID)
		case engine.EventTransferDone:
			progress, feed, stats = true, true, true
			a.failed[event.AttID] = event.Err != nil
		case engine.EventMessages:
			// MarkConversationRead also emits EventMessages, without a message ID.
			read = read || a.page == chatScreen && event.PeerID == a.peer && event.MsgID != ""
			devices, feed, stats = true, true, true
		case engine.EventAttachment:
			devices, feed, stats = true, true, true
		case engine.EventDelivery:
			feed, stats = true, true
		case engine.EventDevices:
			devices, feed = true, true
		case engine.EventOnline:
			devices = true
		case engine.EventSettings:
			settings = true
		case engine.EventError:
			log.Printf("Localink mobile: %v", event.Err)
		}
	}
	if pair {
		a.syncPair()
	}
	if read {
		peer := a.peer
		a.work("更新未读消息", func() error { return a.engine.MarkConversationRead(a.ctx, "peer_"+peer) })
	}
	if devices {
		a.refreshDevices()
	}
	if settings || stats && a.page == settingsScreen {
		a.refreshSettings()
	}
	if feed {
		a.refreshFeed()
	}
	if progress && !a.active.Sync(a.engine.ActiveTransfers()) && !devices && !feed && !settings && !pair {
		return
	}
	a.invalidate()
}

func setting[T any](a *App, key string) T {
	var value T
	_ = json.Unmarshal(a.settings[key], &value)
	return value
}

func (a *App) refresh() {
	a.refreshDevices()
	a.refreshSettings()
	a.refreshFeed()
}

func (a *App) refreshDevices() {
	if a.engine == nil {
		return
	}
	e := a.engine
	a.port = e.Port()
	a.deviceSeq++
	revision := a.deviceSeq
	fail := func(err error) {
		a.post(func() {
			if revision != a.deviceSeq {
				return
			}
			if a.deviceInfo == nil {
				a.devicesLoaded = revision
				return
			}
			a.toast.Show("读取设备：" + err.Error())
		})
	}
	a.run(func() {
		conversations, err := e.ListConversations(a.ctx)
		if err != nil {
			fail(err)
			return
		}
		devices, err := e.ListTrustedDevices(a.ctx)
		if err != nil {
			fail(err)
			return
		}
		info, online := make(map[string]storage.Device), make(map[string]bool)
		previews := make(map[string]string)
		for _, d := range devices {
			info[d.DeviceID], online[d.DeviceID] = d, e.PeerOnline(d.DeviceID)
		}
		for _, row := range conversations {
			if m := row.LastMessage; m != nil && m.MsgType != storage.MessageText {
				if files, err := e.ListAttachments(a.ctx, m.MsgID); err == nil && len(files) > 0 {
					previews[row.PeerDeviceID] = files[0].FileName + " · " + components.Size(files[0].FileSize)
				}
			}
		}
		a.post(func() {
			if revision != a.deviceSeq {
				return
			}
			a.conversations, a.deviceInfo, a.online, a.previews = conversations, info, online, previews
			a.devicesLoaded = revision
			if a.page == chatScreen {
				if _, ok := info[a.peer]; !ok {
					a.navigate(a.returnTab)
				}
			}
		})
	})
}

func (a *App) refreshFeed() {
	if a.engine == nil || a.page != chatScreen && a.page != allScreen && a.searched == "" {
		return
	}
	a.feedSeq++
	seq, page, peer, query, limit := a.feedSeq, a.page, a.peer, a.searched, a.feedLimit
	filter := storage.ReceivedFilter{Limit: limit + 1, PeerDeviceID: a.source}
	switch a.filter {
	case 1:
		filter.MsgType = storage.MessageText
	case 2:
		filter.HasLinks = true
	case 3:
		filter.MsgType = storage.MessageMediaGroup
	case 4:
		filter.MsgType = storage.MessageFile
	}
	a.run(func() {
		var messages []storage.Message
		var err error
		conv := ""
		if page == chatScreen {
			conv = "peer_" + peer
		}
		switch {
		case query != "":
			messages, err = a.engine.SearchMessages(a.ctx, query, conv, limit+1)
		case conv != "":
			messages, err = a.engine.ListMessages(a.ctx, conv, "", limit+1)
		default:
			messages, err = a.engine.ListAllReceived(a.ctx, filter)
		}
		more := len(messages) > limit
		messages = messages[:min(len(messages), limit)]
		if page == chatScreen && query == "" {
			slices.Reverse(messages)
		}
		var cards []feedCard
		if err == nil {
			var details map[string]storage.MessageDetails
			details, err = a.engine.LoadMessageDetails(a.ctx, messages, a.self)
			if err == nil {
				cards = make([]feedCard, 0, len(messages))
				for _, msg := range messages {
					entry := details[msg.MsgID]
					card := feedCard{Message: msg, files: entry.Attachments, delivered: entry.Delivered}
					if msg.TextContent != "" && msg.ExtractedURLsJSON != "" && msg.ExtractedURLsJSON != "[]" && msg.ExtractedURLsJSON != "null" {
						_ = json.Unmarshal([]byte(msg.ExtractedURLsJSON), &card.links)
					}
					cards = append(cards, card)
				}
			}
		}
		a.post(func() {
			if seq != a.feedSeq {
				return
			}
			oldLen := len(a.feed)
			a.feed, a.feedErr, a.feedMore = cards, err, more
			if page == chatScreen && query == "" {
				if a.jumpMsgID != "" {
					for i, card := range cards {
						if card.MsgID == a.jumpMsgID {
							a.scrollTo, a.scrollAlign = i, s.Center
							a.jumpMsgID = ""
							break
						}
					}
					if a.jumpMsgID != "" && more {
						a.feedLimit += 60
						a.refreshFeed()
					}
				} else if oldLen == 0 && len(cards) > 0 {
					a.scrollTo, a.scrollAlign = len(cards)-1, s.End
				}
			}
		})
	})
}

func peerOf(m storage.Message) string { return strings.TrimPrefix(m.ConvID, "peer_") }

func (a *App) clearSearch() {
	a.searchOpen = false
	a.query, a.wanted, a.searched = "", "", ""
	a.searchDue = time.Time{}
	a.searchMatch = nil
}

func (a *App) navigate(page screen) {
	if (a.page == addScreen || a.page == qrScreen) && page != addScreen && page != qrScreen {
		a.leavePair()
	}
	a.page = page
	a.verified = make(map[string]bool)
	a.clearSearch()
	a.feedSeq++
	a.feed, a.feedErr, a.feedLimit = nil, nil, 60
	a.feedMore = false
	a.jumpMsgID = ""
	a.scroll, a.pageScroll, a.scrollTo = ui.NewScrollState(), ui.NewScrollState(), -1
	a.invalidate()
	if page == settingsScreen {
		a.refreshSettings()
	}
	a.refreshFeed()
}

func (a *App) openChat(peer, msg string) {
	if a.page <= settingsScreen {
		a.returnTab = a.page
	}
	a.peer = peer
	a.navigate(chatScreen)
	a.jumpMsgID = msg
	if a.engine != nil {
		a.work("更新未读消息", func() error { return a.engine.MarkConversationRead(a.ctx, "peer_"+peer) })
	}
}

func (a *App) search() {
	c := ui.Current()
	if !a.searchOpen {
		return
	}
	now := c.Now()
	value := strings.TrimSpace(a.query)
	if value != a.wanted {
		a.wanted, a.searchDue = value, now.Add(220*time.Millisecond)
	}
	if a.searchDue.IsZero() {
		return
	}
	if left := a.searchDue.Sub(now); left > 0 {
		c.After(left, a.search)
		return
	}
	a.searched, a.searchDue = value, time.Time{}
	a.searchMatch = nil
	if value != "" {
		a.searchMatch = regexp.MustCompile("(?i)" + regexp.QuoteMeta(value))
	}
	a.feed, a.feedErr = nil, nil
	a.scroll.ScrollTo(0, 0)
	a.refreshFeed()
	a.invalidate()
}

func (a *App) notify(text string) { a.toast.Show(text) }

func clockLabel(ms int64) string {
	t := time.UnixMilli(ms)
	if t.Format(time.DateOnly) == time.Now().Format(time.DateOnly) {
		return t.Format("15:04")
	}
	return t.Format("01-02")
}

func (a *App) peerName(peer string) string {
	if d, ok := a.deviceInfo[peer]; ok {
		return d.DisplayName
	}
	for _, row := range a.conversations {
		if row.PeerDeviceID == peer {
			return row.PeerDisplayName
		}
	}
	return "设备"
}

func shorten(value string, n int) string {
	if len(value) <= n {
		return value
	}
	return fmt.Sprintf("%s…", value[:n])
}
