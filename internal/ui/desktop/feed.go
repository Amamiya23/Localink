package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"localink/internal/core/storage"
)

const pageSize = 60
const searchDelay = 220 * time.Millisecond

type contentFilter int

const (
	allContent contentFilter = iota
	textContent
	linkContent
	imageContent
	fileContent
)

var filters = [...]string{"全部", "文本", "链接", "图片", "文件"}

func (f contentFilter) storageFilter(peer string, count int) storage.ReceivedFilter {
	filter := storage.ReceivedFilter{PeerDeviceID: peer, Limit: count}
	switch f {
	case textContent:
		filter.MsgType = storage.MessageText
	case linkContent:
		filter.HasLinks = true
	case imageContent:
		filter.MsgType = storage.MessageMediaGroup
	case fileContent:
		filter.MsgType = storage.MessageFile
	}
	return filter
}

type card struct {
	storage.Message
	links     []string
	files     []storage.Attachment
	delivered bool
}
type feedState struct {
	list      *ui.ListElement[card, string]
	scroll    *ui.ScrollState
	target    string
	follow    bool
	quiet     *ui.Signal[bool]
	count     int
	filter    contentFilter
	source    string
	cards     []card
	more      bool
	loaded    bool
	loading   bool
	dirty     bool
	revision  uint64
	err       error
	verifyIDs []string
}
type searchState struct {
	open         bool
	input, query string
	at           time.Time
	cancel       context.CancelFunc
	revision     uint64
	list         *ui.ListElement[card, string]
	scroll       *ui.ScrollState
	cards        []card
	err          error
	busy         bool
	match        *regexp.Regexp
}

func (a *App) feed() *feedState {
	f := a.feeds[a.page]
	if f == nil {
		f = &feedState{count: pageSize, scroll: ui.NewScrollState(), quiet: ui.NewSignal(false)}
		a.feeds[a.page] = f
	}
	return f
}

func (a *App) device(id string) device {
	for _, d := range a.devices {
		if d.DeviceID == id {
			return d
		}
	}
	return device{}
}

func (a *App) refreshDevices() {
	a.devicesRevision++
	revision := a.devicesRevision
	fail := func(label string, err error) {
		a.main(func() {
			if revision != a.devicesRevision {
				return
			}
			if a.devices == nil {
				a.devicesErr = err
				a.invalidate()
				return
			}
			a.fail(label, err)
		})
	}
	a.run(func() {
		devices, err := a.engine.ListTrustedDevices(a.ctx)
		if err != nil {
			fail("读取设备", err)
			return
		}
		conversations, err := a.engine.ListConversations(a.ctx)
		if err != nil {
			fail("读取会话", err)
			return
		}
		unread := make(map[string]int64, len(conversations))
		for _, conv := range conversations {
			unread[conv.PeerDeviceID] = conv.UnreadCount
		}
		results := make([]device, 0, len(devices))
		for _, peer := range devices {
			results = append(results, device{Device: peer, online: a.engine.PeerOnline(peer.DeviceID), unread: unread[peer.DeviceID]})
		}
		a.main(func() {
			if revision != a.devicesRevision {
				return
			}
			// A non-nil, empty snapshot confirms this is the first run.
			a.devices, a.devicesErr = results, nil
			if a.tray != nil {
				a.tray.SetMenu(a.trayMenu())
			}
			if v := a.pair; v != nil && v.pairedID != "" {
				if peer := a.device(v.pairedID); peer.DeviceID != "" {
					a.openPairedChat(peer.Device)
				}
			}
			if a.page != allPage && a.page != settingsPage && a.device(a.page).DeviceID == "" {
				a.navigate(allPage, "")
			} else if a.page == allPage && a.feed().source != "" && a.device(a.feed().source).DeviceID == "" {
				a.filter(allContent, "")
			}
			a.invalidate()
		})
	})
}

func (a *App) navigate(page, target string) {
	if page == a.page && target == "" {
		return
	}
	a.cancelSearch()
	a.search = searchState{revision: a.search.revision}
	a.page = page
	if page == settingsPage {
		a.refreshSettings()
	} else {
		a.feed().verifyIDs = nil
		if page != allPage {
			a.read(page)
		}
		if target != "" {
			a.feed().loading = false
		}
		a.refreshFeed(target)
	}
	a.invalidate()
}

func (a *App) filter(kind contentFilter, source string) {
	f := a.feed()
	if f.filter == kind && f.source == source {
		return
	}
	f.filter, f.source, f.count = kind, source, pageSize
	f.list, f.scroll = nil, ui.NewScrollState()
	f.loaded, f.loading = false, false
	a.refreshFeed("")
}

func (a *App) refreshFeed(target string) {
	if a.page == settingsPage {
		return
	}
	if a.search.query != "" {
		// Let a pending debounce fire. Mutations after a completed query
		// keep its result list current (including local hides).
		if a.search.at.IsZero() && !a.search.busy {
			a.startSearch()
		}
		return
	}
	page, f := a.page, a.feed()
	if f.loading && target == "" {
		f.dirty = true
		return
	}
	f.revision++
	revision := f.revision
	f.loading = true
	f.dirty = false
	localID, count := a.identity.DeviceID, f.count
	kind, source := f.filter, f.source
	a.run(func() {
		var messages []storage.Message
		var err error
		for {
			if page == allPage {
				messages, err = a.engine.ListAllReceived(a.ctx, kind.storageFilter(source, count+1))
			} else {
				messages, err = a.engine.ListMessages(a.ctx, "peer_"+page, "", count+1)
			}
			if err != nil || len(messages) <= count || target == "" ||
				slices.ContainsFunc(messages[:count], func(m storage.Message) bool { return m.MsgID == target }) {
				break
			}
			count *= 2
		}
		more := len(messages) > count
		messages = messages[:min(count, len(messages))]
		if page != allPage {
			slices.Reverse(messages)
		}
		var cards []card
		if err == nil {
			cards, err = a.cards(a.ctx, messages, localID)
		}
		a.main(func() {
			if revision != f.revision {
				return
			}
			if err == nil {
				atEnd := !f.loaded || f.list != nil && f.list.AtEnd()
				f.cards, f.more, f.count = cards, more, count
				if target != "" {
					f.target = target
				} else if page != allPage && atEnd {
					f.follow = true
				}
			}
			f.err, f.loaded, f.loading = err, true, false
			if a.page == page {
				if f.dirty {
					a.refreshFeed("")
				}
				a.invalidate()
			}
		})
	})
}

func (a *App) cards(ctx context.Context, messages []storage.Message, localID string) ([]card, error) {
	details, err := a.engine.LoadMessageDetails(ctx, messages, localID)
	if err != nil {
		return nil, err
	}
	result := make([]card, 0, len(messages))
	for _, msg := range messages {
		entry := details[msg.MsgID]
		item := card{Message: msg, files: entry.Attachments, delivered: entry.Delivered}
		if msg.ExtractedURLsJSON != "" && msg.ExtractedURLsJSON != "[]" && msg.ExtractedURLsJSON != "null" {
			_ = json.Unmarshal([]byte(msg.ExtractedURLsJSON), &item.links)
		}
		result = append(result, item)
	}
	return result, nil
}

func peerID(msg storage.Message) string { return strings.TrimPrefix(msg.ConvID, "peer_") }

func (a *App) cancelSearch() {
	if a.search.cancel != nil {
		a.search.cancel()
		a.search.cancel = nil
	}
	a.search.revision++
}

func (a *App) observeSearch() {
	c := ui.Current()
	s := &a.search
	query := strings.TrimSpace(s.input)
	if s.query != query {
		a.cancelSearch()
		s.query, s.cards, s.err = query, nil, nil
		s.list, s.scroll = nil, ui.NewScrollState()
		s.at, s.busy = time.Time{}, query != ""
		s.match = nil
		if query != "" {
			s.at = c.Now().Add(searchDelay)
			s.match, _ = regexp.Compile("(?i)" + regexp.QuoteMeta(query))
		} else {
			a.refreshFeed("")
		}
	}
	if s.at.IsZero() {
		return
	}
	if delay := s.at.Sub(c.Now()); delay > 0 {
		revision := s.revision
		c.After(delay, func() {
			if revision == s.revision {
				a.observeSearch()
			}
		})
		return
	}
	s.at = time.Time{}
	a.startSearch()
}

func (a *App) startSearch() {
	a.cancelSearch()
	s := &a.search
	ctx, cancel := context.WithCancel(a.ctx)
	s.cancel, s.busy = cancel, true
	query, revision, page, localID := s.query, s.revision, a.page, a.identity.DeviceID
	conv := ""
	if page != allPage {
		conv = "peer_" + page
	}
	a.run(func() {
		defer cancel()
		messages, err := a.engine.SearchMessages(ctx, query, conv, 150)
		var cards []card
		if err == nil {
			cards, err = a.cards(ctx, messages, localID)
		}
		a.main(func() {
			if a.page != page || s.revision != revision || strings.TrimSpace(s.input) != query {
				return
			}
			s.cancel, s.busy, s.err, s.cards = nil, false, err, cards
			a.invalidate()
		})
	})
}

func (a *App) verifyViewport(cards []card, first, last int, f *feedState) {
	first, last = max(0, first), min(len(cards), last)
	var ids []string
	for i := first; i < last; i++ {
		for _, att := range cards[i].files {
			if att.Local.Locator != "" {
				ids = append(ids, att.AttID)
			}
		}
	}
	if !slices.Equal(ids, f.verifyIDs) {
		f.verifyIDs = ids
		a.engine.VerifyAttachmentsAsync(ids)
	}
}

func formatTime(ms int64) string {
	if ms == 0 {
		return "—"
	}
	return time.UnixMilli(ms).Local().Format("01-02 15:04")
}

func endpoint(d device) string {
	if d.online {
		return "局域网直连"
	}
	if d.LastSeenAt == 0 {
		return "离线"
	}
	return fmt.Sprintf("离线 · 上次活跃 %s", formatTime(d.LastSeenAt))
}
