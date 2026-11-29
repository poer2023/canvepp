package notedoc

import (
	"regexp"
	"strconv"
	"strings"
)

const (
	markPrefix = `<mark data-hl="`
	markSuffix = `">`
	markClose  = "</mark>"
	filePrefix = "file-ref:"
)

var highlightNames = [...]string{"", "yellow", "rose", "mint", "sky", "lavender", "gray"}

func highlightToken(text string) (color Highlight, size int, closing bool) {
	switch {
	case strings.HasPrefix(text, "=="):
		return HighlightYellow, 2, false
	case strings.HasPrefix(text, markClose):
		return NoHighlight, len(markClose), true
	case strings.HasPrefix(text, markPrefix):
		for i, name := range highlightNames[1:] {
			if strings.HasPrefix(text[len(markPrefix):], name+markSuffix) {
				return Highlight(i + 1), len(markPrefix) + len(name) + len(markSuffix), false
			}
		}
	}
	return NoHighlight, 0, false
}

var (
	imageSource      = regexp.MustCompile(`^note-asset:[0-9a-f]{64}\.(png|jpe?g|webp|gif)$`)
	imageLine        = regexp.MustCompile(`^!\[((?:\\.|[^\\\]])*)\]\(([^\s)]+)(?:\s+(?:"([^"]*)"|'([^']*)'))?\)$`)
	fileID           = regexp.MustCompile(`^file_[a-zA-Z0-9_-]{1,64}$`)
	richTextEntities = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&")
	richTextEscape   = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
)

var imageAlignNames = [...]string{"center", "left", "right", "full"}

func parseImage(line string) *ImageAttrs {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "![") {
		return nil
	}
	match := imageLine.FindStringSubmatch(line)
	if match == nil || !imageSource.MatchString(match[2]) {
		return nil
	}
	image := &ImageAttrs{Src: match[2], Alt: richTextEntities.Replace(unescapeInline(match[1], false))}
	for _, field := range strings.Fields(match[3] + match[4]) {
		key, value, _ := strings.Cut(field, "=")
		switch key {
		case "w", "width":
			if width, err := strconv.Atoi(value); err == nil {
				image.Width = min(1600, max(120, width))
			}
		case "align":
			for i, name := range imageAlignNames {
				if value == name {
					image.Align = ImageAlign(i)
					break
				}
			}
		}
	}
	return image
}

func writeImage(out *strings.Builder, image ImageAttrs) {
	out.WriteString("![")
	writeLiteral(out, richTextEscape.Replace(image.Alt), "\\[]", -1)
	out.WriteString("](")
	out.WriteString(image.Src)
	if image.Width != 0 || image.Align != AlignCenter {
		out.WriteString(` "`)
		if image.Width != 0 {
			out.WriteString("w=")
			out.WriteString(strconv.Itoa(image.Width))
			out.WriteByte(' ')
		}
		out.WriteString("align=")
		out.WriteString(imageAlignNames[image.Align])
		out.WriteByte('"')
	}
	out.WriteByte(')')
}

// FileRefID returns the stored local file ID, or an empty string for a link
// that is not a valid file reference.
func FileRefID(link string) string {
	id, ok := strings.CutPrefix(link, filePrefix)
	if ok && fileID.MatchString(id) {
		return id
	}
	return ""
}

func normalizeLink(link string) string {
	trimmed := strings.TrimSpace(link)
	if len(trimmed) < len(filePrefix) || !strings.EqualFold(trimmed[:len(filePrefix)], filePrefix) {
		return link
	}
	if FileRefID(trimmed) != "" {
		return trimmed
	}
	return "#"
}

func normalizeHighlight(color Highlight) Highlight {
	if color > HighlightGray {
		return NoHighlight
	}
	return color
}

func normalizeImage(image ImageAttrs) ImageAttrs {
	if image.Width != 0 {
		image.Width = min(1600, max(120, image.Width))
	}
	if image.Align > AlignFull {
		image.Align = AlignCenter
	}
	if strings.ContainsAny(image.Alt, "\r\n") {
		image.Alt = strings.ReplaceAll(normalizeNewlines(image.Alt), "\n", " ")
	}
	return image
}
