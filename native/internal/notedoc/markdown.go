package notedoc

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const inlinePunctuation = "\\*`~[]=<"
const externalPunctuation = inlinePunctuation + "_&>!|#-+{}.)"

// Parse reads the note's line-oriented Markdown. Unrecognized syntax is kept
// as text. Inline marks can overlap and link labels can contain marks.
func Parse(markdown string) Doc {
	lines := strings.Split(normalizeNewlines(markdown), "\n")
	blocks := make([]Block, len(lines))
	for i, line := range lines {
		if image := parseImage(line); image != nil {
			blocks[i] = Block{Kind: Image, Image: image}
			continue
		}
		block, prefix, _ := blockPrefix(line)
		block.Runs = parseInline(line[prefix:], true, false)
		blocks[i] = block
	}
	return Doc{Blocks: blocks}
}

// blockPrefix also returns the byte to escape when the prefix is literal.
func blockPrefix(line string) (block Block, length, escape int) {
	for level := 1; level <= 3; level++ {
		if len(line) > level && line[level] == ' ' && line[:level] == "###"[:level] {
			return Block{Kind: Heading, Level: level}, level + 1, 0
		}
	}

	level, indent := 0, 0
	if strings.HasPrefix(line, "  ") {
		level, indent = 1, 2
		line = line[indent:]
	}
	switch {
	case strings.HasPrefix(line, "- [ ] "):
		return Block{Kind: Task, Level: level}, indent + 6, indent
	case strings.HasPrefix(line, "- [x] "):
		return Block{Kind: Task, Level: level, Checked: true}, indent + 6, indent
	case strings.HasPrefix(line, "- "):
		return Block{Kind: Bullet, Level: level}, indent + 2, indent
	case strings.HasPrefix(line, "1. "):
		return Block{Kind: Ordered, Level: level}, indent + 3, indent + 1
	default:
		return Block{}, 0, -1
	}
}

type inlinePart struct {
	text             string
	marks            Marks
	paired           Marks
	runs             []Run
	highlight        Highlight
	highlightClosing bool
	highlightPaired  bool
}

func parseInline(line string, links, fileLabel bool) []Run {
	if line == "" {
		return nil
	}
	if !strings.ContainsAny(line, inlinePunctuation) {
		if fileLabel {
			line = richTextEntities.Replace(line)
		}
		return []Run{{Text: line}}
	}

	var parts []inlinePart
	var highlights []int
	var parentheses map[int]int
	for i := 0; i < len(line); {
		n := strings.IndexAny(line[i:], inlinePunctuation)
		if n < 0 {
			n = len(line) - i
		}
		if n > 0 {
			parts = append(parts, inlinePart{text: line[i : i+n]})
			i += n
			continue
		}

		switch line[i] {
		case '\\':
			if i+1 < len(line) && punctuation(line[i+1]) {
				parts = append(parts, inlinePart{text: line[i+1 : i+2]})
				i += 2
				continue
			}
		case '*', '~':
			end := i + 1
			for end < len(line) && line[end] == line[i] {
				end++
			}
			var marks Marks
			if line[i] == '*' && end-i <= 3 {
				marks = [...]Marks{Italic, Bold, Bold | Italic}[end-i-1]
			} else if line[i] == '~' && end-i == 2 {
				marks = Strike
			}
			parts = append(parts, inlinePart{text: line[i:end], marks: marks})
			i = end
			continue
		case '=', '<':
			if value, size, closing := highlightToken(line[i:]); size != 0 {
				part := inlinePart{text: line[i : i+size], highlight: value, highlightClosing: closing}
				// Balance the two delimiter forms independently. Adjacent
				// equals signs alone remain literal.
				if n := len(highlights); n > 0 {
					open := highlights[n-1]
					short := part.text == "==" && parts[open].text == "=="
					if short || (closing && parts[open].text != "==") {
						highlights = highlights[:n-1]
						if !short || open+1 < len(parts) {
							parts[open].highlightPaired = true
							part.highlightClosing, part.highlightPaired = true, true
						}
					}
				}
				if !closing && !part.highlightPaired {
					highlights = append(highlights, len(parts))
				}
				parts = append(parts, part)
				i += size
				continue
			}
		case '`':
			if end := codeEnd(line, i+1); end >= 0 {
				if end == i+1 {
					parts = append(parts, inlinePart{text: line[i : end+1]})
				} else {
					code := unescapeInline(line[i+1:end], false)
					parts = append(parts, inlinePart{runs: []Run{{Text: code, Marks: Code}}})
				}
				i = end + 1
				continue
			}
		case '[':
			if links {
				labelEnd := linkLabelEnd(line, i+1)
				if labelEnd > i+1 {
					if parentheses == nil {
						parentheses = matchParentheses(line)
					}
					if end := parentheses[labelEnd+1]; end > labelEnd+2 {
						link := normalizeLink(unescapeInline(line[labelEnd+2:end], true))
						runs := parseInline(line[i+1:labelEnd], false, FileRefID(link) != "")
						for j := range runs {
							runs[j].Link = link
						}
						parts = append(parts, inlinePart{runs: runs})
						i = end + 1
						continue
					}
				}
			}
		}
		parts = append(parts, inlinePart{text: line[i : i+1]})
		i++
	}

	// Mark delimiters toggle independently. A triple asterisk can open both
	// marks, or close one and open the other at a run boundary.
	for _, mark := range [...]Marks{Bold, Italic, Strike} {
		open := -1
		for i := range parts {
			if parts[i].marks&mark == 0 {
				continue
			}
			if open < 0 {
				open = i
			} else {
				parts[open].paired |= mark
				parts[i].paired |= mark
				open = -1
			}
		}
	}

	var out runBuilder
	var active Marks
	var colors []Highlight
	for _, part := range parts {
		if part.highlightPaired {
			if part.highlightClosing {
				colors = colors[:len(colors)-1]
			} else {
				colors = append(colors, part.highlight)
			}
			continue
		}
		var highlight Highlight
		if len(colors) > 0 {
			highlight = colors[len(colors)-1]
		}
		if part.runs != nil {
			for _, run := range part.runs {
				run.Marks |= active
				if run.Highlight == NoHighlight {
					run.Highlight = highlight
					if highlight != NoHighlight && run.Marks&Code == 0 && run.Link != "" && FileRefID(run.Link) == "" {
						run.Text = richTextEntities.Replace(run.Text)
					}
				}
				out.append(run)
			}
			continue
		}
		// Keep an unmatched delimiter, including any unmatched portion of
		// a triple asterisk.
		if part.paired != 0 {
			active ^= part.paired
			switch part.marks &^ part.paired {
			case Italic:
				part.text = "*"
			case Bold:
				part.text = "**"
			default:
				part.text = ""
			}
		}
		if fileLabel || highlight != NoHighlight {
			part.text = richTextEntities.Replace(part.text)
		}
		out.append(Run{Text: part.text, Marks: active, Highlight: highlight})
	}
	return out.take()
}

func punctuation(c byte) bool {
	return c >= '!' && c <= '/' || c >= ':' && c <= '@' ||
		c >= '[' && c <= '`' || c >= '{' && c <= '~'
}

func codeEnd(line string, start int) int {
	for i := start; i < len(line); i++ {
		switch line[i] {
		case '\\':
			if i+1 < len(line) && punctuation(line[i+1]) {
				i++
			}
		case '`':
			return i
		}
	}
	return -1
}

func linkLabelEnd(line string, start int) int {
	for i := start; i < len(line); i++ {
		switch line[i] {
		case '\\':
			if i+1 < len(line) && punctuation(line[i+1]) {
				i++
			}
		case '`':
			if end := codeEnd(line, i+1); end >= 0 {
				i = end
			}
		case '[':
			return -1
		case ']':
			if i+1 < len(line) && line[i+1] == '(' {
				return i
			}
			return -1
		}
	}
	return -1
}

func matchParentheses(line string) map[int]int {
	matches := make(map[int]int)
	var opens []int
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\\':
			if i+1 < len(line) && punctuation(line[i+1]) {
				i++
			}
		case '(':
			opens = append(opens, i)
		case ')':
			if n := len(opens); n != 0 {
				matches[opens[n-1]] = i
				opens = opens[:n-1]
			}
		}
	}
	return matches
}

func unescapeInline(text string, destination bool) string {
	if !strings.ContainsRune(text, '\\') {
		return text
	}
	var out strings.Builder
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c == '\\' && i+1 < len(text) {
			next := text[i+1]
			switch {
			case punctuation(next):
				c = next
				i++
			case destination && next == 'n':
				c = '\n'
				i++
			case destination && next == 'r':
				c = '\r'
				i++
			}
		}
		out.WriteByte(c)
	}
	return out.String()
}

// Markdown serializes the document in the note's storage dialect.
func (d Doc) Markdown() string {
	return d.markdown(false, nil)
}

// ExportMarkdown produces Markdown for external use, with a blank line
// between blocks and standard escaping, code spans and link destinations.
func (d Doc) ExportMarkdown() string {
	return d.ExportMarkdownWithImages(nil)
}

// ExportMarkdownWithImages substitutes destinations for stored image blocks.
func (d Doc) ExportMarkdownWithImages(sources map[string]string) string {
	return d.markdown(true, sources)
}

func (d Doc) markdown(external bool, sources map[string]string) string {
	if !d.isNormalized() {
		d = d.Normalize()
	}
	var out strings.Builder
	out.Grow(d.plainTextBytes())
	listIndent := "  "
	for i, block := range d.Blocks {
		if i > 0 {
			out.WriteByte('\n')
			if external {
				out.WriteByte('\n')
			}
		}
		switch block.Kind {
		case Image:
			listIndent = "  "
			image := *block.Image
			if src := sources[image.Src]; src != "" {
				image.Src = src
			}
			writeImage(&out, image)
			continue
		case Heading:
			listIndent = "  "
			out.WriteString("###"[:block.Level])
			out.WriteByte(' ')
		case Bullet, Ordered, Task:
			if block.Level == 1 {
				out.WriteString(listIndent)
			} else if external {
				listIndent = "  "
				if block.Kind == Ordered {
					listIndent = "   "
				}
			}
			switch {
			case block.Kind == Ordered:
				out.WriteString("1. ")
			case block.Kind == Bullet:
				out.WriteString("- ")
			case block.Checked:
				out.WriteString("- [x] ")
			default:
				out.WriteString("- [ ] ")
			}
		default:
			listIndent = "  "
		}

		for runs := block.Runs; len(runs) > 0; {
			link := runs[0].Link
			end := 1
			for end < len(runs) && runs[end].Link == link {
				end++
			}
			if external && FileRefID(link) != "" {
				for _, run := range runs[:end] {
					writeLiteral(&out, run.Text, externalPunctuation, -1)
				}
				runs = runs[end:]
				continue
			}
			if link != "" {
				out.WriteByte('[')
			}
			escape := -1
			if block.Kind == Paragraph && len(runs) == len(block.Runs) && link == "" &&
				runs[0].Marks == 0 && runs[0].Highlight == NoHighlight {
				_, _, escape = blockPrefix(runs[0].Text)
				// A literal bang before a link can resemble a whole image block.
				if first := strings.TrimLeftFunc(runs[0].Text, unicode.IsSpace); first == "!" &&
					end == 1 && len(runs) > 1 && strings.HasPrefix(runs[1].Link, "note-asset:") {
					escape = len(runs[0].Text) - len(first)
				}
			}
			writeHighlighted(&out, runs[:end], external, escape)
			if link != "" {
				out.WriteString("](")
				writeDestination(&out, link, external)
				out.WriteByte(')')
			}
			runs = runs[end:]
		}
	}
	return out.String()
}

func writeHighlighted(out *strings.Builder, runs []Run, external bool, escape int) {
	for len(runs) > 0 {
		color := runs[0].Highlight
		end := 1
		for end < len(runs) && runs[end].Highlight == color {
			end++
		}
		switch color {
		case NoHighlight:
		case HighlightYellow:
			out.WriteString("==")
		default:
			out.WriteString(markPrefix + highlightNames[color] + markSuffix)
		}
		writeInline(out, runs[:end], external, escape)
		switch color {
		case NoHighlight:
		case HighlightYellow:
			out.WriteString("==")
		default:
			out.WriteString(markClose)
		}
		escape = -1
		runs = runs[end:]
	}
}

func writeInline(out *strings.Builder, runs []Run, external bool, escape int) {
	if external && needsInlineHTML(runs) {
		writeInlineHTML(out, runs)
		return
	}
	var active Marks
	for i, run := range runs {
		marks := run.Marks &^ Code
		writeMarkChange(out, active, marks)
		active = marks
		if run.Marks&Code != 0 {
			if external {
				writeCodeSpan(out, run.Text)
			} else {
				out.WriteByte('`')
				writeLiteral(out, run.Text, "\\`", -1)
				out.WriteByte('`')
			}
		} else {
			if i != 0 {
				escape = -1
			}
			characters := "\\*`~[]="
			if external {
				characters = externalPunctuation
			}
			text := run.Text
			if !external && (run.Highlight != NoHighlight || FileRefID(run.Link) != "") {
				text = richTextEscape.Replace(text)
			}
			writeLiteral(out, text, characters, escape)
		}
	}
	writeMarkChange(out, active, 0)
}

// Asterisks and tildes in standard Markdown have flanking and nesting
// restrictions. Export these uncommon spans using Markdown's inline HTML
// syntax so nearby text does not turn the marks into literal delimiters.
func needsInlineHTML(runs []Run) bool {
	var previous Marks
	for i, run := range runs {
		marks := run.Marks &^ Code
		if previous != marks && previous != 0 && marks != 0 {
			return true
		}
		previous = marks
		if marks == 0 || run.Marks&Code != 0 {
			continue
		}
		first, _ := utf8.DecodeRuneInString(run.Text)
		last, _ := utf8.DecodeLastRuneInString(run.Text)
		if unicode.IsSpace(first) || unicode.IsSpace(last) {
			return true
		}
		if i > 0 && markdownPunctuation(first) {
			before, _ := utf8.DecodeLastRuneInString(runs[i-1].Text)
			if !unicode.IsSpace(before) && !markdownPunctuation(before) {
				return true
			}
		}
		if i+1 < len(runs) && markdownPunctuation(last) {
			after, _ := utf8.DecodeRuneInString(runs[i+1].Text)
			if !unicode.IsSpace(after) && !markdownPunctuation(after) {
				return true
			}
		}
	}
	return false
}

func markdownPunctuation(r rune) bool {
	return r < utf8.RuneSelf && punctuation(byte(r)) || unicode.IsPunct(r)
}

func writeInlineHTML(out *strings.Builder, runs []Run) {
	tags := [...]struct {
		mark        Marks
		open, close string
	}{
		{Bold, "<strong>", "</strong>"},
		{Italic, "<em>", "</em>"},
		{Strike, "<del>", "</del>"},
	}
	for _, run := range runs {
		for _, tag := range tags {
			if run.Marks&tag.mark != 0 {
				out.WriteString(tag.open)
			}
		}
		if run.Marks&Code != 0 {
			writeCodeSpan(out, run.Text)
		} else {
			writeLiteral(out, run.Text, externalPunctuation, -1)
		}
		for i := len(tags) - 1; i >= 0; i-- {
			if tag := tags[i]; run.Marks&tag.mark != 0 {
				out.WriteString(tag.close)
			}
		}
	}
}

func writeMarkChange(out *strings.Builder, old, next Marks) {
	change := old ^ next
	if change&old&Strike != 0 {
		out.WriteString("~~")
	}
	if change&Bold != 0 {
		out.WriteString("**")
	}
	if change&Italic != 0 {
		out.WriteByte('*')
	}
	if change&next&Strike != 0 {
		out.WriteString("~~")
	}
}

func writeLiteral(out *strings.Builder, text, characters string, escape int) {
	start := 0
	for i := 0; i < len(text); i++ {
		if i == escape || strings.IndexByte(characters, text[i]) >= 0 ||
			text[i] == '<' && (strings.HasPrefix(text[i:], markPrefix) || strings.HasPrefix(text[i:], markClose)) {
			out.WriteString(text[start:i])
			out.WriteByte('\\')
			start = i
		}
	}
	out.WriteString(text[start:])
}

func writeDestination(out *strings.Builder, link string, external bool) {
	for i := 0; i < len(link); i++ {
		switch c := link[i]; c {
		case '\r':
			if external {
				out.WriteString("%0D")
			} else {
				out.WriteString("\\r")
			}
		case '\n':
			if external {
				out.WriteString("%0A")
			} else {
				out.WriteString("\\n")
			}
		case ' ', '\t':
			if !external {
				out.WriteByte(c)
			} else if c == ' ' {
				out.WriteString("%20")
			} else {
				out.WriteString("%09")
			}
		default:
			if strings.ContainsRune("\\()&<>", rune(c)) {
				out.WriteByte('\\')
			}
			out.WriteByte(c)
		}
	}
}

func writeCodeSpan(out *strings.Builder, text string) {
	longest, run := 0, 0
	for i := 0; i < len(text); i++ {
		if text[i] == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", longest+1)
	pad := text[0] == '`' || text[len(text)-1] == '`' ||
		text[0] == ' ' && text[len(text)-1] == ' ' && strings.Trim(text, " ") != ""
	out.WriteString(fence)
	if pad {
		out.WriteByte(' ')
	}
	out.WriteString(text)
	if pad {
		out.WriteByte(' ')
	}
	out.WriteString(fence)
}
