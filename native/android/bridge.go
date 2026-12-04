//go:build android

package android

import (
	"context"
	"image"
	"image/png"
	"net"
	"net/netip"
	"os"

	"github.com/egoist/mygo"
	"localink/internal/core/mobilebridge"
	"localink/internal/platform"
	"localink/native/internal/mobilecall"
)

var client = mobilecall.Client{Plugin: mygo.Native("localinkAndroid")}

type bridge struct{ mobilebridge.Unavailable }

var (
	_ mobilebridge.Bridge         = bridge{}
	_ mobilebridge.CameraQR       = bridge{}
	_ mobilebridge.OpenFile       = bridge{}
	_ mobilebridge.OpenLocalFile  = bridge{}
	_ mobilebridge.ImagePreviewer = bridge{}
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

func (bridge) ReleaseSAF(ctx context.Context, locator string) error {
	return client.Call(ctx, "releaseSAF", map[string]string{"locator": locator}, nil)
}

func (bridge) ReadChunk(ctx context.Context, locator string, offset int64, length int) ([]byte, error) {
	return client.ReadChunk(ctx, locator, offset, length)
}

func (bridge) QuickFingerprint(ctx context.Context, locator string) (string, int64, int64, error) {
	return client.QuickFingerprint(ctx, locator)
}

func (bridge) BeginMediaStoreWrite(ctx context.Context, name, mime string) (mobilebridge.MediaWriteHandle, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var handle mobilebridge.MediaWriteHandle
	err := client.Call(context.WithoutCancel(ctx), "beginMediaWrite", map[string]string{"name": name, "mime": mime}, &handle)
	return handle, err
}

func (bridge) WriteChunk(ctx context.Context, handle mobilebridge.MediaWriteHandle, data []byte) error {
	for len(data) > 0 {
		n := min(len(data), mobilecall.WireChunk)
		if err := client.Call(ctx, "writeChunk", struct {
			Handle mobilebridge.MediaWriteHandle `json:"handle"`
			Data   []byte                        `json:"data"`
		}{handle, data[:n]}, nil); err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}

func (bridge) CommitMediaStoreWrite(ctx context.Context, handle mobilebridge.MediaWriteHandle) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var locator string
	err := client.Call(context.WithoutCancel(ctx), "commitMediaWrite", map[string]mobilebridge.MediaWriteHandle{"handle": handle}, &locator)
	return locator, err
}

func (bridge) AbortMediaStoreWrite(ctx context.Context, handle mobilebridge.MediaWriteHandle) error {
	return client.Call(ctx, "abortMediaWrite", map[string]mobilebridge.MediaWriteHandle{"handle": handle}, nil)
}

func (bridge) StartTransferService(summary string, progress float32) {
	_ = client.Call(context.Background(), "startTransfer", map[string]any{"summary": summary, "progress": progress}, nil)
}

func (bridge) StopTransferService() {
	_ = client.Call(context.Background(), "stopTransfer", nil, nil)
}

func (bridge) ConsumePendingShares(ctx context.Context) ([]mobilebridge.SharePayload, error) {
	var shares []mobilebridge.SharePayload
	err := client.Call(ctx, "consumeShares", nil, &shares)
	return shares, err
}

func (bridge) SupportsAlbumDirectWrite() bool { return true } // minSdk 29 provides pending MediaStore writes.

func (bridge) SupportsCameraQR() bool { return true }

func (bridge) ScanPairingQR(ctx context.Context) (string, error) {
	var value string
	err := client.Call(ctx, "scanQR", nil, &value)
	return value, err
}

func (bridge) OpenFile(ctx context.Context, locator, mime string) error {
	return client.Call(ctx, "openFile", map[string]string{"locator": locator, "mime": mime}, nil)
}

func (b bridge) OpenLocalFile(ctx context.Context, path, mime string) error {
	return b.OpenFile(ctx, path, mime)
}

func (bridge) DecodeImagePreview(ctx context.Context, locator string, maxSide int) (image.Image, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	file, err := os.CreateTemp("", "localink-preview-*.png")
	if err != nil {
		return nil, err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	// Wait for the native writer before removing the temporary file.
	err = client.Call(context.WithoutCancel(ctx), "decodeImagePreview", map[string]any{
		"locator": locator, "output": file.Name(), "maxSide": maxSide,
	}, nil)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return png.Decode(file)
}

func DeviceName(ctx context.Context) (string, error) {
	var name string
	err := client.Call(ctx, "deviceName", nil, &name)
	return name, err
}

func NetworkInterfaces(ctx context.Context) ([]platform.Interface, error) {
	var values []struct {
		Name      string
		Index     int
		Multicast bool
		Prefixes  []netip.Prefix
	}
	if err := client.Call(ctx, "networkInterfaces", nil, &values); err != nil {
		return nil, err
	}
	interfaces := make([]platform.Interface, 0, len(values))
	for _, value := range values {
		flags := net.FlagUp
		if value.Multicast {
			flags |= net.FlagMulticast
		}
		interfaces = append(interfaces, platform.Interface{
			Name: value.Name, Index: value.Index, Flags: flags, Prefixes: value.Prefixes,
		})
	}
	return interfaces, nil
}

func AcquireMulticast(ctx context.Context) error {
	return client.Call(ctx, "acquireMulticast", nil, nil)
}
func ReleaseMulticast(ctx context.Context) error {
	return client.Call(ctx, "releaseMulticast", nil, nil)
}
