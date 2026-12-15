package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/mod/semver"
	"localink/internal/ui/components"
	"localink/internal/ui/desktop"
	"localink/internal/ui/theme"
)

const androidAutoKey = "mobile.auto_check_updates"
const latestRelease = "https://api.github.com/repos/Amamiya23/Localink/releases/latest"

type androidRelease struct {
	version, notes, url string
	published           time.Time
}

type androidUpdates struct {
	current          string
	check            func(context.Context, string) (*androidRelease, error)
	open             func(string) error
	last             time.Time
	checking, manual bool
	available        *androidRelease
}

func newAndroidUpdates() *androidUpdates {
	if runtime.GOOS != "android" || runtime.GOARCH != "arm64" {
		return nil
	}
	return &androidUpdates{current: desktop.Version(), check: func(ctx context.Context, current string) (*androidRelease, error) {
		return fetchAndroidRelease(ctx, latestRelease, current)
	}, open: mygo.Shell.OpenExternal}
}

func fetchAndroidRelease(ctx context.Context, endpoint, current string) (*androidRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Localink/"+current)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	} // No public release yet.
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub: %s", resp.Status)
	}
	var release struct {
		Tag       string    `json:"tag_name"`
		Published time.Time `json:"published_at"`
		Body      string
		Assets    []struct{ Name string }
	}
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return nil, err
	}
	installed := "v" + strings.TrimPrefix(current, "v")
	if !semver.IsValid(installed) || !semver.IsValid(release.Tag) {
		return nil, errors.New("invalid release version")
	}
	if semver.Compare(release.Tag, installed) <= 0 {
		return nil, nil
	}
	version := strings.TrimPrefix(release.Tag, "v")
	filename := "localink-" + version + "-android-arm64.apk"
	for _, asset := range release.Assets {
		if asset.Name != filename {
			continue
		}
		return &androidRelease{
			version: version, published: release.Published,
			notes: components.PlainUpdateNotes(release.Body),
			url:   "https://github.com/Amamiya23/Localink/releases/download/" + release.Tag + "/" + filename,
		}, nil
	}
	return nil, errors.New("missing Android APK")
}

func (a *App) checkAndroidUpdate(manual bool) {
	u := a.updates
	if u == nil || (!manual && (!setting[bool](a, androidAutoKey) || time.Since(u.last) < time.Hour)) {
		return
	}
	u.manual = u.manual || manual
	if u.checking {
		return
	}
	u.checking = true
	u.last = time.Now()
	a.invalidate()
	a.run(func() {
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		defer cancel()
		release, err := u.check(ctx, u.current)
		a.post(func() {
			notify := u.manual
			u.checking, u.manual = false, false
			if err != nil {
				if notify {
					a.notify("检查更新失败，请稍后重试")
				}
				return
			}
			previous := u.available
			u.available = release
			if release == nil {
				if notify {
					a.notify("已是最新版本")
				}
				return
			}
			if notify && a.page == settingsScreen && a.modal == nil {
				a.showAndroidRelease(release)
			} else if previous == nil || previous.version != release.version {
				a.notify("发现新版 v" + release.version + "，可在设置中下载")
			}
		})
	})
}

func (a *App) showAndroidRelease(r *androidRelease) {
	date := ""
	if !r.published.IsZero() {
		date = r.published.Format(time.DateOnly)
	}
	a.modal = func() {
		p := a.palette()
		components.ModalWithFooter(p, "Localink v"+r.version, date, 400, a.closeModal, func() {
			ui.Text(r.notes).Style(s.FontSize(15), s.LineHeight(1.55), s.TextColor(p.TextPrimary), s.Padding(0, 8, 0, 0))
		}, func() {
			components.Button(p, "取消", false, false, a.closeModal).Style(s.Height(44))
			components.Button(p, "下载 APK", true, false, func() {
				a.closeModal()
				a.work("打开下载链接", func() error { return a.updates.open(r.url) })
			}).Style(s.Height(44))
		})
	}
	a.updateDialog()
}

func (a *App) androidUpdateRows(p theme.Palette) {
	u := a.updates
	actionRow(p, "Localink "+u.current, "检查更新", func() string {
		a.revision.Get()
		if u.checking {
			return "检查中…"
		}
		if u.available != nil {
			return "更新至 v" + u.available.version
		}
		return "检查更新"
	}, func() {
		if u.available != nil {
			a.showAndroidRelease(u.available)
			return
		}
		a.checkAndroidUpdate(true)
	})
	divider(p)
	a.toggle(p, androidAutoKey, "自动检查更新")
}
