package notedoc

import "strings"

const allMarks = Bold | Italic | Strike | Code

func (k BlockKind) isList() bool {
	return k == Bullet || k == Ordered || k == Task
}

func blockStyle(kind BlockKind, level int, checked bool) Block {
	switch {
	case kind == Heading:
		return Block{Kind: kind, Level: min(max(level, 1), 3)}
	case kind.isList():
		return Block{Kind: kind, Level: min(max(level, 0), 1), Checked: kind == Task && checked}
	default:
		return Block{}
	}
}

func sameStyle(a, b Run) bool {
	return a.Marks == b.Marks && a.Link == b.Link && a.Highlight == b.Highlight
}

// appendRun owns dst. Text is immutable and shared with the original runs
// unless adjacent pieces of the same style need to be joined.
func appendRun(dst []Run, run Run) []Run {
	if run.Text == "" {
		return dst
	}
	if n := len(dst); n != 0 && sameStyle(dst[n-1], run) {
		dst[n-1].Text += run.Text
		return dst
	}
	return append(dst, run)
}

type runBuilder struct {
	runs  []Run
	text  strings.Builder
	style Run
}

func (b *runBuilder) append(run Run) {
	if run.Text == "" {
		return
	}
	if b.style.Text == "" || !sameStyle(b.style, run) {
		b.flush()
		b.style = run
		return
	}
	if b.text.Len() == 0 {
		b.text.WriteString(b.style.Text)
	}
	b.text.WriteString(run.Text)
}

func (b *runBuilder) flush() {
	if b.style.Text == "" {
		return
	}
	if b.text.Len() != 0 {
		b.style.Text = b.text.String()
	}
	b.runs = append(b.runs, b.style)
	b.style = Run{}
	b.text.Reset()
}

func (b *runBuilder) take() []Run {
	b.flush()
	runs := b.runs
	b.runs = nil
	return runs
}

// Normalize returns a document with at least one block, valid block metadata,
// no line breaks within blocks, and merged, nonempty runs.
func (d Doc) Normalize() Doc {
	blocks := make([]Block, 0, max(1, len(d.Blocks)))
	for _, src := range d.Blocks {
		if src.Kind == Image && src.Image != nil && imageSource.MatchString(src.Image.Src) {
			image := normalizeImage(*src.Image)
			blocks = append(blocks, Block{Kind: Image, Image: &image})
			continue
		}
		style := blockStyle(src.Kind, src.Level, src.Checked)
		var runs runBuilder
		afterCR := false
		for _, run := range src.Runs {
			if run.Text == "" {
				continue
			}
			run.Marks &= allMarks
			run.Highlight = normalizeHighlight(run.Highlight)
			run.Link = normalizeLink(run.Link)
			if afterCR && run.Text[0] == '\n' {
				run.Text = run.Text[1:]
			}
			afterCR = false
			for {
				i := strings.IndexAny(run.Text, "\r\n")
				if i < 0 {
					runs.append(run)
					break
				}
				piece := run
				piece.Text = run.Text[:i]
				runs.append(piece)
				block := style
				block.Runs = runs.take()
				blocks = append(blocks, block)

				if run.Text[i] == '\r' {
					i++
					if i == len(run.Text) {
						afterCR = true
					} else if run.Text[i] == '\n' {
						i++
					}
				} else {
					i++
				}
				run.Text = run.Text[i:]
			}
		}
		style.Runs = runs.take()
		blocks = append(blocks, style)
	}
	if len(blocks) == 0 {
		blocks = append(blocks, Block{})
	}
	return Doc{Blocks: blocks}
}

func (d Doc) isNormalized() bool {
	for _, block := range d.Blocks {
		if block.Kind == Image {
			if block.Image == nil || block.Level != 0 || block.Checked || block.Runs != nil ||
				!imageSource.MatchString(block.Image.Src) || normalizeImage(*block.Image) != *block.Image {
				return false
			}
			continue
		}
		style := blockStyle(block.Kind, block.Level, block.Checked)
		if block.Kind != style.Kind || block.Level != style.Level || block.Checked != style.Checked || block.Image != nil {
			return false
		}
		for i, run := range block.Runs {
			if run.Text == "" || run.Marks&^allMarks != 0 || strings.ContainsAny(run.Text, "\r\n") ||
				normalizeHighlight(run.Highlight) != run.Highlight || normalizeLink(run.Link) != run.Link ||
				i > 0 && sameStyle(block.Runs[i-1], run) {
				return false
			}
		}
	}
	return len(d.Blocks) > 0
}

// PlainText returns the text of the block without markers.
func (b Block) PlainText() string {
	if b.Kind == Image && b.Image != nil {
		return b.Image.Alt
	}
	switch len(b.Runs) {
	case 0:
		return ""
	case 1:
		return b.Runs[0].Text
	}
	var text strings.Builder
	text.Grow(b.positionLen())
	for _, run := range b.Runs {
		text.WriteString(run.Text)
	}
	return text.String()
}

func (b Block) positionLen() int {
	if b.Kind == Image {
		return 1
	}
	n := 0
	for _, run := range b.Runs {
		n += len(run.Text)
	}
	return n
}

// plainTextBytes includes block separators and image descriptions. Markdown
// uses this as a lower bound, growing further for markup and escaping.
func (d Doc) plainTextBytes() int {
	n := max(0, len(d.Blocks)-1)
	for _, block := range d.Blocks {
		if block.Kind == Image && block.Image != nil {
			n += len(block.Image.Alt)
			continue
		}
		for _, run := range block.Runs {
			n += len(run.Text)
		}
	}
	return n
}

// PlainText joins the block text with newlines.
func (d Doc) PlainText() string {
	if len(d.Blocks) == 1 {
		return d.Blocks[0].PlainText()
	}
	var text strings.Builder
	text.Grow(d.plainTextBytes())
	for i, block := range d.Blocks {
		if i > 0 {
			text.WriteByte('\n')
		}
		if block.Kind == Image && block.Image != nil {
			text.WriteString(block.Image.Alt)
			continue
		}
		for _, run := range block.Runs {
			text.WriteString(run.Text)
		}
	}
	return text.String()
}

func normalizeNewlines(text string) string {
	if !strings.ContainsRune(text, '\r') {
		return text
	}
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
}

// FromPlainText creates paragraphs from literal text, including empty lines.
func FromPlainText(text string) Doc {
	lines := strings.Split(normalizeNewlines(text), "\n")
	blocks := make([]Block, len(lines))
	for i, line := range lines {
		if line != "" {
			blocks[i].Runs = []Run{{Text: line}}
		}
	}
	return Doc{Blocks: blocks}
}
