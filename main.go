package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"localink/internal/core/engine"
	"localink/internal/core/identity"
	"localink/internal/core/mobilebridge"
	"localink/internal/memtrace"
	"localink/internal/ui/desktop"
	"localink/internal/ui/mobile"
	"localink/native/android"
	"localink/native/ios"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run(args []string) error {
	flags := flag.NewFlagSet("localink", flag.ContinueOnError)
	var opts engine.Options
	var name, memoryTracePath string
	var mobilePreview bool
	flags.StringVar(&opts.UserDataDir, "data-dir", "", "use an isolated Localink profile directory")
	flags.IntVar(&opts.PreferredPort, "port", 0, "preferred listening port")
	flags.StringVar(&name, "name", "", "local device display name")
	flags.BoolVar(&mobilePreview, "mobile-preview", false, "open an isolated mobile layout preview")
	flags.StringVar(&memoryTracePath, "memory-trace", "", "record memory samples to a new JSONL file")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if opts.PreferredPort < 0 || opts.PreferredPort > 65535 {
		return fmt.Errorf("port must be between 0 and 65535")
	}
	if memoryTracePath != "" {
		stop, err := memtrace.Start(memoryTracePath)
		if err != nil {
			return fmt.Errorf("start memory trace: %w", err)
		}
		defer stop()
	}
	opts.DeviceType = "desktop"
	mygo.App.SetName(desktop.Name)
	mygo.App.SetVersion(desktop.Version)
	mobileUI := runtime.GOOS == "android" || runtime.GOOS == "ios"
	if mobileUI || mobilePreview {
		opts.DeviceType = "mobile"
	}
	switch runtime.GOOS {
	case "android":
		opts.Bridge = android.New()
		opts.NetworkInterfaces = android.NetworkInterfaces
		opts.DefaultDisplayName = func(ctx context.Context) string {
			deviceName, err := android.DeviceName(ctx)
			if err != nil {
				log.Printf("read Android device name: %v", err)
			}
			return deviceName
		}
	case "ios":
		opts.Bridge = ios.New()
	}
	if mobilePreview && !mobileUI {
		opts.Bridge = &mobilebridge.Preview{}
		if opts.UserDataDir == "" {
			dir, err := os.UserConfigDir()
			if err != nil {
				return err
			}
			opts.UserDataDir = filepath.Join(dir, "Localink", "mobile-preview")
		}
	}
	var instanceID string
	if opts.UserDataDir == "" {
		if !mygo.App.RequestSingleInstanceLock() {
			return nil
		}
	} else {
		dir, err := filepath.Abs(opts.UserDataDir)
		if err != nil {
			return err
		}
		opts.UserDataDir = dir
		digest := sha256.Sum256([]byte(dir))
		instanceID = hex.EncodeToString(digest[:12])
		opts.IdentityStore = scopedSecrets{prefix: instanceID + ".", base: identity.MyGoSecretStore{}}
	}

	e := engine.New(opts)
	var app interface {
		Open(string)
		Show()
		Close()
		OpenURL(string)
	}
	if mobileUI || mobilePreview {
		app = mobile.New(e)
	} else {
		app = desktop.New(e)
	}
	var startErr error
	ready := false
	var pending string
	pendingShare := false
	acceptURL := func(uri string) {
		if mobileUI && uri == "localink://share-handoff" {
			if ready {
				app.Show()
			} else {
				pendingShare = true
			}
			return
		}
		if !strings.HasPrefix(uri, "localink://pair?") {
			return
		}
		if ready {
			app.OpenURL(uri)
		} else {
			pending = uri
		}
	}
	for _, arg := range flags.Args() {
		acceptURL(arg)
	}
	mygo.App.OnOpenURL(acceptURL)
	mygo.App.OnSecondInstance(func(args []string, _ string) {
		app.Show()
		for _, arg := range args {
			acceptURL(arg)
		}
	})
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !ready {
			return
		}
		if hasVisibleWindows {
			if mobileUI {
				app.(*mobile.App).Resume()
			}
			return
		}
		app.Show()
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		app.Close()
		if err := e.Close(); err != nil {
			log.Printf("close Localink engine: %v", err)
		}
		if runtime.GOOS == "android" {
			_ = android.ReleaseMulticast(context.Background())
		}
	})
	defer app.Close()
	defer e.Close()
	if instanceID == "" && !mygo.App.IsURLSchemeRegistered("localink") {
		if err := mygo.App.RegisterURLScheme("localink"); err != nil {
			log.Printf("register Localink URL scheme: %v", err)
		}
	}
	mygo.App.WhenReady(func() {
		memtrace.Record("runtime-ready", 0, 0)
		ctx := context.Background()
		if runtime.GOOS == "android" {
			if err := android.AcquireMulticast(ctx); err != nil {
				log.Printf("enable Android multicast: %v", err)
			}
		}
		startErr = e.Start(ctx)
		memtrace.Record("engine-started", 0, 0)
		if startErr == nil && name != "" {
			startErr = e.SetSetting(ctx, "device.display_name", name)
		}
		if startErr != nil {
			mygo.Dialog.Error(desktop.Name, startErr.Error())
			mygo.App.Quit()
			return
		}
		app.Open(instanceID)
		memtrace.Record("app-opened", 0, 0)
		ready = true
		if pendingShare {
			app.Show()
		}
		if pending != "" {
			app.OpenURL(pending)
		}
	})
	err := mygo.App.Run()
	return errors.Join(startErr, err)
}

// Development profiles use separate entries in the platform credential store.
type scopedSecrets struct {
	prefix string
	base   identity.SecretStore
}

func (s scopedSecrets) Get(key string) ([]byte, bool, error) { return s.base.Get(s.prefix + key) }
func (s scopedSecrets) Set(key string, value []byte) error   { return s.base.Set(s.prefix+key, value) }
func (s scopedSecrets) Delete(key string) error              { return s.base.Delete(s.prefix + key) }
