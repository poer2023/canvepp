package nsview

import "strings"

// TextLayoutCache retains the paragraphs of one text item for one wrap
// width and font. Its layouts are immutable and can also be used for painting.
type TextLayoutCache struct {
	text       string
	font       Font
	wrap       float32
	layout     *TextLayout
	paragraphs map[string]*TextLayout
}

func (c *TextLayoutCache) Layout(text string, font Font, wrap float32, shape func(string, Font, float32) *TextLayout) *TextLayout {
	previous := c.paragraphs
	if c.font != font || c.wrap != wrap {
		previous = nil
	} else if c.layout != nil && c.text == text {
		return c.layout
	}

	parts := strings.Split(hardLineBreaks.Replace(text), "\n")
	paragraphs := make(map[string]*TextLayout, len(parts))
	var layout *TextLayout
	for _, part := range parts {
		paragraph := paragraphs[part]
		if paragraph == nil {
			paragraph = previous[part]
			if paragraph == nil {
				// A reused paragraph must not keep an entire old draft alive.
				paragraph = shape(strings.Clone(part), font, wrap)
			}
			paragraphs[part] = paragraph
		}
		if len(parts) == 1 {
			layout = paragraph
		} else {
			if layout == nil {
				layout = &TextLayout{font: paragraph.font, advance: paragraph.advance}
			}
			layout.lines = append(layout.lines, paragraph.lines...)
			layout.width = max(layout.width, paragraph.width)
		}
	}
	*c = TextLayoutCache{text: text, font: font, wrap: wrap, layout: layout, paragraphs: paragraphs}
	return layout
}
