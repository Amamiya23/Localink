package components

import (
	"regexp"
	"strings"
)

var updateNoteLink = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
var updateInline = strings.NewReplacer("**", "", "__", "", "`", "")

// PlainUpdateNotes accepts both MyGo's combined notes and a full GitHub release body.
func PlainUpdateNotes(markdown string) string {
	var lines []string
	guide := false
	for raw := range strings.SplitSeq(markdown, "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(line, "## "):
			guide = false
		case line == "### 下载指南":
			guide = true
			continue
		case guide || strings.HasPrefix(line, ">"):
			continue
		}
		if heading := strings.TrimLeft(line, "#"); strings.HasPrefix(heading, " ") {
			line = strings.TrimSpace(heading)
		}
		if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") || strings.HasPrefix(line, "+ ") {
			line = "• " + strings.TrimSpace(line[2:])
		}
		line = updateInline.Replace(updateNoteLink.ReplaceAllString(line, "$1"))
		if line == "" && (len(lines) == 0 || lines[len(lines)-1] == "") {
			continue
		}
		lines = append(lines, line)
	}
	if notes := strings.TrimSpace(strings.Join(lines, "\n")); notes != "" {
		return notes
	}
	return "包含体验优化与问题修复"
}
