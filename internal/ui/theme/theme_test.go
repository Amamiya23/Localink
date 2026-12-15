package theme

import (
	"math"
	"testing"

	"github.com/egoist/mygo/style"
)

func TestAppearanceResolutionAndPrimaryContrast(t *testing.T) {
	for _, test := range []struct {
		mode             string
		systemDark, dark bool
	}{{System, false, false}, {System, true, true}, {Light, true, false}, {Dark, false, true}} {
		p := Resolve(test.mode, test.systemDark)
		if p.Widgets().Dark != test.dark {
			t.Fatalf("Resolve(%q, %v) has dark = %v", test.mode, test.systemDark, p.Widgets().Dark)
		}
		if p.Widgets().AccentText != p.AccentFG || p.Widgets().Background != p.BGApp {
			t.Fatal("MyGo palette mapping lost the foreground or background")
		}
		for _, bg := range []style.Color{p.Accent, p.AccentHover} {
			dark, light := luminance(bg), luminance(p.AccentFG)
			ratio := (max(dark, light) + .05) / (min(dark, light) + .05)
			if ratio < 4.5 {
				t.Fatalf("primary button contrast %.2f:1", ratio)
			}
		}
		for _, bg := range []style.Color{p.BlueBG, p.BlueHover, p.BluePressed} {
			dark, light := luminance(bg), luminance(p.BlueInk)
			if ratio := (max(dark, light) + .05) / (min(dark, light) + .05); ratio < 4.5 {
				t.Fatalf("OTP capsule contrast %.2f:1", ratio)
			}
		}
		if p.DockBG.A != 0xe6 || p.Scrim.A == 0xff {
			t.Fatal("overlay alpha lost")
		}
	}
}

func luminance(c style.Color) float64 {
	linear := func(v uint8) float64 {
		s := float64(v) / 255
		if s <= .04045 {
			return s / 12.92
		}
		return math.Pow((s+.055)/1.055, 2.4)
	}
	return .2126*linear(c.R) + .7152*linear(c.G) + .0722*linear(c.B)
}
