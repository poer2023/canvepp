package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestNativeNotesLibraryKeyboardAndSave(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for patched input")
	}
	f := newCanvasNoteEditFixture(t, "")
	a := f.a
	for _, title := range []string{"第一张便签", "第二张便签"} {
		if _, err := f.store.CreateNote(NoteContent{Title: title, Body: "示例正文"}); err != nil {
			t.Fatal(err)
		}
	}
	a.openWorkspace(allNotes)
	app := desktopFixture(t, a.view, 1000, 680, true)
	app.Press("label:第二张便签")
	app.Key("down")
	app.Advance(20 * time.Millisecond)
	if !app.Find("label:第一张便签").Focused {
		t.Fatal("down did not move list focus")
	}
	if a.notes.library == nil || a.notes.library.note.Title != "第一张便签" {
		t.Fatal("down did not move to the next note", a.notesLibrary.selected)
	}
	id := a.notesLibrary.selected
	app.Key("enter")
	if !app.Find(noteBodySelector).Focused {
		t.Fatal("enter did not focus the body")
	}
	app.Type(noteBodySelector, "修改")
	app.Key("mod+z")
	if a.notes.library.body != "示例正文" {
		t.Fatal("the body did not undo its own edit", a.notes.library.body)
	}
	app.Type(noteBodySelector, "保存")
	app.Advance(20 * time.Millisecond)
	app.Key("mod+enter")
	app.Advance(20 * time.Millisecond)
	f.wait(t, app, func() bool { return len(a.notes.pending) == 0 })
	if got := mustNote(t, f.store, id).Body; !strings.Contains(got, "保存") {
		t.Fatalf("the shortcut did not submit the body: %q", got)
	}
	app.Press("label:便签标题")
	app.Key("mod+a")
	app.Type("label:便签标题", "新标题")
	app.Key("escape")
	f.wait(t, app, func() bool { return !a.notesLibrary.saving && len(a.notes.pending) == 0 })
	if got := mustNote(t, f.store, id).Title; got != "新标题" {
		t.Fatal("escape did not save the title", got)
	}
	app.Press("label:新标题")
	app.Key("mod+z")
	if got := mustNote(t, f.store, id).Title; got != "第一张便签" {
		t.Fatal("list undo did not use committed history", got)
	}
	app.Press("label:第一张便签")
	app.Key("delete")
	if got := mustNote(t, f.store, id); got.DeletedAt == "" {
		t.Fatal("delete did not move the note to trash")
	}
	app.Press("label:撤销移入回收站")
	if got := mustNote(t, f.store, id); got.DeletedAt != "" {
		t.Fatal("notice undo did not restore the note")
	}
	app.Press("label:全部图片")
	if a.notes.library != nil || a.left != allPictures {
		t.Fatal("leaving the article did not end its edit session")
	}
}

func TestNativeNotesLibraryScreenshots(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for screenshots")
	}
	for _, theme := range []string{"light", "dark"} {
		for _, size := range []struct{ w, h float32 }{{1000, 680}, {1440, 900}} {
			name := fmt.Sprintf("macos-%gx%g-%s", size.w, size.h, theme)
			t.Run(name, func(t *testing.T) {
				f := newCanvasNoteEditFixture(t, "")
				a := f.a
				a.appearance = theme
				for _, item := range []NoteContent{
					{Title: "书桌布置与灯光参考，周四前确认尺寸和插座位置", Body: "暖色灯光与灰白墙面。", Color: "sky"},
					{Title: "下周的编辑计划", Body: "记得核对导出文件。", Color: "lavender"},
					{Title: "周末采购", Body: "# 茶会\n记得确认来访人数和饮品偏好。\n- [ ] 茶叶\n- [x] 鲜花\n- [ ] 甜点", Color: "butter"},
				} {
					if _, err := f.store.CreateNote(item); err != nil {
						t.Fatal(err)
					}
				}
				a.placeLibraryNote(a.storeNoteForScreenshot(t, "周末采购"), f.e.Project.ID)
				a.notices = nil
				a.openWorkspace(allNotes)
				app := desktopFixture(t, a.view, size.w, size.h, true)
				app.Press("label:周末采购")
				app.Find("label:便签标题")
				app.Find(noteBodySelector)
				app.Find("label:定位画布：" + f.e.Project.Name)
				app.Screenshot(name + "-notes")
				a.settingsTab = 3
				settings := desktopFixture(t, a.settingsView, size.w, size.h, true)
				settings.Find("label:默认宽度")
				settings.Find("label:正文字号")
				settings.Find("label:启动时恢复桌面便签")
				settings.Screenshot(name + "-settings")
			})
		}
	}
}

func (a *desktop) storeNoteForScreenshot(t *testing.T, title string) string {
	t.Helper()
	items, err := a.store.ListNotes(title, false)
	if err != nil || len(items) != 1 {
		t.Fatalf("screenshot note %q: %v (%v)", title, err, items)
	}
	return items[0].ID
}

func TestNotesLibraryPurgeConfirm(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "旧便签")
	a, e := f.a, f.e
	id := e.Project.Graph.Nodes[0].NoteID
	note := mustNote(t, f.store, id)
	if err := a.TrashGlobalNote(id, note.Revision); err != nil {
		t.Fatal(err)
	}
	a.rail.Collapsed = true
	a.notesLibrary.filter = int(noteLibraryTrash)
	app := desktopFixture(t, a.view, 1000, 680, true)
	app.Press("label:全部便签")
	const purge = "label:永久删除便签…"
	app.Press(purge)
	app.Find("text:将删除便签及其在 1 张画布上的卡片，无法恢复。")
	app.Key("escape")
	if a.notesLibrary.purgeOpen || len(app.Query("label:永久删除")) > 0 || len(e.Project.Graph.Nodes) != 1 {
		t.Fatal("escape did not dismiss the purge confirmation safely")
	}
	app.Press(purge)
	app.Press("label:永久删除")
	if _, err := f.store.Note(id); err == nil || len(e.Project.Graph.Nodes) != 0 {
		t.Fatal("confirmed purge did not delete the note and its card")
	}
	app.Find("text:便签回收站为空")
}
