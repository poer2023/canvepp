package main

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"canvepp/native/internal/notedoc"
	"canvepp/native/internal/noteview"
	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestNoteThumbnailTierAndOriginalBytes(t *testing.T) {
	store := testStore(t)
	note, err := store.CreateNote(NoteContent{})
	if err != nil {
		t.Fatal(err)
	}
	raw := g5PNG(t, 1200, 2400)
	attachments, err := storeNoteAttachments(store, note.ID, noteAttachmentImage, nil, raw)
	if err != nil || len(attachments) != 1 {
		t.Fatal("inserting image", attachments, err)
	}
	attrs := *attachments[0].image
	doc := insertNoteAttachmentBlocks(notedoc.NewState(notedoc.Parse("")), attachments).Doc
	if attrs.Width != 0 || strings.Contains(doc.Markdown(), "w=") {
		t.Fatal("insertion persisted a thumbnail width", doc.Markdown())
	}
	meta, owned, err := store.readOwnedNoteAsset(note.ID, attrs.Src)
	if err != nil || !bytes.Equal(owned, raw) {
		t.Fatal("stored original changed", err)
	}
	path, err := store.noteImageFile(meta)
	if err != nil {
		t.Fatal(err)
	}
	if source, err := os.ReadFile(path); err != nil || !bytes.Equal(source, raw) {
		t.Fatal("source command path did not resolve the original bytes", err)
	}
	if strings.Contains(doc.ExportMarkdown(), path) {
		t.Fatal("the source path leaked into Markdown")
	}
	if _, _, err := store.readOwnedNoteAsset("unrelated note", attrs.Src); err == nil {
		t.Fatal("resolved an attachment through a different note")
	}
	key := noteImageKey{note.ID, attrs.Src, 256}
	content, weight := decodeNoteImage(store, key)
	w, h := content.Bitmap.Size()
	if w != 128 || h != 256 || weight != 128*256*4 || content.Width != 1200 || content.Height != 2400 {
		t.Fatalf("tier decoded as %d × %d and %d bytes, intrinsic %d × %d", w, h, weight, content.Width, content.Height)
	}
	a := &desktop{store: store}
	a.notes.images = &noteImages{entries: map[noteImageKey]noteImageEntry{key: {content: content}}, pending: map[noteImageKey]bool{
		{note.ID, attrs.Src, 512}: true,
	}}
	v := &noteImageView{width: 540, scale: 1, pixels: 1, attrs: []notedoc.ImageAttrs{attrs}}
	if got := a.noteImageAtSize(v, note.ID, attrs.Src); got.Bitmap != content.Bitmap || a.notes.images.tick != 1 {
		t.Fatal("did not use the thumbnail tier as the requested bitmap")
	}
}

func TestNoteImageContextMenuCopiesOriginal(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless clipboard stays isolated from the system")
	}
	f := newCanvasNoteEditFixture(t, "便签")
	card := &f.e.Project.Graph.Nodes[0]
	card.NoteSize = Point{360, 230}
	raw := g5PNG(t, 480, 320)
	asset, err := f.store.ImportNoteAsset(card.NoteID, raw)
	if err != nil {
		t.Fatal(err)
	}
	record := mustNote(t, f.store, card.NoteID)
	content := record.Content()
	content.Body = fmt.Sprintf("![附件](%s \"align=left\")", asset.Source())
	if _, err := f.store.UpdateNote(record.ID, record.Revision, content); err != nil {
		t.Fatal(err)
	}
	app := desktopFixture(t, f.a.view, 1000, 680, true)
	app.PressAt(canvasSelector, core.Point{X: 100, Y: 94})
	app.Key("enter")
	app.RightClick("label:便签编辑区")
	want := []string{"查看大图", "用默认应用打开", "在访达中显示", "复制图片"}
	if len(app.PopupMenu) != len(want) {
		t.Fatalf("image context menu = %v", app.PopupMenu)
	}
	for i, title := range want {
		if app.PopupMenu[i].Label != title && !(i == 2 && app.PopupMenu[i].Label == "在资源管理器中显示") {
			t.Fatalf("menu entry %d is %q, want %q", i, app.PopupMenu[i].Label, title)
		}
	}
	app.ChoosePopup("复制图片")
	waitForG5(t, app, func() bool { return bytes.Equal(app.ClipboardImage, raw) })
}

func TestNativeH2NoteToolsAndPreview(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos")
	}
	for _, size := range []struct{ w, h float32 }{{1000, 680}, {1440, 900}} {
		for _, theme := range []string{"light", "dark"} {
			name := fmt.Sprintf("macos-%gx%g-%s", size.w, size.h, theme)
			t.Run(name, func(t *testing.T) {
				f := newCanvasNoteEditFixture(t, "初稿")
				a, e := f.a, f.e
				a.appearance = theme
				card := &e.Project.Graph.Nodes[0]
				card.NoteSize, card.Position = Point{468, 310}, Point{124, 130}
				asset, err := f.store.ImportNoteAsset(card.NoteID, g5PNG(t, 960, 480))
				if err != nil {
					t.Fatal(err)
				}
				note := mustNote(t, f.store, card.NoteID)
				body := fmt.Sprintf("拍摄计划\n- [ ] gyp 整理实拍样张\n![样张](%s \"align=left\")", asset.Source())
				if _, err := f.store.UpdateNote(note.ID, note.Revision, NoteContent{Color: note.Color, Body: body}); err != nil {
					t.Fatal(err)
				}
				app := desktopFixture(t, a.view, size.w, size.h, true)
				waitForG5(t, app, func() bool {
					for key, entry := range a.notes.images.entries {
						if key.source == asset.Source() && entry.content.Bitmap != nil {
							return true
						}
					}
					return false
				})
				app.Screenshot(name + "-thumbnail")
				app.PressAt(canvasSelector, core.Point{X: 200, Y: 245})
				app.WaitFor("label:原图预览", time.Second)
				app.Screenshot(name + "-original")
				app.Key("escape")
				app.WaitForGone("label:原图预览", time.Second)

				app.PressAt(canvasSelector, core.Point{X: 129, Y: 135})
				app.Key("enter")
				app.PressAt("label:便签编辑区", core.Point{X: 60, Y: 12})
				app.Press("label:块类型")
				app.WaitFor("label:标题 1", time.Second)
				app.Advance(20 * time.Millisecond)
				if !app.Find("label:正文").Focused {
					t.Fatalf("popover did not focus its current block:\n%s", app.Dump())
				}
				app.Screenshot(name + "-block-type")
				app.Key("down")
				app.Key("enter")
				app.Advance(20 * time.Millisecond)
				checkFormat := func(kind notedoc.BlockKind, level int, highlight notedoc.Highlight) {
					t.Helper()
					app.Post(func() {
						if a.notes.active == nil {
							t.Error("format action ended the editor session")
							return
						}
						gotKind, gotLevel, _, gotHighlight, _ := a.notes.active.input.Format()
						if gotKind != kind || gotLevel != level || gotHighlight != highlight {
							t.Errorf("format got %v/%d/%v, want %v/%d/%v", gotKind, gotLevel, gotHighlight, kind, level, highlight)
						}
					})
					app.Settle()
				}
				checkFormat(notedoc.Heading, 1, notedoc.NoHighlight)
				app.Press("label:块类型")
				app.WaitFor("label:标题 2", time.Second)
				app.Key("escape")
				app.WaitForGone("label:标题 2", time.Second)
				app.Advance(20 * time.Millisecond)
				if !app.Find(noteBodySelector).Focused {
					t.Fatal("Escape did not restore the editor")
				}
				app.Key("mod+alt+3")
				checkFormat(notedoc.Heading, 3, notedoc.NoHighlight)
				app.Press("label:选择文字底色")
				app.WaitFor("label:清除底色", time.Second)
				app.Screenshot(name + "-highlight")
				app.Press("label:薄荷")
				checkFormat(notedoc.Heading, 3, notedoc.HighlightMint)
				app.Press("label:选择文字底色")
				app.Press("label:清除底色")
				checkFormat(notedoc.Heading, 3, notedoc.NoHighlight)
				app.Press("label:文字底色")
				checkFormat(notedoc.Heading, 3, notedoc.HighlightMint)
				app.Press("label:文字底色")
				checkFormat(notedoc.Heading, 3, notedoc.NoHighlight)
				app.Press("label:便签颜色")
				app.WaitFor("label:石墨灰", time.Second)
				app.Screenshot(name + "-note-color")
				app.Press("label:天空蓝")
				f.wait(t, app, func() bool { return mustNote(t, f.store, card.NoteID).Color == "sky" })
				app.Post(func() {
					if a.notes.active.node.NoteColor != "sky" {
						t.Error("note color did not change")
					}
				})
				app.Settle()

				app.PressAt("label:便签编辑区", core.Point{X: 100, Y: 110})
				app.Find("label:图片对齐")
				app.DoublePress("label:便签编辑区")
				app.WaitFor("label:原图预览", time.Second)
				app.Key("escape")
				app.WaitForGone("label:原图预览", time.Second)
				app.Advance(20 * time.Millisecond)
				if !app.Find(noteBodySelector).Focused {
					t.Fatal("closing the original preview did not return focus")
				}
			})
		}
	}
}

func TestNativeH2LibraryReadOnlyImage(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos")
	}
	f := newCanvasNoteEditFixture(t, "")
	note, err := f.store.CreateNote(NoteContent{Title: "只读样张"})
	if err != nil {
		t.Fatal(err)
	}
	image, err := f.store.ImportNoteAsset(note.ID, g5PNG(t, 480, 320))
	if err != nil {
		t.Fatal(err)
	}
	content := note.Content()
	content.Body = fmt.Sprintf("![原图](%s \"align=left\")", image.Source())
	note, err = f.store.UpdateNote(note.ID, note.Revision, content)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.store.TrashNote(note.ID, note.Revision); err != nil {
		t.Fatal(err)
	}
	f.a.openWorkspace(allNotes)
	f.a.notesLibrary.filter = int(noteLibraryTrash)
	app := desktopFixture(t, f.a.view, 1000, 680, true)
	app.Press("label:只读样张")
	app.PressAt("label:便签预览区", core.Point{X: 65, Y: 65})
	app.WaitFor("label:原图预览", time.Second)
	app.Key("escape")
	app.WaitForGone("label:原图预览", time.Second)
}

func TestNativeH2NarrowToolbar(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos")
	}
	f := newCanvasNoteEditFixture(t, "便签")
	w := attachTestNoteWindow(t, f)
	app := desktopFixture(t, func(c *ui.Context) { f.a.noteWindowView(c, w) }, 220, 200, true)
	app.Find("label:块类型")
	app.WaitForGone("label:删除线", time.Second)
	app.Press("label:更多编辑工具")
	app.Find("label:删除线")
	app.Press("label:更多编辑工具")
	app.Press("label:块类型")
	app.WaitFor("label:标题 2", time.Second)
	app.Press("label:标题 2")
	app.Key("mod+alt+0")
	app.Post(func() {
		kind, _, _, _, _ := w.edit.input.Format()
		if kind != notedoc.Paragraph {
			t.Error("narrow toolbar did not return to the editor for its next shortcut")
		}
	})
	app.Settle()
}

func BenchmarkH2NoteThumbnailDecode(b *testing.B) {
	raw := g5PNG(b, 1600, 2400)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := noteThumbnail(raw, NoteAsset{Width: 1600, Height: 2400, Mime: "image/png"}, noteview.ImageThumbnailEdge); err != nil {
			b.Fatal(err)
		}
	}
}
