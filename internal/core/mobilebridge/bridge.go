// Package mobilebridge defines the boundary between the Go core and native mobile services.
package mobilebridge

import (
	"context"
	"errors"
	"image"
	"io"
	"strings"
)

// NativeFileRef identifies a file without copying it. Temporary references are
// readable for this handoff only and are copied to managed staging on send.
type NativeFileRef struct {
	Locator, Name, MIME string
	Width, Height       int64
	Thumbnail           []byte // Optional WebP, up to 320 px and 64 KiB.
	PersistentSAF       bool
	Temporary           bool
}

type SharePayload struct {
	Text  string
	Files []NativeFileRef
}

type MediaWriteHandle string

var ErrUnsupported = errors.New("native mobile operation is unavailable")

type Bridge interface {
	PickMedia(context.Context) ([]NativeFileRef, error)
	PickDocuments(context.Context) ([]NativeFileRef, error)
	ReleaseSAF(context.Context, string) error
	ReadChunk(ctx context.Context, locator string, offset int64, length int) ([]byte, error)
	QuickFingerprint(ctx context.Context, locator string) (fingerprint string, size, mtimeNS int64, err error)
	BeginMediaStoreWrite(ctx context.Context, name, mime string) (MediaWriteHandle, error)
	WriteChunk(context.Context, MediaWriteHandle, []byte) error
	CommitMediaStoreWrite(context.Context, MediaWriteHandle) (string, error)
	AbortMediaStoreWrite(context.Context, MediaWriteHandle) error
	CommitToPhotoLibrary(ctx context.Context, partPath string, isVideo bool) (string, error)
	StartTransferService(summary string, progress float32)
	StopTransferService()
	BeginBackgroundTask() string
	EndBackgroundTask(id string)
	ConsumePendingShares(context.Context) ([]SharePayload, error)
	SupportsAlbumDirectWrite() bool
	SupportsCameraQR() bool
	HasNativePasteControl() bool
}

// CameraQR is implemented by bridges that expose an interactive native scanner.
type CameraQR interface {
	ScanPairingQR(context.Context) (string, error)
}

// PasteControl receives the payload chosen using the platform paste control.
type PasteControl interface {
	Paste(context.Context) (SharePayload, error)
}

type OpenFile interface {
	OpenFile(ctx context.Context, locator, mime string) error
}

// OpenLocalFile hands an application-owned filesystem path to the native viewer.
type OpenLocalFile interface {
	OpenLocalFile(ctx context.Context, path, mime string) error
}

// ImagePreviewer decodes the original at a display-sized resolution using the platform codecs.
type ImagePreviewer interface {
	DecodeImagePreview(ctx context.Context, locator string, maxSide int) (image.Image, error)
}

func IsNativeLocator(locator string) bool {
	scheme, _, ok := strings.Cut(locator, "://")
	return ok && len(scheme) > 1 && !strings.ContainsAny(scheme, `/\`)
}

// ChunkReader adapts a native locator to the core's bounded streaming reads.
type ChunkReader struct {
	Context context.Context
	Bridge  Bridge
	Locator string
	offset  int64
}

func (r *ChunkReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if err := r.Context.Err(); err != nil {
		return 0, err
	}
	data, err := r.Bridge.ReadChunk(r.Context, r.Locator, r.offset, len(p))
	if len(data) > len(p) {
		return 0, errors.New("native read exceeded the requested size")
	}
	n := copy(p, data)
	r.offset += int64(n)
	if n == 0 && err == nil {
		err = io.EOF
	}
	return n, err
}

// Unavailable can be embedded by adapters to supply unsupported operations.
type Unavailable struct{}

func (Unavailable) PickMedia(context.Context) ([]NativeFileRef, error) { return nil, ErrUnsupported }
func (Unavailable) PickDocuments(context.Context) ([]NativeFileRef, error) {
	return nil, ErrUnsupported
}
func (Unavailable) ReleaseSAF(context.Context, string) error { return ErrUnsupported }
func (Unavailable) ReadChunk(context.Context, string, int64, int) ([]byte, error) {
	return nil, ErrUnsupported
}
func (Unavailable) QuickFingerprint(context.Context, string) (string, int64, int64, error) {
	return "", 0, 0, ErrUnsupported
}
func (Unavailable) BeginMediaStoreWrite(context.Context, string, string) (MediaWriteHandle, error) {
	return "", ErrUnsupported
}
func (Unavailable) WriteChunk(context.Context, MediaWriteHandle, []byte) error { return ErrUnsupported }
func (Unavailable) CommitMediaStoreWrite(context.Context, MediaWriteHandle) (string, error) {
	return "", ErrUnsupported
}
func (Unavailable) AbortMediaStoreWrite(context.Context, MediaWriteHandle) error {
	return ErrUnsupported
}
func (Unavailable) CommitToPhotoLibrary(context.Context, string, bool) (string, error) {
	return "", ErrUnsupported
}
func (Unavailable) StartTransferService(string, float32) {}
func (Unavailable) StopTransferService()                 {}
func (Unavailable) BeginBackgroundTask() string          { return "" }
func (Unavailable) EndBackgroundTask(string)             {}
func (Unavailable) ConsumePendingShares(context.Context) ([]SharePayload, error) {
	return nil, nil
}
func (Unavailable) SupportsAlbumDirectWrite() bool { return false }
func (Unavailable) SupportsCameraQR() bool         { return false }
func (Unavailable) HasNativePasteControl() bool    { return false }
