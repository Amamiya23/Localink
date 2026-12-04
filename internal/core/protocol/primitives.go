package protocol

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var uuidClock struct {
	sync.Mutex
	millis int64
	seq    uint16
}

func NewUUIDv7() string {
	var b [16]byte
	rand.Read(b[8:])
	uuidClock.Lock()
	now := time.Now().UnixMilli()
	if now > uuidClock.millis {
		uuidClock.millis, uuidClock.seq = now, 0
	} else if uuidClock.seq == 0xfff {
		uuidClock.millis++
		uuidClock.seq = 0
	} else {
		uuidClock.seq++
	}
	millis, seq := uint64(uuidClock.millis), uuidClock.seq
	uuidClock.Unlock()
	for i := 5; i >= 0; i-- {
		b[i] = byte(millis)
		millis >>= 8
	}
	b[6], b[7] = 0x70|byte(seq>>8), byte(seq)
	b[8] = 0x80 | b[8]&0x3f
	s := hex.EncodeToString(b[:])
	return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:]
}

func IsUUIDv7(value string) bool {
	if len(value) != 36 || value[14] != '7' || !strings.ContainsRune("89ab", rune(value[19])) ||
		value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' {
		return false
	}
	b, err := hex.DecodeString(strings.ReplaceAll(value, "-", ""))
	return err == nil && len(b) == 16
}

type HLC struct {
	mu      sync.Mutex
	millis  uint64
	logical uint32
	node    string
	now     func() time.Time
}

func NewHLC(node string) *HLC {
	return &HLC{node: node, now: time.Now}
}

func (h *HLC) Now() string { return h.advance(0, 0) }

func (h *HLC) Receive(remote string) (string, error) {
	millis, logical, err := parseHLC(remote)
	if err != nil {
		return "", err
	}
	return h.advance(millis, logical), nil
}

func parseHLC(v string) (uint64, uint32, error) {
	if len(v) < 24 || v != strings.ToLower(v) {
		return 0, 0, errors.New("invalid HLC timestamp")
	}
	millis, mErr := strconv.ParseUint(v[:16], 16, 64)
	logical, lErr := strconv.ParseUint(v[16:24], 16, 32)
	if mErr != nil || lErr != nil || millis > uint64(time.Now().Add(24*time.Hour).UnixMilli()) {
		return 0, 0, errors.New("invalid HLC timestamp")
	}
	return millis, uint32(logical), nil
}

func (h *HLC) advance(remoteMS uint64, remoteLogical uint32) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now
	if h.now != nil {
		now = h.now
	}
	wall := uint64(max(0, now().UnixMilli()))
	millis := max(wall, h.millis, remoteMS)
	var logical uint64
	if millis == h.millis {
		logical = uint64(h.logical) + 1
	}
	if millis == remoteMS {
		logical = max(logical, uint64(remoteLogical)+1)
	}
	h.millis, h.logical = millis+(logical>>32), uint32(logical)
	return fmt.Sprintf("%016x%08x%s", h.millis, h.logical, h.node)
}

var (
	urlPattern = regexp.MustCompile(`(?i)https?://[^\s\x00-\x20<>"“”‘’，。！？；、]+`)
	otpPattern = regexp.MustCompile(`(?i)(?:验证码|提取码|校验码|短口令|verification\s+code|passcode|otp)\s*(?:为|是|is\b)?\s*[:：=]?\s*([a-z0-9]{4,8})\b`)
)

func ExtractURLsAndOTP(text string) ([]string, string) {
	var urls []string
	seen := make(map[string]bool)
	for _, candidate := range urlPattern.FindAllString(text, -1) {
		candidate = strings.TrimRight(candidate, ".,;!?'`]")
		for strings.HasSuffix(candidate, ")") && strings.Count(candidate, ")") > strings.Count(candidate, "(") {
			candidate = strings.TrimSuffix(candidate, ")")
		}
		if parsed, err := url.Parse(candidate); err == nil && parsed.Hostname() != "" && !seen[candidate] {
			seen[candidate] = true
			urls = append(urls, candidate)
		}
	}
	if match := otpPattern.FindStringSubmatch(text); match != nil {
		return urls, match[1]
	}
	return urls, ""
}
