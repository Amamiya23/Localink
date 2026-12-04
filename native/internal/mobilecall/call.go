//go:build android || ios

package mobilecall

import (
	"context"
	"errors"
	"io"
	"os"

	"github.com/egoist/mygo"
	"localink/internal/core/storage"
)

// Keep individual base64 JSON messages small even when a transfer reads 4 MiB.
const WireChunk = 256 << 10
const MaxChunk = 4 << 20

type Client struct{ Plugin *mygo.NativePlugin }

func (c Client) Call(ctx context.Context, method string, args, reply any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	err := c.Plugin.Call(ctx, method, args, reply)
	var native *mygo.NativeError
	if errors.As(err, &native) && native.Code == "NotFound" {
		return errors.Join(os.ErrNotExist, err)
	}
	return err
}

func (c Client) ReadChunk(ctx context.Context, locator string, offset int64, length int) ([]byte, error) {
	if offset < 0 || length < 0 || length > MaxChunk {
		return nil, errors.New("invalid native read range")
	}
	if length == 0 {
		return nil, nil
	}
	// A short read is valid for Bridge.ReadChunk. The consumer advances by the
	// number of bytes read, and the ReaderAt below fills its entire request.
	length = min(length, WireChunk)
	var data []byte
	err := c.Call(ctx, "readChunk", map[string]any{"locator": locator, "offset": offset, "length": length}, &data)
	if len(data) > length {
		return nil, errors.New("native read exceeded the requested size")
	}
	return data, err
}

func (c Client) QuickFingerprint(ctx context.Context, locator string) (string, int64, int64, error) {
	var stat struct{ Size, MtimeNS int64 }
	if err := c.Call(ctx, "stat", map[string]string{"locator": locator}, &stat); err != nil {
		return "", 0, 0, err
	}
	quick, err := storage.QuickFingerprintReader(chunkReaderAt{ctx, c, locator}, stat.Size, stat.MtimeNS)
	return quick, stat.Size, stat.MtimeNS, err
}

type chunkReaderAt struct {
	ctx     context.Context
	client  Client
	locator string
}

func (r chunkReaderAt) ReadAt(dst []byte, offset int64) (int, error) {
	n := 0
	for n < len(dst) {
		chunk, err := r.client.ReadChunk(r.ctx, r.locator, offset+int64(n), min(len(dst)-n, WireChunk))
		n += copy(dst[n:], chunk)
		if err != nil {
			return n, err
		}
		if len(chunk) == 0 {
			return n, io.EOF
		}
	}
	return n, nil
}
