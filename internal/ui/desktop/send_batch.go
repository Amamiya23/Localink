package desktop

import (
	"errors"
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"localink/internal/core/engine"
	"localink/internal/core/storage"
	blob "localink/internal/core/transfer"
	"localink/internal/ui/theme"
)

type sendBatchFile struct {
	size int64
	done bool
}

type sendBatch struct {
	id        uint64
	peer      string
	total     int
	prepared  int
	queued    int
	queuedAll bool
	failed    bool
	messages  map[string]bool
	files     map[string]*sendBatchFile
}

func (a *App) sendDroppedFiles(peer string, paths []string) {
	if peer == "" {
		a.fail("发送文件", errors.New("请选择接收设备"))
		return
	}
	b := a.startSendBatch(peer, len(paths))
	localID := a.identity.DeviceID
	a.run(func() {
		last := engine.FileSendProgress{Total: len(paths)}
		sent, err := a.engine.SendFilesWithProgress(a.ctx, peer, paths, func(p engine.FileSendProgress) {
			last = p
			a.main(func() { a.applySendProgress(b, p) })
		})
		details := make(map[string]storage.MessageDetails)
		if len(sent) > 0 {
			loaded, loadErr := a.engine.LoadMessageDetails(a.ctx, sent, localID)
			if loaded != nil {
				details = loaded
			}
			if loadErr != nil && err == nil {
				err = loadErr
			}
		}
		files := make(map[string]*sendBatchFile)
		for _, msg := range sent {
			for _, att := range details[msg.MsgID].Attachments {
				files[att.AttID] = &sendBatchFile{size: att.FileSize}
			}
		}
		a.main(func() {
			a.finishSendQueue(b, sent, files, last, err)
			a.fail("发送文件", err)
			if a.page == peer || a.page == allPage {
				a.feed().follow = true
				a.refreshFeed("")
			}
			a.invalidate()
		})
	})
}

func (a *App) startSendBatch(peer string, total int) *sendBatch {
	a.batchSeq++
	b := &sendBatch{id: a.batchSeq, peer: peer, total: total, messages: make(map[string]bool), files: make(map[string]*sendBatchFile)}
	a.sends = append(a.sends, b)
	a.invalidate()
	return b
}

func (a *App) applySendProgress(b *sendBatch, p engine.FileSendProgress) {
	b.total, b.prepared, b.queued = p.Total, p.Prepared, p.Queued
	a.invalidate()
}

func (a *App) finishSendQueue(b *sendBatch, sent []storage.Message, files map[string]*sendBatchFile, last engine.FileSendProgress, err error) {
	b.total = max(b.total, last.Total)
	b.prepared = max(b.prepared, last.Prepared)
	b.queued = max(b.queued, last.Queued)
	if len(files) == 0 {
		a.removeSendBatch(b)
		return
	}
	b.failed = err != nil
	b.queuedAll = true
	b.total = len(files)
	b.prepared, b.queued = len(files), len(files)
	for id, file := range files {
		b.files[id] = file
		a.batchedFiles[id] = struct{}{}
		if _, ok := a.earlySentFiles[id]; ok {
			file.done = true
			delete(a.earlySentFiles, id)
		}
	}
	for _, msg := range sent {
		_, acked := a.earlyAckedMsgs[msg.MsgID]
		b.messages[msg.MsgID] = acked
		if acked {
			delete(a.earlyAckedMsgs, msg.MsgID)
		}
	}
	a.settleSendBatches()
}

func (a *App) removeSendBatch(b *sendBatch) {
	for i, item := range a.sends {
		if item == b {
			a.sends = append(a.sends[:i], a.sends[i+1:]...)
			return
		}
	}
}

func (a *App) deferFeedFor(ev engine.Event) bool {
	peer := sendEventPeer(ev)
	if peer == "" {
		return false
	}
	for _, b := range a.sends {
		if b.peer == peer && !b.queuedAll {
			return true
		}
	}
	return false
}

func sendEventPeer(ev engine.Event) string {
	if ev.PeerID != "" {
		return ev.PeerID
	}
	return ev.Transfer.PeerDeviceID
}

func (a *App) isBatchedFile(attID string) bool {
	_, ok := a.batchedFiles[attID]
	return ok
}

func (a *App) updateSendBatches(events []engine.Event) bool {
	changed := false
	for _, ev := range events {
		switch ev.Type {
		case engine.EventDelivery:
			if ev.AttID != "" {
				if a.markBatchFileDone(ev.AttID) {
					changed = true
				} else if a.deferFeedFor(ev) {
					a.earlySentFiles[ev.AttID] = struct{}{}
				}
			}
			if ev.MsgID != "" {
				if a.markBatchMessageAcked(ev.MsgID) {
					changed = true
				} else if a.deferFeedFor(ev) {
					a.earlyAckedMsgs[ev.MsgID] = struct{}{}
				}
			}
		case engine.EventTransferDone:
			if ev.Transfer.Direction == blob.Send {
				if a.batchHasFile(ev.AttID) || a.deferFeedFor(ev) {
					changed = true
				}
				if ev.Err == nil && ev.AttID != "" && a.markBatchFileDone(ev.AttID) {
					changed = true
				} else if ev.Err == nil && ev.AttID != "" && a.deferFeedFor(ev) {
					a.earlySentFiles[ev.AttID] = struct{}{}
				}
			}
		case engine.EventProgress:
			if a.batchHasFile(ev.AttID) || a.deferFeedFor(ev) {
				changed = true
			}
		}
	}
	return a.settleSendBatches() || changed
}

func (a *App) batchHasFile(attID string) bool {
	for _, b := range a.sends {
		if _, ok := b.files[attID]; ok {
			return true
		}
	}
	return false
}

func (a *App) markBatchFileDone(attID string) bool {
	for _, b := range a.sends {
		if file := b.files[attID]; file != nil && !file.done {
			file.done = true
			return true
		}
	}
	return false
}

func (a *App) markBatchMessageAcked(msgID string) bool {
	for _, b := range a.sends {
		if acked, ok := b.messages[msgID]; ok && !acked {
			b.messages[msgID] = true
			return true
		}
	}
	return false
}

func (a *App) settleSendBatches() bool {
	changed := false
	kept := a.sends[:0]
	for _, b := range a.sends {
		if !b.queuedAll || !a.batchFinished(b) {
			kept = append(kept, b)
			continue
		}
		changed = true
		if !b.failed {
			switch {
			case a.batchAllFilesDone(b) || a.batchMessagesAcked(b):
				a.toast.Show(fmt.Sprintf("已发送 %d 个文件", b.total))
			case !a.device(b.peer).online:
				a.toast.Show(fmt.Sprintf("已加入待发送 · %d 个文件", b.total))
			}
		}
	}
	a.sends = kept
	return changed
}

func (a *App) batchFinished(b *sendBatch) bool {
	if len(b.files) == 0 {
		return true
	}
	done, active := 0, 0
	for id, file := range b.files {
		if file.done {
			done++
		} else if _, ok := a.active[id]; ok {
			active++
		}
	}
	if done == len(b.files) {
		return true
	}
	if active > 0 {
		return false
	}
	return a.batchMessagesAcked(b) || !a.device(b.peer).online
}

func (a *App) batchMessagesAcked(b *sendBatch) bool {
	for _, acked := range b.messages {
		if !acked {
			return false
		}
	}
	return true
}

func (a *App) batchAllFilesDone(b *sendBatch) bool {
	for _, file := range b.files {
		if !file.done {
			return false
		}
	}
	return true
}

func (a *App) sendBatchStatus(b *sendBatch) (string, float32) {
	if !b.queuedAll || len(b.files) == 0 {
		total := max(1, b.total)
		done := min(max(0, b.prepared), total) + min(max(0, b.queued), total)
		ratio := 0.5 * float32(done) / float32(2*total)
		if b.queued > 0 {
			return fmt.Sprintf("正在发送 %d 个文件", b.total), ratio
		}
		return fmt.Sprintf("正在准备 %d 个文件", b.total), ratio
	}
	var totalBytes, doneBytes int64
	done, active := 0, 0
	for id, file := range b.files {
		totalBytes += file.size
		if file.done {
			done++
			doneBytes += file.size
			continue
		}
		if signal := a.active[id]; signal != nil {
			active++
			tr := signal.Peek()
			doneBytes += min(max(0, tr.BytesDone), file.size)
		}
	}
	ratio := float32(0.5)
	if totalBytes > 0 {
		ratio += 0.5 * clamp01(float32(doneBytes)/float32(totalBytes))
	} else {
		ratio += 0.5 * float32(done) / float32(max(1, len(b.files)))
	}
	if active > 0 || done == len(b.files) {
		return fmt.Sprintf("正在发送 %d 个文件", b.total), ratio
	}
	return fmt.Sprintf("等待接收 %d 个文件", b.total), ratio
}

func (a *App) sendProgress(p theme.Palette) {
	ui.Overlay(func() {
		ui.Dynamic(func() {
			a.changed.Get()
			if len(a.sends) == 0 || a.page == settingsPage {
				return
			}
			ui.Column().Style(s.Position(s.Absolute), s.Right(contentInset), s.Bottom(134), s.Width(310), s.Gap(8)).Children(func() {
				for _, b := range a.sends {
					title, ratio := a.sendBatchStatus(b)
					ratio = clamp01(ratio)
					ui.Column().Key(fmt.Sprintf("send-batch-%d", b.id)).Style(s.Padding(10, 12), s.Gap(8), s.Radius(12), s.BorderWidth(1), s.BorderColor(p.BorderSubtle), s.Background(p.BGSurface), s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Spread: -6, Color: p.Shadow})).Children(func() {
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Text(title).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(theme.ControlSize), s.FontWeight(600), s.TextColor(p.TextPrimary))
							theme.Technical(ui.Text(fmt.Sprintf("%.0f%%", ratio*100))).Style(s.NoShrink(true), s.FontSize(theme.MetadataSize), s.TextColor(p.TextSecondary))
						})
						bar := ui.Box().Style(s.Height(5), s.Radius(3), s.Background(p.BGHover)).Label("发送进度")
						bar.Draw(func(painter *ui.Painter, r ui.Rect) {
							r.W *= ratio
							if r.W > 0 {
								painter.Fill(r, p.BlueText, 3)
							}
						})
					})
				}
			})
		})
	})
}
