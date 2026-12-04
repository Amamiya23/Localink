package main

import (
	"math"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

const (
	fixtureCount = 1200
	compoundID   = 1
	galleryWidth = 464
	galleryGap   = 6
	fileHeight   = 52
)

type filter int

const (
	all filter = iota
	textOnly
	linksOnly
	imagesOnly
	filesOnly
)

var filters = [...]string{"全部", "文本", "链接", "图片", "文件"}

type fileState string

const (
	ready      fileState = "READY"
	localRef   fileState = "LOCAL_REF"
	remoteOnly fileState = "REMOTE_ONLY"
)

type attachment struct {
	name, path string
	size       int64
	state      fileState
}

type photo struct {
	attachment
	width, height int
	bitmap        *ui.Bitmap
}

type galleryRow struct {
	first, count  int
	width, height float32
}

type message struct {
	id           int
	body         string
	links, codes []string
	file         *attachment
	photos       []*photo
	gallery      []galleryRow
	local        bool
}

var (
	urlPattern = regexp.MustCompile(`(?i)https?://[^\s<>"'` + "`" + `，。！？；、“”‘’《》〈〉【】（）「」『』]+`)
	otpPattern = regexp.MustCompile(`(?i)(验证码|提取码|校验码|\b(?:otp|passcode|verification code|access code)\b)[\p{Zs}\t]*[:：=]?[\p{Zs}\t]*([a-z0-9]+)\b`)
)

func textMessage(id int, body string) message {
	body = strings.TrimSpace(body)
	m := message{id: id, body: body}
	for _, raw := range urlPattern.FindAllString(body, -1) {
		raw = strings.TrimRight(raw, ".,;:!?")
		for strings.HasSuffix(raw, ")") && strings.Count(raw, ")") > strings.Count(raw, "(") {
			raw = strings.TrimSuffix(raw, ")")
		}
		for strings.HasSuffix(raw, "]") && strings.Count(raw, "]") > strings.Count(raw, "[") {
			raw = strings.TrimSuffix(raw, "]")
		}
		u, err := url.Parse(raw)
		if err == nil && u.Hostname() != "" && !slices.Contains(m.links, raw) {
			m.links = append(m.links, raw)
		}
	}
	// Ignore codes embedded in URL query strings or paths.
	codeBody := urlPattern.ReplaceAllString(body, " ")
	for _, match := range otpPattern.FindAllStringSubmatch(codeBody, -1) {
		code := match[2]
		isExtraction := match[1] == "提取码" || strings.EqualFold(match[1], "access code")
		if len(code) >= 4 && len(code) <= 8 && (isExtraction || strings.ContainsAny(code, "0123456789")) &&
			!slices.Contains(m.codes, code) {
			m.codes = append(m.codes, code)
		}
	}
	return m
}

func imageMessage(id int, photos []*photo) message {
	return message{id: id, photos: photos, gallery: layoutGallery(photos)}
}

func layoutGallery(photos []*photo) []galleryRow {
	var rows []galleryRow
	visible := min(len(photos), 4)
	for first := 0; first < visible; {
		count := visible
		if visible == 4 {
			count = 2
		}
		width := float32(galleryWidth-(count-1)*galleryGap) / float32(count)
		var height float32
		for _, p := range photos[first : first+count] {
			height = max(height, width*float32(p.height)/float32(p.width))
		}
		heightLimit := float32(186)
		if count == 1 {
			heightLimit = 268
		}
		height = float32(math.Round(float64(min(height, heightLimit))))
		rows = append(rows, galleryRow{first: first, count: count, width: width, height: max(height, 72)})
		first += count
	}
	return rows
}

func (m message) matches(f filter) bool {
	switch f {
	case all:
		return true
	case textOnly:
		return m.body != ""
	case linksOnly:
		return len(m.links) != 0
	case imagesOnly:
		return len(m.photos) != 0
	case filesOnly:
		return m.file != nil
	default:
		return false
	}
}

func matchingIndices(messages []message, f filter) []int {
	var result []int
	for i, m := range messages {
		if m.matches(f) {
			result = append(result, i)
		}
	}
	return result
}
