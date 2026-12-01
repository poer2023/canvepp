package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"canvepp/native/internal/notedoc"
	"canvepp/native/internal/noteview"
	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestNoteToolbarLayout(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "正文")
	edit := attachTestNoteWindow(t, f).edit
	commands := f.a.noteToolCommands(edit, nil)
	for _, tc := range []struct {
		name    string
		width   float32
		padding float32
		count   int
		total   float32
	}{
		{"trigger only", 30, 0, 0, 30},
		{"narrow desktop", 224, 0, 6, 215},
		{"highlight pair cannot split", 305, 0, 8, 275},
		{"highlight pair fits", 325, 0, 10, 325},
		{"all fit at boundary", 390, 0, 13, 390},
		{"wide desktop", 459, 0, 13, 390},
		{"canvas padding", 224, 4, 6, 223},
	} {
		t.Run(tc.name, func(t *testing.T) {
			visible, overflow, width := layoutNoteToolbar(commands, tc.width, tc.padding)
			if len(visible) != tc.count || len(overflow) != len(commands)-tc.count || width != tc.total {
				t.Fatalf("layout got %d visible, %d overflow, %.0f pt", len(visible), len(overflow), width)
			}
			sameLabel := func(a, b noteTool) bool { return a.label == b.label }
			if !slices.EqualFunc(visible, commands[:tc.count], sameLabel) ||
				!slices.EqualFunc(overflow, commands[tc.count:], sameLabel) || len(overflow) == 0 && overflow != nil {
				t.Fatal("layout changed command order")
			}
		})
	}
	withAppearance := f.a.noteToolCommands(edit, func(string) {})
	_, _, width := layoutNoteToolbar(withAppearance, 500, noteToolChromePad)
	if width != 433 {
		t.Fatalf("canvas toolbar with appearance is %.0f pt, want 433", width)
	}
}

func TestNoteToolbarPopoverTriggerClosesOnSecondPress(t *testing.T) {
	for _, tc := range []struct {
		name, trigger, choice, subpanel, subchoice string
		width                                      float32
	}{
		{name: "block", trigger: "label:块类型", choice: "label:标题 1", width: 475},
		{name: "highlight", trigger: "label:选择文字底色", choice: "label:清除底色", width: 475},
		{name: "overflow", trigger: "label:更多编辑工具", choice: "label:删除线",
			subpanel: "label:选择文字底色", subchoice: "label:清除底色", width: 240},
		{name: "appearance select", trigger: noteColorSelector, choice: "label:跟随默认", width: 240},
		{name: "appearance overlay", trigger: "label:便签颜色", choice: "label:跟随默认", width: 475},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCanvasNoteEditFixture(t, "正文")
			w := attachTestNoteWindow(t, f)
			view := func(c *ui.Context) { f.a.noteWindowView(c, w) }
			if tc.name == "appearance overlay" {
				f.a.openWorkspace(allNotes)
				view = f.a.view
				tc.width = 1000
			}
			app := desktopFixture(t, view, tc.width, 300, true)
			app.Press(tc.trigger)
			app.WaitFor(tc.choice, time.Second)
			app.Press(tc.trigger)
			app.WaitForGone(tc.choice, time.Second)
			app.Press(tc.trigger)
			app.WaitFor(tc.choice, time.Second)
			if tc.subpanel != "" {
				app.Press(tc.subpanel)
				app.WaitFor(tc.subchoice, time.Second)
				app.WaitForGone(tc.choice, time.Second)
			}
			app.Press(tc.trigger)
			app.WaitForGone(tc.choice, time.Second)
			if tc.subchoice != "" {
				app.WaitForGone(tc.subchoice, time.Second)
				if !app.Find(noteBodySelector).Focused {
					t.Fatal("closing the overflow subpanel did not return focus to the editor")
				}
			}
		})
	}
}

func TestNoteToolbarHighlightTogglesSelection(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "待高亮正文")
	w := attachTestNoteWindow(t, f)
	app := desktopFixture(t, func(c *ui.Context) { f.a.noteWindowView(c, w) }, 475, 300, true)
	app.Focus(noteBodySelector)
	app.Post(w.edit.input.SelectAll)
	app.Settle()
	for _, want := range []bool{true, false} {
		app.Press("label:文字底色")
		app.Post(func() {
			_, _, _, highlight, _ := w.edit.input.Format()
			doc := notedoc.Parse(w.edit.input.Markdown())
			hasMark := doc.Blocks[0].Runs[0].Highlight != notedoc.NoHighlight
			if hasMark != want || (highlight == f.a.lastNoteHighlight()) != want {
				t.Errorf("highlighted = %v, markdown = %q, want highlighted = %v", highlight, w.edit.input.Markdown(), want)
			}
		})
		app.Settle()
	}
}

func g5PNG(t testing.TB, w, h int) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			im.SetRGBA(x, y, color.RGBA{R: uint8(50 + x*120/w), G: uint8(102 + y*80/h), B: 180, A: 255})
		}
	}
	var data bytes.Buffer
	if err := png.Encode(&data, im); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestNoteToolsAttachmentsStoreAndLayout(t *testing.T) {
	s := testStore(t)
	n, err := s.CreateNote(NoteContent{})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	imagePath, filePath := filepath.Join(dir, "image"), filepath.Join(dir, "文件.txt")
	data := g5PNG(t, 320, 180)
	for path, content := range map[string][]byte{imagePath: data, filePath: []byte("手记")} {
		if err := os.WriteFile(path, content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	attachments, err := storeNoteAttachments(s, n.ID, noteAttachmentAuto, []string{imagePath, filePath}, nil)
	if err != nil || len(attachments) != 2 || attachments[0].image == nil || attachments[1].file.Path != filePath {
		t.Fatal("mixed drop did not preserve order and classify files", attachments, err)
	}
	asMarkdown := insertNoteAttachmentBlocks(notedoc.NewState(notedoc.Parse("")), attachments).Doc.Markdown()
	doc := notedoc.Parse(asMarkdown)
	id := attachments[1].file.ID
	if doc.Blocks[0].Image == nil || notedoc.FileRefID(doc.Blocks[1].Runs[0].Link) != id ||
		strings.Contains(asMarkdown, dir) || strings.Contains(doc.ExportMarkdown(), filePath) {
		t.Fatal("attachment references did not survive the round trip", asMarkdown)
	}
	meta, ok, err := noteFileStatus(s, n.ID, id)
	if !ok || err != nil || meta.Size != int64(len("手记")) || meta.ModifiedAt == "" {
		t.Fatal("live file metadata was not resolved", meta, ok, err)
	}
	if err := os.Remove(filePath); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := noteFileStatus(s, n.ID, id); ok || err != nil {
		t.Fatal("missing file was not reported", ok, err)
	}
	newPath := filepath.Join(dir, "new.txt")
	if err := os.WriteFile(newPath, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RelocateNoteFile(n.ID, id, newPath); err != nil {
		t.Fatal(err)
	}
	if meta, ok, err := noteFileStatus(s, n.ID, id); !ok || err != nil || meta.Path != newPath || meta.Size != 3 {
		t.Fatal("relocation changed or lost the file reference", meta, ok, err)
	}
	src := attachments[0].image.Src
	content, weight := decodeNoteImage(s, noteImageKey{n.ID, src, 128})
	w, h := content.Bitmap.Size()
	if w != 128 || h != 72 || content.Width != 320 || content.Height != 180 || weight != 128*72*4 {
		t.Fatal("thumbnail tier or intrinsic aspect ratio is incorrect", content, w, h, weight)
	}
	if content, _ := decodeNoteImage(s, noteImageKey{"other-note", src, 128}); content.Bitmap != nil {
		t.Fatal("image ownership was not enforced")
	}
}

func TestNoteToolsURLRiskAndBounds(t *testing.T) {
	for _, link := range []string{"https://example.org/a?b=c", "http://localhost:123", "mailto:bao@example.org"} {
		if !validNoteURL(link) {
			t.Error("rejected a supported link", link)
		}
	}
	for _, link := range []string{"https://", "file:///tmp/file", "//example.org", "javascript:alert(0)", "data:text/plain", "mailto:", "https://example.org\n"} {
		if validNoteURL(link) {
			t.Error("accepted a malformed or unsupported link", link)
		}
	}
	for _, ext := range strings.Fields(".exe .bat .cmd .ps1 .lnk .url .msi .scr .com .app .sh .command .vbs .js .jar") {
		if !noteFileHighRisk("sample" + strings.ToUpper(ext)) {
			t.Error("missing high-risk extension", ext)
		}
	}
	if noteFileHighRisk("sample.txt") {
		t.Fatal("text files must open without a high-risk alert")
	}
	for _, body := range []ui.Rect{{X: -30, Y: -20, W: 180, H: 300}, {X: 600, Y: 500, W: 500, H: 300}, {X: -400, Y: -400, W: 1900, H: 1900}} {
		r := canvasNoteToolsRect(body, 12, 398, 700, 550)
		if r.X < 8 || r.Y < 8 || r.X+r.W > 692 || r.Y+r.H > 542 {
			t.Fatal("toolbar escaped the visible canvas", r)
		}
	}
}

func TestNoteImageCacheBudget(t *testing.T) {
	cache := noteImages{entries: make(map[noteImageKey]noteImageEntry)}
	for i := range 8 {
		cache.put(noteImageKey{note: fmt.Sprint(i)}, noteview.ImageContent{}, 8<<20)
	}
	if cache.bytes != noteImageBudget || len(cache.entries) != 4 || cache.evictions != 4 {
		t.Fatal("cache did not retire the oldest decoded bytes", cache.bytes, len(cache.entries), cache.evictions)
	}
	if _, exists := cache.entries[noteImageKey{note: "0"}]; exists {
		t.Fatal("oldest entry survived eviction")
	}
}

func TestNoteToolsCanvasClipboardAndDrop(t *testing.T) {
	if nsgotest.Target() != "" && nsgotest.Target() != "headless" {
		t.Skip("clipboard and file drop are injected by the headless driver")
	}
	f := newCanvasNoteEditFixture(t, "正文")
	a := f.a
	app := desktopFixture(t, a.view, 1000, 680, true)
	app.PressAt(canvasSelector, core.Point{X: 104, Y: 102})
	app.Key("enter")
	app.Advance(20 * time.Millisecond)
	app.Clipboard = "文本"
	app.Key("mod+v")
	app.Settle()
	var edit *noteEditSession
	app.Post(func() { edit = a.notes.active })
	app.Settle()
	if edit == nil || edit.input.Markdown() != "文本正文" {
		t.Fatal("plain clipboard paste did not reach the note")
	}
	app.Paste(noteBodySelector, core.PasteEvent{Files: []core.PastedFile{{MIME: "image/png", Data: g5PNG(t, 96, 48)}}})
	waitForG5(t, app, func() bool { return strings.Contains(edit.input.Markdown(), "note-asset:") })
	path := filepath.Join(t.TempDir(), "附件.txt")
	if err := os.WriteFile(path, []byte("synthetic fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	uri := (&url.URL{Scheme: "file", Path: path}).String()
	app.DropFiles("label:便签编辑区", uri)
	waitForG5(t, app, func() bool { return strings.Contains(edit.input.Markdown(), "file-ref:file_") })
	picked := filepath.Join(t.TempDir(), "插入.png")
	if err := os.WriteFile(picked, g5PNG(t, 60, 40), 0600); err != nil {
		t.Fatal(err)
	}
	app.PickFiles = func(p nsgotest.FilePick) []core.File {
		if p.Title != "插入图片" {
			t.Errorf("unexpected dialog: %q", p.Title)
		}
		return []core.File{{Path: picked}}
	}
	app.Press("label:插入图片")
	waitForG5(t, app, func() bool { return strings.Count(edit.input.Markdown(), "note-asset:") == 2 })
}

func waitForG5(t *testing.T, app *nsgotest.App, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var ok bool
		app.Post(func() { ok = done() })
		app.Settle()
		if ok {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("asynchronous note operation did not finish")
}

func TestNativeNoteToolsScreenshots(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for AppKit rendering")
	}
	for _, size := range []struct{ w, h float32 }{{1000, 680}, {1440, 900}} {
		for _, theme := range []string{"light", "dark"} {
			name := fmt.Sprintf("macos-%gx%g-%s", size.w, size.h, theme)
			t.Run(name, func(t *testing.T) {
				f := newCanvasNoteEditFixture(t, "初稿")
				a, e := f.a, f.e
				a.appearance = theme
				card := &e.Project.Graph.Nodes[0]
				card.NoteSize = Point{360, 340}
				card.Position = Point{124, 130}
				dir := t.TempDir()
				filePath := filepath.Join(dir, "拍摄清单.txt")
				if err := os.WriteFile(filePath, []byte("便签截图测试"), 0600); err != nil {
					t.Fatal(err)
				}
				file, err := f.store.AddNoteFile(card.NoteID, filePath)
				if err != nil {
					t.Fatal(err)
				}
				img, err := f.store.ImportNoteAsset(card.NoteID, g5PNG(t, 360, 180))
				if err != nil {
					t.Fatal(err)
				}
				n := mustNote(t, f.store, card.NoteID)
				content := n.Content()
				content.Body = fmt.Sprintf("# 周末拍摄\n<mark data-hl=\"mint\">带上脚架</mark>\n[%s](%s)\n![样例](%s \"w=270 align=left\")",
					file.Name, file.Link(), img.Source())
				n, err = f.store.UpdateNote(n.ID, n.Revision, content)
				if err != nil {
					t.Fatal(err)
				}
				app := desktopFixture(t, a.view, size.w, size.h, true)
				waitForG5(t, app, func() bool {
					for _, image := range a.notes.images.entries {
						if image.content.Bitmap != nil {
							return true
						}
					}
					return false
				})
				app.Screenshot(name + "-canvas-read")
				app.PressAt(canvasSelector, core.Point{X: 135, Y: 140})
				app.Key("enter")
				app.Advance(20 * time.Millisecond)
				app.Find("label:文字底色")
				app.Key("mod+a")
				app.Find(noteBodySelector)
				app.Press("label:粗体")
				var got string
				app.Post(func() {
					if a.notes.active != nil {
						got = a.notes.active.input.Markdown()
					}
				})
				app.Settle()
				if !strings.Contains(got, "**") {
					t.Fatalf("toolbar click lost the canvas edit selection: %q", got)
				}
				app.Key("mod+z")
				app.PressAt("label:便签编辑区", core.Point{X: 60, Y: 120})
				app.Find("label:图片对齐")
				app.Find("label:删除图片")
				app.Screenshot(name + "-canvas-edit")
				app.Key("mod+k")
				app.WaitFor("label:网址", time.Second)
				app.Screenshot(name + "-url")
				app.Key("escape")
				app.Key("escape")
				w := attachTestNoteWindow(t, f)
				note := desktopFixture(t, func(c *ui.Context) { a.noteWindowView(c, w) }, 320, 270, true)
				note.Find("label:更多编辑工具")
				note.Find("label:便签标题")
				note.Screenshot(name + "-narrow-note")
			})
		}
	}
}

func TestNativeNoteToolsTitleAndLink(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for AppKit keyboard routing")
	}
	f := newCanvasNoteEditFixture(t, "原稿")
	a := f.a
	w := attachTestNoteWindow(t, f)
	app := desktopFixture(t, func(c *ui.Context) { a.noteWindowView(c, w) }, 560, 300, true)
	app.DoublePress("label:便签标题")
	app.WaitFor("label:编辑便签标题", time.Second)
	app.Type("label:编辑便签标题", "新标题")
	app.Key("enter")
	f.wait(t, app, func() bool { return w.edit.tools.title == nil })
	if saved := mustNote(t, f.store, w.record.NoteID); saved.DisplayName() != "新标题" || len(w.history.undo) != 1 {
		t.Fatal("title did not save into the floating window history", saved.Title, w.history.undo)
	}
	app.DoublePress("label:便签标题")
	app.Type("label:编辑便签标题", "快捷保存")
	app.Key("escape")
	f.wait(t, app, func() bool { return w.edit.tools.title == nil })
	app.WaitForGone("label:编辑便签标题", time.Second)
	if saved := mustNote(t, f.store, w.record.NoteID); !strings.Contains(saved.DisplayName(), "快捷保存") {
		t.Fatal("Escape did not save the title", saved)
	}
	app.Key("mod+k")
	app.Type("label:网址", "file:///tmp/ignored")
	app.Key("enter")
	app.Find("text:请输入 http、https 或 mailto 地址")
	app.Key("escape")
	app.WaitForGone("label:网址", time.Second)
	app.Key("mod+k")
	app.Type("label:网址", "mailto:notes@example.org")
	app.Key("enter")
	app.Advance(50 * time.Millisecond)
	app.Post(func() {
		t.Logf("link form %q, error %q, body %q", w.edit.tools.linkValue, w.edit.tools.linkError, w.edit.input.Markdown())
	})
	app.Settle()
	waitForG5(t, app, func() bool { return strings.Contains(w.edit.input.Markdown(), "mailto:") })
	app.Key("mod+z")
	waitForG5(t, app, func() bool { return w.edit.input.Markdown() == "原稿" })
}

func BenchmarkNoteImageDecodeTier(b *testing.B) {
	s, err := openStore(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = s.DB.Close() })
	n, err := s.CreateNote(NoteContent{})
	if err != nil {
		b.Fatal(err)
	}
	img, err := s.ImportNoteAsset(n.ID, g5PNG(b, 1280, 720))
	if err != nil {
		b.Fatal(err)
	}
	key := noteImageKey{n.ID, img.Source(), 256}
	b.ReportAllocs()
	for b.Loop() {
		if content, _ := decodeNoteImage(s, key); content.Bitmap == nil {
			b.Fatal("image did not decode")
		}
	}
}

func TestNoteToolsFileActionsAndEditModifiers(t *testing.T) {
	if nsgotest.Target() != "" && nsgotest.Target() != "headless" {
		t.Skip("system requests are inspected in the headless driver")
	}
	f := newCanvasNoteEditFixture(t, "原稿")
	a := f.a
	n := mustNote(t, f.store, f.e.Project.Graph.Nodes[0].NoteID)
	dir := t.TempDir()
	risky, replacement := filepath.Join(dir, "fixture.command"), filepath.Join(dir, "replacement.txt")
	for _, path := range []string{risky, replacement} {
		if err := os.WriteFile(path, []byte("inert test fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	file, err := f.store.AddNoteFile(n.ID, risky)
	if err != nil {
		t.Fatal(err)
	}
	content := n.Content()
	link := "https://example.test"
	content.Body = fmt.Sprintf("[网址](%s)\n[%s](%s)", link, file.Name, file.Link())
	if _, err := f.store.UpdateNote(n.ID, n.Revision, content); err != nil {
		t.Fatal(err)
	}
	app := desktopFixture(t, a.view, 1000, 680, true)
	at := core.Point{X: 110, Y: 108}
	app.PressAt(canvasSelector, at)
	if len(app.OpenedURLs) != 1 || app.OpenedURLs[0] != link {
		t.Fatal("single click did not dispatch the read-only URL", app.OpenedURLs)
	}
	app.PressAt(canvasSelector, core.Point{X: 200, Y: 142})
	app.Key("enter")
	app.Advance(20 * time.Millisecond)
	app.PressAt("label:便签编辑区", core.Point{X: 4, Y: 5})
	if len(app.OpenedURLs) != 1 {
		t.Fatal("ordinary editing click opened a URL")
	}
	app.PressAtWith("label:便签编辑区", core.Point{X: 4, Y: 5}, core.Modifiers{Platform: true})
	if len(app.OpenedURLs) != 2 {
		t.Fatal("Command-click did not open the URL", app.OpenedURLs)
	}
	app.PressAt(canvasSelector, core.Point{X: 580, Y: 340})
	var fileAt core.Point
	app.Post(func() {
		if a.notes.active != nil {
			t.Error("outside click left the note in edit mode")
			return
		}
		card := f.e.Project.Graph.Nodes[0]
		for y := 120; y < 175; y++ {
			for x := 110; x < 180; x++ {
				if a.canvasNoteLink(card, Point{float64(x), float64(y)}) == file.Link() {
					fileAt = core.Point{X: core.Points(x), Y: core.Points(y)}
					return
				}
			}
		}
	})
	app.Settle()
	if fileAt.Y == 0 {
		t.Fatal("file link is outside the read-only hit layout")
	}
	app.HoverAt(canvasSelector, fileAt)
	waitForG5(t, app, func() bool { return a.notes.fileHover.loaded && a.notes.fileHover.exists })
	app.Find("label:重新定位")
	app.Press("label:打开文件")
	waitForG5(t, app, func() bool { return len(app.Alerts()) > 0 })
	alert := app.Alerts()[0]
	if alert.Title != "打开高风险文件？" || !strings.Contains(alert.Message, file.Name) || alert.Actions[0].Role != core.AlertCancel {
		t.Fatal("opening the risky file bypassed confirmation", alert)
	}
	app.Answer(0)
	if err := os.Remove(risky); err != nil {
		t.Fatal(err)
	}
	app.PickFiles = func(nsgotest.FilePick) []core.File { return []core.File{{Path: replacement}} }
	app.Press("label:打开文件")
	waitForG5(t, app, func() bool { return len(app.Alerts()) > 0 })
	if alert := app.Alerts()[0]; alert.Title != "找不到原文件" || alert.Actions[0].Label != "重新定位" {
		t.Fatal("missing file did not offer relocation", alert)
	}
	app.Answer(0)
	waitForG5(t, app, func() bool {
		got, _ := f.store.NoteFile(n.ID, file.ID)
		return got.Path == replacement
	})
}

func TestNoteToolsFirstContentCanBeAnImage(t *testing.T) {
	if nsgotest.Target() != "" && nsgotest.Target() != "headless" {
		t.Skip("clipboard payload is injected by the headless driver")
	}
	f := newCanvasNoteEditFixture(t, "")
	a := f.a
	app := desktopFixture(t, a.view, 1000, 680, true)
	app.Press("label:新建便签")
	app.Advance(20 * time.Millisecond)
	app.Paste(noteBodySelector, core.PasteEvent{Files: []core.PastedFile{{MIME: "image/png", Data: []byte("invalid")}}})
	waitForG5(t, app, func() bool {
		return a.notes.active != nil && a.notes.active.tools.err != ""
	})
	if notes, err := f.store.ListNotes("", false); len(notes) != 0 || err != nil {
		t.Fatal("failed first paste left an empty note", notes, err)
	}
	app.Paste(noteBodySelector, core.PasteEvent{Files: []core.PastedFile{{MIME: "image/png", Data: g5PNG(t, 96, 48)}}})
	waitForG5(t, app, func() bool {
		return len(f.e.Project.Graph.Nodes) == 1 && strings.Contains(a.notes.active.body, "note-asset:")
	})
}
