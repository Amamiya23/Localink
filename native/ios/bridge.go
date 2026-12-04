//go:build ios

package ios

import (
	"context"
	"errors"

	"github.com/egoist/mygo"
	"localink/internal/core/mobilebridge"
	"localink/native/internal/mobilecall"
	"localink/native/internal/sharequeue"
)

var client = mobilecall.Client{Plugin: mygo.Native("localinkIOS")}

type bridge struct{ mobilebridge.Unavailable }

var (
	_ mobilebridge.Bridge       = bridge{}
	_ mobilebridge.CameraQR     = bridge{}
	_ mobilebridge.PasteControl = bridge{}
	_ mobilebridge.OpenFile     = bridge{}
)

func New() mobilebridge.Bridge { return bridge{} }

func (bridge) PickMedia(ctx context.Context) ([]mobilebridge.NativeFileRef, error) {
	var refs []mobilebridge.NativeFileRef
	err := client.Call(ctx, "pickMedia", nil, &refs)
	return refs, err
}

func (bridge) PickDocuments(ctx context.Context) ([]mobilebridge.NativeFileRef, error) {
	var refs []mobilebridge.NativeFileRef
	err := client.Call(ctx, "pickDocuments", nil, &refs)
	return refs, err
}

func (bridge) ReadChunk(ctx context.Context, locator string, offset int64, length int) ([]byte, error) {
	return client.ReadChunk(ctx, locator, offset, length)
}

func (bridge) QuickFingerprint(ctx context.Context, locator string) (string, int64, int64, error) {
	return client.QuickFingerprint(ctx, locator)
}

func (b bridge) CommitToPhotoLibrary(ctx context.Context, path string, video bool) (string, error) {
	return b.CommitNamedPhoto(ctx, path, "", "", video)
}

func (bridge) CommitNamedPhoto(ctx context.Context, path, name, mime string, video bool) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var locator string
	err := client.Call(context.WithoutCancel(ctx), "commitPhoto", map[string]any{
		"path": path, "name": name, "mime": mime, "video": video,
	}, &locator)
	return locator, err
}

func (bridge) BeginBackgroundTask() string {
	var id string
	_ = client.Call(context.Background(), "beginBackground", nil, &id)
	return id
}

func (bridge) EndBackgroundTask(id string) {
	_ = client.Call(context.Background(), "endBackground", map[string]string{"id": id}, nil)
}

func (bridge) ConsumePendingShares(ctx context.Context) ([]mobilebridge.SharePayload, error) {
	var root string
	if err := client.Call(ctx, "shareQueueRoot", nil, &root); err != nil {
		return nil, err
	}
	if root == "" {
		return nil, nil
	}
	return sharequeue.Consume(root)
}

func (bridge) SupportsAlbumDirectWrite() bool { return true }
func (bridge) SupportsCameraQR() bool         { return true }
func (bridge) HasNativePasteControl() bool    { return true }

func (bridge) ScanPairingQR(ctx context.Context) (string, error) {
	var value string
	err := client.Call(ctx, "scanQR", nil, &value)
	return value, err
}

func (bridge) Paste(ctx context.Context) (mobilebridge.SharePayload, error) {
	var payload mobilebridge.SharePayload
	err := client.Call(ctx, "paste", nil, &payload)
	var native *mygo.NativeError
	if errors.As(err, &native) && native.Code == "Cancelled" {
		err = context.Canceled
	}
	return payload, err
}

func (bridge) OpenFile(ctx context.Context, locator, mime string) error {
	return client.Call(ctx, "openFile", map[string]string{"locator": locator, "mime": mime}, nil)
}
