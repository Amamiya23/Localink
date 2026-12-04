package mobilebridge

import (
	"context"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"localink/internal/core/storage"
)

type Preview struct {
	Unavailable
	Parent *mygo.Window
}

func (p *Preview) PickMedia(ctx context.Context) ([]NativeFileRef, error) {
	return p.pick(ctx, "相册媒体", []mygo.FileFilter{{Name: "图片和视频", Extensions: []string{
		"png", "jpg", "jpeg", "webp", "gif", "heic", "mp4", "mov", "mkv", "webm",
	}}})
}

func (p *Preview) PickDocuments(ctx context.Context) ([]NativeFileRef, error) {
	return p.pick(ctx, "选择文件", nil)
}

func (p *Preview) pick(ctx context.Context, title string, filters []mygo.FileFilter) ([]NativeFileRef, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: title, Parent: p.Parent, Multiple: true, Filters: filters})
	if err != nil {
		return nil, err
	}
	refs := make([]NativeFileRef, 0, len(paths))
	for _, path := range paths {
		refs = append(refs, NativeFileRef{Locator: path, Name: filepath.Base(path)})
	}
	return refs, ctx.Err()
}

func (*Preview) ReadChunk(ctx context.Context, locator string, offset int64, length int) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := os.Open(locator)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, length)
	n, err := f.ReadAt(buf, offset)
	return buf[:n], err
}

func (*Preview) QuickFingerprint(ctx context.Context, locator string) (string, int64, int64, error) {
	if err := ctx.Err(); err != nil {
		return "", 0, 0, err
	}
	f, err := os.Open(locator)
	if err != nil {
		return "", 0, 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", 0, 0, err
	}
	size, mtime := info.Size(), info.ModTime().UnixNano()
	quick, err := storage.QuickFingerprintReader(f, size, mtime)
	return quick, size, mtime, err
}
