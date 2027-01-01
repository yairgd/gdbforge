package gdb

import (
	"github.com/yairgd/gdbforge/internal/gdbforge/mitext"
	"strings"
)

type GdbState int

const (
	Done GdbState = iota
	Error
	Running
)

// ExtractMIField returns the decoded value of the first key="value" in line, or "".
func ExtractMIField(line, key string) string {
	_, rest, ok := strings.Cut(line, key+"=\"")
	if !ok {
		return ""
	}
	end := 0
	for end < len(rest) && rest[end] != '"' {
		if rest[end] == '\\' {
			end++ // the escaped character may be a quote
		}
		end++
	}
	return DecodeMIString(rest[:min(end, len(rest))])
}

func ExpandTabs(s string, tabSize int) string {
	var result strings.Builder
	col := 0

	for _, r := range s {
		if r == '\t' {
			spaces := tabSize - (col % tabSize)
			result.WriteString(strings.Repeat(" ", spaces))
			col += spaces
		} else {
			result.WriteRune(r)
			col++
		}
	}

	return result.String()
}

func DecodeMIString(raw string) string {
	return mitext.DecodeMIString(raw)
}
