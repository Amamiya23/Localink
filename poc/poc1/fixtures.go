package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"

	"github.com/egoist/mygo/ui"
)

const (
	maxPhotoBytes  = 32 << 20
	maxPhotoPixels = 20_000_000
)

type fixtures struct {
	files  []attachment
	photos []*photo
}

func createFixtures(dir string) (fixtures, error) {
	var f fixtures
	for _, sample := range []struct{ name, content string }{
		{"Localink 拖出样本.txt", "Localink PoC-1\n可从卡片将此文件拖到资源管理器。\n"},
		{"localink-sample.json", "{\"app\":\"Localink\",\"poc\":1}\n"},
	} {
		path := filepath.Join(dir, sample.name)
		if err := os.WriteFile(path, []byte(sample.content), 0600); err != nil {
			return fixtures{}, err
		}
		f.files = append(f.files, attachment{sample.name, path, int64(len(sample.content)), ready})
	}

	for i, sample := range []struct {
		width, height int
		color         uint32
	}{
		{640, 400, 0x0090ff}, {540, 460, 0x30a46c}, {640, 360, 0xe5484d},
		{500, 450, 0xffc53d}, {680, 400, 0x6e56cf}, {550, 400, 0x12a594},
	} {
		name := fmt.Sprintf("localink-%02d.png", i+1)
		path := filepath.Join(dir, name)
		img := numberedImage(sample.width, sample.height, i+1, sample.color)
		var data bytes.Buffer
		if err := png.Encode(&data, img); err != nil {
			return fixtures{}, err
		}
		if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
			return fixtures{}, err
		}
		file := attachment{name, path, int64(data.Len()), ready}
		f.photos = append(f.photos, &photo{file, sample.width, sample.height, ui.NewBitmap(img)})
	}
	f.files = append(f.files, f.photos[0].attachment)
	return f, nil
}

// The grid and large numeral give the lightbox recognizable details at each zoom.
func numberedImage(w, h, number int, hue uint32) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	paint := func(r image.Rectangle, c color.RGBA) {
		draw.Draw(img, r, image.NewUniform(c), image.Point{}, draw.Src)
	}
	base := color.RGBA{uint8(hue >> 16), uint8(hue >> 8), uint8(hue), 255}
	ink := color.RGBA{0x11, 0x11, 0x13, 255}
	light := color.RGBA{0xfc, 0xfc, 0xfd, 255}
	paint(img.Bounds(), base)
	mix := func(a, b uint8) uint8 { return uint8((int(a) + 3*int(b)) / 4) }
	grid := color.RGBA{mix(base.R, light.R), mix(base.G, light.G), mix(base.B, light.B), 255}
	for x := 16; x < w; x += 32 {
		paint(image.Rect(x, 16, x+1, h-16), grid)
	}
	for y := 16; y < h; y += 32 {
		paint(image.Rect(16, y, w-16, y+1), grid)
	}
	x, y := (w-78)/2, (h-132)/2
	paint(image.Rect(x-18, y-18, x+96, y+150), ink)
	segments := [...]image.Rectangle{
		image.Rect(12, 0, 66, 12), image.Rect(66, 12, 78, 60), image.Rect(66, 72, 78, 120),
		image.Rect(12, 120, 66, 132), image.Rect(0, 72, 12, 120), image.Rect(0, 12, 12, 60),
		image.Rect(12, 60, 66, 72),
	}
	digits := [...]uint8{0x3f, 0x06, 0x5b, 0x4f, 0x66, 0x6d, 0x7d}
	for i, r := range segments {
		if digits[number]&(1<<i) != 0 {
			paint(r.Add(image.Pt(x, y)), light)
		}
	}
	return img
}

func generateMessages(f fixtures) []message {
	messages := make([]message, 0, fixtureCount)
	compound := textMessage(compoundID, "复合测试气泡 · 先拖动选择这段正文，再试链接、验证码和文件拖出。\nSelect this line and copy it. 验证码：482619\nhttps://example.com/")
	compound.file = &f.files[0]
	messages = append(messages, compound)
	for id := 2; id <= fixtureCount; id++ {
		var m message
		switch id % 10 {
		case 0, 1:
			m = textMessage(id, fmt.Sprintf("第 %d 条 · 局域网收发测试。", id))
		case 2:
			m = textMessage(id, fmt.Sprintf("第 %d 条 · 这一段同时包含中文分词和 English words，看看连续滚动时的高度变化。\n\nThe conversation keeps its place as the next paragraph comes into view. 这里也可以用鼠标选中文字，或试试双击单词。\n\n最后一段 · 中文标点、数字 1234 和 mixed scripts。", id))
		case 3:
			m = textMessage(id, "链接 https://example.org/。提取码：a7K9")
		case 4:
			file := f.files[id%len(f.files)]
			file.state = localRef
			m = message{id: id, file: &file}
		case 5:
			file := attachment{name: "归档样本.zip", size: 128 << 20, state: remoteOnly}
			m = message{id: id, file: &file}
		case 6:
			m = imageMessage(id, f.photos[:2])
		case 7:
			m = imageMessage(id, f.photos[2:5])
		case 8:
			m = imageMessage(id, f.photos[:4+id%3])
		case 9:
			m = message{id: id, file: &f.files[id%len(f.files)]}
		}
		messages = append(messages, m)
	}
	return messages
}

func inspectDrop(path string) (message, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return message{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return message{}, err
	}
	file := attachment{info.Name(), path, info.Size(), localRef}
	if info.Mode().IsRegular() && info.Size() <= maxPhotoBytes {
		if img, _, err := openPhoto(path); err == nil {
			size := img.Bounds().Size()
			return imageMessage(0, []*photo{{file, size.X, size.Y, ui.NewBitmap(img)}}), nil
		}
	}
	return message{file: &file}, nil
}

func openPhoto(path string) (image.Image, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	config, _, err := image.DecodeConfig(io.LimitReader(f, maxPhotoBytes))
	if err != nil {
		return nil, "", err
	}
	if config.Width < 1 || config.Height < 1 || config.Width > maxPhotoPixels/config.Height {
		return nil, "", fmt.Errorf("图片尺寸超过预览上限")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, "", err
	}
	return image.Decode(io.LimitReader(f, maxPhotoBytes))
}
