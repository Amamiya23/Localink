package components

import (
	"regexp"

	"github.com/egoist/mygo/ui"
	"localink/internal/ui/theme"
)

func HighlightedText(c *ui.Context, p theme.Palette, text string, matcher *regexp.Regexp) ui.Element {
	if matcher == nil {
		return ui.Text(c, text).MinWidth(0)
	}
	matches := matcher.FindAllStringIndex(text, -1)
	if len(matches) == 0 {
		return ui.Text(c, text).MinWidth(0)
	}
	spans := make([]ui.Span, 0, len(matches)*2+1)
	start := 0
	for _, indices := range matches {
		if start < indices[0] {
			spans = append(spans, ui.Span{Text: text[start:indices[0]]})
		}
		spans = append(spans, ui.Span{Text: text[indices[0]:indices[1]], Background: p.BlueBG, Weight: 650, Radius: 3})
		start = indices[1]
	}
	if start < len(text) {
		spans = append(spans, ui.Span{Text: text[start:]})
	}
	return ui.RichText(c, spans...).MinWidth(0)
}
