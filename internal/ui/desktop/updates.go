package desktop

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"localink/internal/ui/components"
	"localink/internal/ui/theme"
)

type updateRelease struct {
	Version string
	Notes   string
	Date    time.Time
	Install func(context.Context, func(downloaded, total int64)) error
}

type updateState uint8

const (
	updateIdle updateState = iota
	updateAvailable
	updateDownloading
	updateInstalling
	updateReady
	updateFailed
)

type appUpdate struct {
	state    updateState
	release  *updateRelease
	total    int64
	progress float32

	timer     *time.Timer
	checking  bool
	manual    bool
	enabled   bool
	offResume func()
	changed   *ui.Signal[uint64]
	check     func(context.Context) (*updateRelease, error)
	relaunch  func()
}

const autoUpdateKey = "desktop.auto_check_updates"

func newAppUpdate() appUpdate {
	return appUpdate{
		enabled: mygo.Updater.Enabled(),
		changed: ui.NewSignal(uint64(0)),
		check: func(ctx context.Context) (*updateRelease, error) {
			r, err := mygo.Updater.Check(ctx)
			if err != nil || r == nil {
				return nil, err
			}
			return &updateRelease{r.Version, r.Notes, r.Date, r.Install}, nil
		},
		relaunch: func() { mygo.App.Relaunch() },
	}
}

// Download progress only affects update controls, never the timeline.
func (u *appUpdate) invalidate() { u.changed.Set(u.changed.Peek() + 1) }

func (a *App) startUpdateChecks() {
	u := &a.update
	if !u.enabled {
		return
	}
	const delay = 10 * time.Second
	u.timer = time.AfterFunc(delay, func() {
		a.main(func() {
			u.timer.Reset(time.Hour)
			a.checkForUpdates(false)
		})
	})
	u.offResume = mygo.Power.OnResume(func() {
		if u.timer != nil {
			u.timer.Reset(delay)
		}
	})
}

func (a *App) checkUpdateButton(p theme.Palette) {
	u := &a.update
	if !u.enabled {
		url := ReleasesURL
		if url == "" {
			url = "https://github.com/Amamiya23/Localink/releases/latest"
		}
		components.SettingsButton(p, "下载页面", func() { a.fail("打开下载页面", mygo.Shell.OpenExternal(url)) })
		return
	}
	ui.DynamicOn(func() bool { u.changed.Get(); return u.checking }, func(checking bool) {
		label := "检查更新"
		if checking {
			label = "检查中…"
		}
		components.SettingsButton(p, label, func() { a.checkForUpdates(true) }).Disabled(checking)
	})
}

func (a *App) checkForUpdates(manual bool) {
	u := &a.update
	if !u.enabled || (!manual && !setting[bool](a.settings, autoUpdateKey)) {
		return
	}
	switch u.state {
	case updateReady:
		if manual {
			a.toast.Show("新版本已就绪，点击侧边栏重启")
		}
		return
	case updateDownloading, updateInstalling:
		if manual {
			a.toast.Show("请在侧边栏查看更新进度")
		}
		return
	}
	u.manual = u.manual || manual
	if u.checking {
		return
	}
	u.checking = true
	u.invalidate()
	a.run(func() {
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		defer cancel()
		r, err := u.check(ctx)
		a.postUpdate(func() {
			notify := u.manual
			u.manual, u.checking = false, false
			switch u.state {
			case updateDownloading, updateInstalling, updateReady:
				return
			}
			if err != nil {
				if notify {
					a.toast.Show("检查更新失败，请稍后重试")
				}
				return
			}
			if r == nil {
				u.state, u.release = updateIdle, nil
				if notify {
					a.toast.Show("已是最新版本")
				}
				return
			}
			if u.state != updateFailed || u.release.Version != r.Version {
				u.state = updateAvailable
			}
			u.release = r
			if notify {
				a.toast.Show("发现新版本 " + updateVersion(r.Version) + "，点击侧边栏更新")
			}
		})
	})
}

func (a *App) activateUpdate() {
	u := &a.update
	switch u.state {
	case updateReady:
		if len(a.active) > 0 {
			a.toast.Show("请在文件传输结束后重启")
			return
		}
		u.relaunch()
	case updateAvailable, updateFailed:
		u.state, u.total, u.progress = updateDownloading, 0, 0
		u.invalidate()
		install := u.release.Install
		a.run(func() {
			lastPaint := time.Time{}
			lastState := updateDownloading
			err := install(a.ctx, func(downloaded, total int64) {
				state, progress := updateDownloading, float32(0)
				if total > 0 {
					progress = clamp01(float32(downloaded) / float32(total))
					if downloaded >= total {
						state = updateInstalling
					}
				}
				// MyGo can fall back from a delta to the full archive. Publish
				// phase changes immediately, including the return to downloading.
				now := time.Now()
				if state == lastState && now.Sub(lastPaint) < 50*time.Millisecond {
					return
				}
				lastPaint, lastState = now, state
				a.postUpdate(func() {
					u.state, u.total, u.progress = state, total, progress
				})
			})
			a.postUpdate(func() {
				u.state = updateReady
				if err != nil {
					u.state = updateFailed
					a.toast.Show("更新失败，点击重试")
				}
			})
		})
	}
}

func (a *App) postUpdate(fn func()) { a.main(func() { fn(); a.update.invalidate() }) }

func clamp01(value float32) float32 { return min(1, max(0, value)) }
