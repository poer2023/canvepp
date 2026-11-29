package main

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"canvepp/native/internal/notedoc"
	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestImportStickyNotesSeed(t *testing.T) {
	source := filepath.Join(t.TempDir(), "seed")
	if err := os.CopyFS(source, os.DirFS("../artifacts/native-sticky-notes-l1/seed")); err != nil {
		t.Fatal(err)
	}
	before := stickyNoteWorkspaceHashes(t, source)
	dest := t.TempDir()
	store, err := openStore(dest)
	if err != nil {
		t.Fatal(err)
	}
	report, err := store.importStickyNotes(source)
	_ = store.Close()
	if err != nil || report.Imported != 2 || report.CanvasID == "" || report.FileLinks != 1 || report.Images != 0 {
		t.Fatalf("import: %+v, %v", report, err)
	}

	store, err = openStore(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	projects, err := store.Projects()
	if err != nil || len(projects) != 1 || projects[0].ID != report.CanvasID || len(projects[0].Graph.Nodes) != 2 {
		t.Fatalf("reopen: %+v, %v", projects, err)
	}
	expected := []struct{ id, name, color, body string }{
		{"note_e734529ceaf68d", "品牌海报交付计划", "butter", "# 测试工作区\n这是用于 Wails 验收的中文正文。PRIVATE_EDITOR_SENTINEL\n- [x] 确认文案\n- [ ] 核对输出尺寸\n交稿时间：2026-11-29\n\\[\\[包装物料设计\\]\\]"},
		{"note_7f469b9ed681df", "包装物料设计", "mint", "## 物料清单\n- 海报\n- 折页\n截止日期：2026-11-29\n\\[\\[品牌海报交付计划\\]\\]"},
	}
	canvas := projects[0]
	for i, node := range canvas.Graph.Nodes {
		want := expected[i]
		if node.ID == want.id || node.LegacyNoteID != want.id || node.Name != want.name || node.NoteColor != want.color ||
			!node.isNote() || node.Config.Text != want.body || node.ProjectID != canvas.ID ||
			node.Position != (Point{X: float64(i * 260)}) {
			t.Errorf("note %d: %+v, body %q", i, node, node.Config.Text)
		}
	}

	repeated, err := store.importStickyNotes(source)
	if err != nil || repeated != (stickyNoteImport{Duplicate: 2}) {
		t.Fatalf("repeat: %+v, %v", repeated, err)
	}
	after, err := store.Projects()
	if err != nil || !reflect.DeepEqual(after, projects) {
		t.Fatalf("repeat modified destination: %v", err)
	}
	if after := stickyNoteWorkspaceHashes(t, source); !reflect.DeepEqual(after, before) {
		t.Fatalf("legacy workspace changed: before %v, after %v", before, after)
	}

	// Trashing a note preserves its source ID, while new files remain importable.
	node := canvas.Graph.Nodes[0]
	canvas.Graph.Nodes = canvas.Graph.Nodes[1:]
	trash := Trash{ID: uuid(), ProjectID: canvas.ID, Node: node, DeletedAt: timestamp()}
	if err := store.Save(canvas, []Trash{trash}); err != nil {
		t.Fatal(err)
	}
	writeLegacyStickyFixture(t, source, "note_incremental", "新增便签")
	incremental, err := store.importStickyNotes(source)
	if err != nil || incremental.Imported != 1 || incremental.Duplicate != 2 || incremental.CanvasID == canvas.ID {
		t.Fatalf("incremental: %+v, %v", incremental, err)
	}
}

func TestImportStickyNotesYAMLAndSize(t *testing.T) {
	store := testStore(t)
	source := t.TempDir()
	writeLegacyStickyFixture(t, source, "note_yaml", "\xef\xbb\xbf---\r\n"+
		"id: note_mismatched\r\ntitle: '标题: 旧便签'\r\ncolor: sky\r\ncreatedAt: 2025-10-03T08:00:00Z\r\n"+
		"unknown: { preserve: true }\r\n---\r\n\r\n# 第一行\r\n\r\n分行的\r\n段落\r\n")
	writeLegacyStickyFixture(t, source, "note_exact", "---\n{\"createdAt\":\"2025-10-04T00:30:00+08:00\"}\n---\n\n"+
		strings.Repeat("a", maxNoteBodyBytes))
	writeLegacyStickyFixture(t, source, "note_large", strings.Repeat("a", maxNoteBodyBytes+1))
	writeLegacyStickyFixture(t, source, "note_escaped_large", strings.Repeat("]", maxNoteBodyBytes/2+1))
	report, err := store.importStickyNotes(source)
	if err != nil || report.Imported != 2 || report.Oversized != 2 || report.Duplicate != 0 {
		t.Fatalf("size and YAML: %+v, %v", report, err)
	}
	projects, err := store.Projects()
	if err != nil || len(projects) != 1 {
		t.Fatalf("projects: %v, %v", projects, err)
	}
	nodes := projects[0].Graph.Nodes
	if nodes[0].LegacyNoteID != "note_yaml" || nodes[0].NoteColor != "sky" || nodes[0].Name != "标题: 旧便签" ||
		nodes[0].Config.Text != "# 第一行\n分行的 段落" {
		t.Fatalf("YAML note: %+v", nodes[0])
	}
	if nodes[1].LegacyNoteID != "note_exact" || len(nodes[1].Config.Text) != maxNoteBodyBytes || nodes[1].NoteColor != "butter" {
		t.Fatalf("64 KiB note: %s, %d bytes, %s", nodes[1].LegacyNoteID, len(nodes[1].Config.Text), nodes[1].NoteColor)
	}
}

func TestImportStickyNotesConcurrent(t *testing.T) {
	source := t.TempDir()
	writeLegacyStickyFixture(t, source, "note_one", "正文")
	store := testStore(t)
	var results [2]stickyNoteImport
	var errs [2]error
	start, done := make(chan struct{}), make(chan struct{}, 2)
	for i := range results {
		go func() {
			<-start
			results[i], errs[i] = store.importStickyNotes(source)
			done <- struct{}{}
		}()
	}
	close(start)
	for range results {
		<-done
	}
	if errs[0] != nil || errs[1] != nil || results[0].Imported+results[1].Imported != 1 || results[0].Duplicate+results[1].Duplicate != 1 {
		t.Fatalf("concurrent imports: %+v, %v", results, errs)
	}
	projects, err := store.Projects()
	if err != nil || len(projects) != 1 || len(projects[0].Graph.Nodes) != 1 {
		t.Fatalf("concurrent import result: %+v, %v", projects, err)
	}
}

func TestImportStickyNotesErrorsDoNotWriteCanvas(t *testing.T) {
	store := testStore(t)
	source := t.TempDir()
	if _, err := store.importStickyNotes(source); err == nil {
		t.Fatal("missing notes directory accepted")
	}
	writeLegacyStickyFixture(t, source, "note_ok", "有效便签")
	writeLegacyStickyFixture(t, source, "note_z_invalid", "---\ncolor: [unterminated\n---\n")
	if _, err := store.importStickyNotes(source); err == nil || !strings.Contains(err.Error(), "note_z_invalid.md") {
		t.Fatalf("malformed frontmatter error: %v", err)
	}
	projects, err := store.Projects()
	if err != nil || len(projects) != 0 {
		t.Fatalf("invalid workspace produced a partial canvas: %+v, %v", projects, err)
	}
}

func TestConvertLegacyNoteMarkdown(t *testing.T) {
	source := "# 一级 ###\n\n" +
		"有 **粗体**、_斜体_、__也粗__、~~删除~~、`code *and* ![示例](a.png)`、[**主页**](https://example.test/a(b) \"标题\")。\n" +
		"第二行 <mark data-hl=\"mint\">彩色</mark>与==黄色==。\n\n" +
		"* 无序\n  + 子项\n9. 有序\n- [X] 完成\n- [ ] 待办\n\n" +
		"![附件](../assets/note_fixture/photo.png \"w=300 align=left\")\n\n" +
		"[机密](file-ref:file_example)\n\n[本地](file:///qa.txt)\n\n" +
		"[[链接名称]] <tag> \\*无样式\\* this_has_underscores\n\n" +
		"> **引用原样**\n\n#### 四级保留\n\n~~~go\n![示例](demo.png)\n~~~\n\n" +
		"第二级\n----------\n"
	doc, images, links := convertLegacyNoteMarkdown(source)
	stored := doc.Markdown()
	want := "# 一级\n" +
		"有 **粗体**、*斜体*、**也粗**、~~删除~~、`code *and* ![示例](a.png)`、[**主页**](https://example.test/a\\(b\\))。 第二行 彩色与黄色。\n" +
		"- 无序\n  - 子项\n1. 有序\n- [x] 完成\n- [ ] 待办\n" +
		"\\[\\[链接名称\\]\\] <tag> \\*无样式\\* this_has_underscores\n" +
		"> \\*\\*引用原样\\*\\*\n#### 四级保留\n\\~\\~\\~go\n!\\[示例\\](demo.png)\n\\~\\~\\~\n## 第二级"
	if images != 1 || links != 2 || stored != want {
		t.Fatalf("images=%d, links=%d, stored:\n%s\nwant:\n%s", images, links, stored, want)
	}
	if reopened := notedoc.Parse(stored); !reflect.DeepEqual(reopened, doc.Normalize()) {
		t.Fatalf("parsed import differs from converted document: %+v", reopened)
	}
}

func TestStickyNoteImportSettings(t *testing.T) {
	a := &desktop{appearance: "light"}
	var surface *ui.Surface
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		surface = ui.NewSurface(scope, a.settingsView, nil)
		return surface.Node()
	}, nsgotest.Size(1000, 680))
	app.Press("label:设置：数据")
	message := (stickyNoteImport{CanvasID: "fixture", Imported: 2, Images: 1, FileLinks: 1}).message()
	for _, size := range []struct{ width, height core.Points }{{1000, 680}, {1440, 900}} {
		app.Resize(size.width, size.height)
		for _, theme := range []string{"light", "dark"} {
			app.SetEnvironment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Dark: theme == "dark", ReduceMotion: true})
			app.Post(func() {
				a.appearance = theme
				a.importNoteSettings = settingsTask{message: message}
				surface.Invalidate()
			})
			app.Advance(selectionDuration)
			prev := app.Find("label:导入画布或备份").Bounds()
			button := app.Find("label:导入便签工作区").Bounds()
			if button.Origin.Y <= prev.Origin.Y || button.Origin.X+button.Size.Width > size.width {
				t.Fatalf("import buttons are misaligned at %v %s: %v, %v", size, theme, prev, button)
			}
			app.Find("text:" + message)
			if nsgotest.Target() != "" {
				app.Screenshot(fmt.Sprintf("settings-%gx%g-%s", size.width, size.height, theme))
			}
			app.Post(func() {
				a.importNoteSettings.busy = true
				surface.Invalidate()
			})
			app.Settle()
			app.Find("label:正在导入便签…")
		}
	}
}

func BenchmarkConvertLegacyNoteMarkdown(b *testing.B) {
	const paragraph = "这是 **计划** 与 [参考](https://example.test)。\n换行后继续。\n\n- [x] 确认\n\n![附件](photo.png)\n\n"
	source := strings.Repeat(paragraph, maxNoteBodyBytes/len(paragraph))
	b.SetBytes(int64(len(source)))
	b.ReportAllocs()
	for b.Loop() {
		doc, images, _ := convertLegacyNoteMarkdown(source)
		if doc.Markdown() == "" || images == 0 {
			b.Fatal("empty conversion")
		}
	}
}

func writeLegacyStickyFixture(t *testing.T, root, id, body string) {
	t.Helper()
	dir := filepath.Join(root, "notes")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id+".md"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func stickyNoteWorkspaceHashes(t *testing.T, root string) map[string][32]byte {
	t.Helper()
	hashes := make(map[string][32]byte)
	if err := fs.WalkDir(os.DirFS(root), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(filepath.Join(root, path))
		if err == nil {
			hashes[path] = sha256.Sum256(data)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return hashes
}
