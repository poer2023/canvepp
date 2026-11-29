package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"canvepp/native/internal/notedoc"
	"canvepp/native/internal/nsdesk"
	"go.yaml.in/yaml/v3"
)

type stickyNoteImport struct {
	CanvasID  string `json:"canvasId,omitempty"`
	Imported  int    `json:"imported"`
	Duplicate int    `json:"duplicate"`
	Oversized int    `json:"oversized"`
	Images    int    `json:"imagesSkipped"`
	FileLinks int    `json:"fileLinksSkipped"`
}

func (r stickyNoteImport) message() string {
	if r.Imported+r.Duplicate+r.Oversized == 0 {
		return "这个工作区没有便签"
	}
	message := fmt.Sprintf("已导入 %d 张便签", r.Imported)
	if r.CanvasID != "" {
		message += "到画布「导入的便签」"
	}
	if r.Duplicate > 0 {
		message += fmt.Sprintf("，跳过 %d 张已导入便签", r.Duplicate)
	}
	if r.Oversized > 0 {
		message += fmt.Sprintf("，跳过 %d 张超过 64 KiB 的便签", r.Oversized)
	}
	return message + fmt.Sprintf("。跳过 %d 张图片与 %d 个本地文件链接", r.Images, r.FileLinks)
}

type legacyStickyNote struct {
	Title     string `json:"title" yaml:"title"`
	Color     string `json:"color" yaml:"color"`
	CreatedAt string `json:"createdAt" yaml:"createdAt"`

	id, body          string
	created           time.Time
	images, fileLinks int
}

var errLegacyNoteTooLarge = errors.New("便签正文不能超过 64 KiB")

func readLegacyStickyNote(root *os.Root, name string) (legacyStickyNote, error) {
	note := legacyStickyNote{id: strings.TrimSuffix(name, ".md")}
	file, err := root.Open(name)
	if err != nil {
		return note, err
	}
	defer file.Close()

	reader := bufio.NewReader(file)
	if prefix, _ := reader.Peek(3); string(prefix) == "\xef\xbb\xbf" {
		_, _ = reader.Discard(3)
	}
	prefix, _ := reader.Peek(5)
	if strings.HasPrefix(string(prefix), "---\n") || string(prefix) == "---\r\n" {
		_, _ = reader.ReadString('\n')
		var header strings.Builder
		for {
			line, err := reader.ReadString('\n')
			if strings.TrimSpace(line) == "---" {
				break
			}
			if err != nil {
				return note, fmt.Errorf("读取便签元数据分隔线: %w", err)
			}
			header.WriteString(line)
		}
		data := []byte(header.String())
		if err := json.Unmarshal(data, &note); err != nil {
			if err := yaml.Unmarshal(data, &note); err != nil {
				return note, fmt.Errorf("便签元数据格式无效: %w", err)
			}
		}
		// The old writer puts one blank line between the header and body.
		switch prefix, _ := reader.Peek(2); {
		case string(prefix) == "\r\n":
			_, _ = reader.Discard(2)
		case len(prefix) > 0 && prefix[0] == '\n':
			_, _ = reader.Discard(1)
		}
	}

	raw, err := io.ReadAll(io.LimitReader(reader, maxNoteBodyBytes+1))
	if err != nil {
		return note, err
	}
	if len(raw) > maxNoteBodyBytes {
		return note, errLegacyNoteTooLarge
	}
	if !utf8.Valid(raw) {
		return note, errors.New("便签正文不是有效的 UTF-8")
	}
	if note.CreatedAt != "" {
		note.created, err = time.Parse(time.RFC3339Nano, note.CreatedAt)
		if err != nil {
			return note, fmt.Errorf("便签创建时间无效: %w", err)
		}
	}
	doc, images, links := convertLegacyNoteMarkdown(string(raw))
	note.body = doc.Markdown()
	if len(note.body) > maxNoteBodyBytes {
		return note, errLegacyNoteTooLarge
	}
	note.images, note.fileLinks = images, links
	return note, nil
}

func (s *Store) importStickyNotes(source string) (stickyNoteImport, error) {
	var report stickyNoteImport
	root, err := os.OpenRoot(source)
	if err != nil {
		return report, err
	}
	defer root.Close()
	notesRoot, err := root.OpenRoot("notes")
	if err != nil {
		return report, fmt.Errorf("无法读取便签工作区的 notes 目录: %w", err)
	}
	defer notesRoot.Close()
	entries, err := fs.ReadDir(notesRoot.FS(), ".")
	if err != nil {
		return report, err
	}
	var notes []legacyStickyNote
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".md" || !entry.Type().IsRegular() {
			continue
		}
		note, err := readLegacyStickyNote(notesRoot, entry.Name())
		if errors.Is(err, errLegacyNoteTooLarge) {
			report.Oversized++
			continue
		}
		if err != nil {
			return stickyNoteImport{}, fmt.Errorf("读取 %s: %w", entry.Name(), err)
		}
		notes = append(notes, note)
	}
	if len(notes) == 0 {
		return report, nil
	}
	// ReadDir sorts by filename, which also breaks ties in creation time.
	slices.SortStableFunc(notes, func(x, y legacyStickyNote) int { return x.created.Compare(y.created) })

	s.writes.Lock()
	defer s.writes.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return stickyNoteImport{}, err
	}
	defer tx.Rollback()
	// A note in either recycle bin still has its original source identity.
	rows, err := tx.Query(`
		SELECT json_extract(node.value, '$.legacyNoteId')
		FROM projects, json_each(projects.body, '$.graph.nodes') AS node
		WHERE json_type(node.value, '$.legacyNoteId') = 'text'
		UNION
		SELECT json_extract(body, '$.node.legacyNoteId') FROM canvas_trash
		WHERE json_type(body, '$.node.legacyNoteId') = 'text'`)
	if err != nil {
		return stickyNoteImport{}, err
	}
	existing := make(map[string]bool)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return stickyNoteImport{}, err
		}
		existing[id] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return stickyNoteImport{}, err
	}

	now := timestamp()
	canvas := Project{ID: uuid(), Name: "导入的便签", SchemaVersion: 1, CreatedAt: now, UpdatedAt: now}
	canvas.Graph = Graph{Edges: []Edge{}, View: Viewport{X: 48, Y: 48, Zoom: 1}}
	const columns, gap = 3, 20
	for _, note := range notes {
		if existing[note.id] {
			report.Duplicate++
			continue
		}
		i := len(canvas.Graph.Nodes)
		if i == canvas.nodeLimit() {
			return stickyNoteImport{}, fmt.Errorf("一次最多可将 %d 张便签导入同一画布", canvas.nodeLimit())
		}
		at := Point{X: float64(i % columns * (defaultNoteWidth + gap)), Y: float64(i / columns * (defaultNoteHeight + gap))}
		node := newNoteNode(canvas.ID, at, note.Color)
		if err := node.setNoteBody(note.body); err != nil {
			return stickyNoteImport{}, err
		}
		if title := strings.TrimSpace(note.Title); title != "" {
			node.Name = title
		}
		node.LegacyNoteID = note.id
		canvas.Graph.Nodes = append(canvas.Graph.Nodes, node)
		report.Images += note.images
		report.FileLinks += note.fileLinks
	}
	if len(canvas.Graph.Nodes) == 0 {
		return report, nil
	}
	if _, err = tx.Exec("INSERT INTO projects(id,body) VALUES(?,?)", canvas.ID, string(encode(canvas))); err != nil {
		return stickyNoteImport{}, err
	}
	if err = tx.Commit(); err != nil {
		return stickyNoteImport{}, err
	}
	report.CanvasID, report.Imported = canvas.ID, len(canvas.Graph.Nodes)
	return report, nil
}

func (a *desktop) importStickyNotes() {
	if a.closing || a.importNoteSettings.busy {
		return
	}
	a.importNoteSettings.busy = true
	owner := a.settingsWin
	if owner == nil {
		owner = a.win
	}
	go func() {
		paths, err := nsdesk.Dialog.Open(nsdesk.OpenDialogOptions{
			Parent: owner, Title: "选择旧便签工作区", Directory: true, ShowHiddenFiles: true,
		})
		if err != nil || len(paths) == 0 {
			a.publishSettings(func() { a.finishSettingsTask(&a.importNoteSettings, "", err) })
			return
		}
		report, err := a.store.importStickyNotes(paths[0])
		a.publishSettings(func() {
			if err == nil && report.Imported > 0 {
				err = a.reload()
				if err != nil {
					err = fmt.Errorf("%s。刷新画布列表失败: %w", report.message(), err)
				}
			}
			a.finishSettingsTask(&a.importNoteSettings, report.message(), err)
		})
	}()
}

var (
	legacyHeading   = regexp.MustCompile(`^(#{1,6})(?:[ \t]+(.*)|$)`)
	legacyHeadEnd   = regexp.MustCompile(`[ \t]+#+[ \t]*$`)
	legacyList      = regexp.MustCompile(`^([-+*]|[0-9]{1,9}[.)])(?:[ \t]+|$)(.*)$`)
	legacyTask      = regexp.MustCompile(`^\[([ xX])\](?:[ \t]+|$)(.*)$`)
	legacyFence     = regexp.MustCompile("^(`{3,}|~{3,})")
	legacyMarkTag   = regexp.MustCompile(`(?i)^<mark(?:[ \t]+[^<>]*)?>|^</mark[ \t]*>`)
	legacyLinkTitle = regexp.MustCompile(`^(?:"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|\([^()]*\))$`)
	legacyLineEnd   = strings.NewReplacer("\r\n", "\n", "\r", "\n")
)

func convertLegacyNoteMarkdown(markdown string) (doc notedoc.Doc, images, links int) {
	markdown = legacyLineEnd.Replace(markdown)
	var pending notedoc.Block
	var lines []string
	flush := func() {
		if len(lines) == 0 {
			return
		}
		text := strings.Join(lines, " ")
		pending.Runs = legacyNoteRuns(text, &images, &links)
		if len(pending.Runs) > 0 || (pending.Kind != notedoc.Paragraph && text == "") {
			doc.Blocks = append(doc.Blocks, pending)
		}
		pending, lines = notedoc.Block{}, lines[:0]
	}
	literal := func(line string) {
		flush()
		doc.Blocks = append(doc.Blocks, notedoc.Block{Runs: []notedoc.Run{{Text: line}}})
	}

	var fence string
	for line := range strings.SplitSeq(strings.TrimSuffix(markdown, "\n"), "\n") {
		text := strings.TrimSpace(line)
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if fence != "" {
			literal(line)
			if strings.HasPrefix(text, fence) && strings.Trim(text, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		if text == "" {
			flush()
			continue
		}
		if marker := legacyFence.FindString(text); marker != "" && indent <= 3 {
			fence = marker
			literal(line)
			continue
		}
		if len(lines) > 0 && pending.Kind == notedoc.Paragraph && indent <= 3 {
			switch {
			case strings.Trim(text, "=") == "":
				pending.Kind, pending.Level = notedoc.Heading, 1
				flush()
				continue
			case strings.Trim(text, "-") == "":
				pending.Kind, pending.Level = notedoc.Heading, 2
				flush()
				continue
			}
		}
		if indent <= 3 {
			if h := legacyHeading.FindStringSubmatch(text); h != nil {
				if len(h[1]) > 3 {
					literal(line)
					continue
				}
				flush()
				pending = notedoc.Block{Kind: notedoc.Heading, Level: len(h[1])}
				lines = append(lines, legacyHeadEnd.ReplaceAllString(h[2], ""))
				flush()
				continue
			}
		}
		// Keep unsupported block syntax as literal lines, including code.
		rule := strings.ReplaceAll(strings.ReplaceAll(text, " ", ""), "\t", "")
		if strings.HasPrefix(text, ">") ||
			(len(rule) >= 3 && strings.ContainsRune("-_*", rune(rule[0])) && strings.Trim(rule, rule[:1]) == "") {
			literal(line)
			continue
		}
		if item := legacyList.FindStringSubmatch(text); item != nil && (indent <= 3 || indent <= 4 && pending.Kind != notedoc.Paragraph) {
			flush()
			pending.Kind, pending.Level = notedoc.Bullet, min(indent/2, 1)
			text = item[2]
			if len(item[1]) > 1 {
				pending.Kind = notedoc.Ordered
			} else if task := legacyTask.FindStringSubmatch(text); task != nil {
				pending.Kind, pending.Checked = notedoc.Task, task[1] != " "
				text = task[2]
			}
			lines = append(lines, text)
			continue
		}
		if indent >= 4 && (len(lines) == 0 || pending.Kind != notedoc.Paragraph && indent > 4) {
			literal(line)
			continue
		}
		lines = append(lines, text)
	}
	flush()
	return doc, images, links
}

type legacyInlinePart struct {
	text      string
	runs      []notedoc.Run
	marker    byte
	marks     notedoc.Marks
	paired    notedoc.Marks
	open, end bool
}

func legacyNoteRuns(text string, images, links *int) []notedoc.Run {
	runs := parseLegacyNoteRuns(text, images, links, true)
	for len(runs) > 0 {
		runs[0].Text = strings.TrimLeftFunc(runs[0].Text, unicode.IsSpace)
		if runs[0].Text != "" {
			break
		}
		runs = runs[1:]
	}
	for len(runs) > 0 {
		last := &runs[len(runs)-1]
		last.Text = strings.TrimRightFunc(last.Text, unicode.IsSpace)
		if last.Text != "" {
			break
		}
		runs = runs[:len(runs)-1]
	}
	return runs
}

func parseLegacyNoteRuns(text string, images, links *int, allowLinks bool) []notedoc.Run {
	var parts []legacyInlinePart
	var parentheses map[int]int
	for i := 0; i < len(text); {
		n := strings.IndexAny(text[i:], "\\`[]!*_~=<>")
		if n < 0 {
			n = len(text) - i
		}
		if n > 0 {
			parts = append(parts, legacyInlinePart{text: html.UnescapeString(text[i : i+n])})
			i += n
			continue
		}
		c := text[i]
		switch c {
		case '\\':
			if i+1 < len(text) && legacyPunctuation(text[i+1]) {
				parts = append(parts, legacyInlinePart{text: text[i+1 : i+2]})
				i += 2
				continue
			}
		case '<':
			if tag := legacyMarkTag.FindString(text[i:]); tag != "" {
				i += len(tag)
				continue
			}
		case '`':
			width := legacyRunLength(text[i:], c)
			if code, end, ok := legacyInlineCode(text[i:], width); ok {
				parts = append(parts, legacyInlinePart{runs: []notedoc.Run{{Text: code, Marks: notedoc.Code}}})
				i += end
			} else {
				parts = append(parts, legacyInlinePart{text: text[i : i+width]})
				i += width
			}
			continue
		case '!', '[':
			isImage := c == '!'
			start := i
			if isImage {
				start++
			}
			if (allowLinks || isImage) && start < len(text) && text[start] == '[' {
				if parentheses == nil {
					parentheses = legacyParentheses(text)
				}
				label, dest, end, ok := legacyNoteLink(text, start, parentheses)
				if ok {
					switch lower := strings.ToLower(dest); {
					case isImage:
						*images++
					case strings.HasPrefix(lower, "file-ref:"), strings.HasPrefix(lower, "file:"):
						*links++
					default:
						runs := parseLegacyNoteRuns(label, images, links, false)
						for j := range runs {
							runs[j].Link = dest
						}
						parts = append(parts, legacyInlinePart{runs: runs})
					}
					i = end
					continue
				}
			}
		case '*', '_', '~', '=':
			width := legacyRunLength(text[i:], c)
			part := legacyInlinePart{text: text[i : i+width], marker: c}
			switch {
			case (c == '*' || c == '_') && width <= 3:
				part.marks = [...]notedoc.Marks{notedoc.Italic, notedoc.Bold, notedoc.Italic | notedoc.Bold}[width-1]
			case c == '~' && width == 2:
				part.marks = notedoc.Strike
			case c == '=' && width == 2:
				part.marks = legacyHighlight
			}
			before, _ := utf8.DecodeLastRuneInString(text[:i])
			after, _ := utf8.DecodeRuneInString(text[i+width:])
			leftSpace, rightSpace := i == 0 || unicode.IsSpace(before), i+width == len(text) || unicode.IsSpace(after)
			leftPunct, rightPunct := unicode.IsPunct(before) || unicode.IsSymbol(before), unicode.IsPunct(after) || unicode.IsSymbol(after)
			part.open = !rightSpace && (!rightPunct || leftSpace || leftPunct)
			part.end = !leftSpace && (!leftPunct || rightSpace || rightPunct)
			if c == '_' {
				part.open, part.end = part.open && (!part.end || leftPunct), part.end && (!part.open || rightPunct)
			}
			parts = append(parts, part)
			i += width
			continue
		}
		parts = append(parts, legacyInlinePart{text: text[i : i+1]})
		i++
	}
	return legacyMarkedRuns(parts)
}

func legacyInlineCode(text string, width int) (string, int, bool) {
	for j := width; j < len(text); {
		offset := strings.IndexByte(text[j:], '`')
		if offset < 0 {
			break
		}
		j += offset
		run := legacyRunLength(text[j:], '`')
		if run == width {
			code := text[width:j]
			if strings.HasPrefix(code, " ") && strings.HasSuffix(code, " ") && strings.Trim(code, " ") != "" {
				code = code[1 : len(code)-1]
			}
			return code, j + run, true
		}
		j += run
	}
	return "", 0, false
}

const legacyHighlight notedoc.Marks = 1 << 7

func legacyMarkedRuns(parts []legacyInlinePart) []notedoc.Run {
	for _, marker := range []struct {
		char byte
		mark notedoc.Marks
	}{{'*', notedoc.Italic}, {'*', notedoc.Bold}, {'_', notedoc.Italic}, {'_', notedoc.Bold}, {'~', notedoc.Strike}, {'=', legacyHighlight}} {
		open := -1
		for i := range parts {
			p := &parts[i]
			if p.marker != marker.char || p.marks&marker.mark == 0 {
				continue
			}
			if p.end && open >= 0 {
				parts[open].paired |= marker.mark
				p.paired |= marker.mark
				open = -1
			} else if p.open {
				open = i
			}
		}
	}

	var runs []notedoc.Run
	var active notedoc.Marks
	for _, part := range parts {
		active ^= part.paired &^ legacyHighlight
		if part.runs != nil {
			for _, run := range part.runs {
				run.Marks |= active
				runs = append(runs, run)
			}
		} else if part.paired != part.marks || part.paired == 0 {
			if part.paired != 0 {
				switch part.marks &^ part.paired {
				case notedoc.Italic:
					part.text = part.text[:1]
				case notedoc.Bold:
					part.text = part.text[:2]
				}
			}
			runs = append(runs, notedoc.Run{Text: part.text, Marks: active})
		}
	}
	return runs
}

func legacyRunLength(s string, c byte) int {
	i := 0
	for i < len(s) && s[i] == c {
		i++
	}
	return i
}

func legacyPunctuation(c byte) bool {
	return c >= '!' && c <= '/' || c >= ':' && c <= '@' || c >= '[' && c <= '`' || c >= '{' && c <= '~'
}

func legacyParentheses(text string) map[int]int {
	matches := make(map[int]int)
	var opens []int
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\\':
			if i+1 < len(text) && legacyPunctuation(text[i+1]) {
				i++
			}
		case '(':
			opens = append(opens, i)
		case ')':
			if n := len(opens); n > 0 {
				matches[opens[n-1]] = i
				opens = opens[:n-1]
			}
		}
	}
	return matches
}

func legacyNoteLink(text string, start int, parentheses map[int]int) (label, dest string, end int, ok bool) {
	for i := start + 1; i+1 < len(text); i++ {
		switch text[i] {
		case '\\':
			if legacyPunctuation(text[i+1]) {
				i++
			}
		case '[':
			return "", "", 0, false
		case ']':
			close, found := parentheses[i+1]
			if text[i+1] != '(' || !found {
				return "", "", 0, false
			}
			dest, ok = legacyLinkTarget(strings.TrimSpace(text[i+2 : close]))
			if !ok {
				return "", "", 0, false
			}
			return text[start+1 : i], dest, close + 1, true
		}
	}
	return "", "", 0, false
}

func legacyLinkTarget(target string) (string, bool) {
	var title string
	if strings.HasPrefix(target, "<") {
		var ok bool
		target, title, ok = strings.Cut(target[1:], ">")
		if !ok || strings.ContainsRune(target, '<') {
			return "", false
		}
	} else if space := strings.IndexAny(target, " \t"); space >= 0 {
		target, title = target[:space], target[space:]
	}
	if title := strings.TrimSpace(title); title != "" && !legacyLinkTitle.MatchString(title) {
		return "", false
	}
	var dest strings.Builder
	for i := 0; i < len(target); i++ {
		if target[i] == '\\' && i+1 < len(target) && legacyPunctuation(target[i+1]) {
			i++
		}
		dest.WriteByte(target[i])
	}
	return html.UnescapeString(dest.String()), true
}
