package summary

import (
	"strings"
	"unicode/utf8"

	"linkbook/linkprocessing"
)

func articleText(doc linkprocessing.Document) string {
	const maxBytes = 24 * 1024
	var text strings.Builder
	write := func(s string) {
		if remaining := maxBytes - text.Len(); len(s) > remaining {
			for !utf8.RuneStart(s[remaining]) {
				remaining--
			}
			s = s[:remaining]
		}
		text.WriteString(s)
	}
	var walk func([]linkprocessing.Block)
	walk = func(blocks []linkprocessing.Block) {
		for _, block := range blocks {
			if text.Len() >= maxBytes-utf8.UTFMax {
				return
			}
			write(block.Text)
			for _, item := range block.Items {
				write(item)
				write("\n")
			}
			walk(block.Children)
			switch block.Kind {
			case "strong", "em", "link", "inline_code", "text":
			default:
				write("\n")
			}
		}
	}
	walk(doc.Blocks)
	return strings.TrimSpace(text.String())
}
