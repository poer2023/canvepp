package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"canvepp/native/internal/notegraph"
	ui "canvepp/native/internal/nsview"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

const (
	noteLibraryViewMenu = "label:便签视图"
	noteGraphSelector   = "label:便签关系图"
)

func TestNoteLibraryViewInteractions(t *testing.T) {
	f := newCanvasNoteEditFixture(t, "")
	a := f.a
	a.openWorkspace(allNotes)
	target := newNote("note_g7_target", NoteContent{Title: "交付清单", Body: "2026-12-03\n- 整理样张"})
	source := newNote("note_g7_source", NoteContent{Title: "拍摄计划", Body: "[[交付清单]]"})
	for _, note := range []Note{target, source} {
		note.CreatedAt, note.UpdatedAt = "2026-11-15T12:00:00Z", "2026-11-15T12:00:00Z"
		if err := f.store.createNoteWithID(note); err != nil {
			t.Fatal(err)
		}
	}
	a.notesLibrary.selected = source.ID
	a.notesLibrary.calendar.goTo(time.Date(2026, 12, 3, 0, 0, 0, 0, time.Local))
	app := desktopFixture(t, a.view, 1000, 680, true)
	app.Find(noteBodySelector)
	app.PressAtWith("label:便签编辑区", core.Point{X: 10, Y: 8}, core.Modifiers{Platform: true})
	if a.notesLibrary.selected != target.ID {
		t.Fatal("modifier click did not follow the wiki link in the library editor")
	}
	app.Press(noteLibraryViewMenu)
	app.ChoosePopup("日历")
	app.Find("text:2026 年 12 月")
	const empty = "label:2026 年 12 月 4 日，0 条便签"
	app.Press("label:2026 年 12 月 2 日，0 条便签")
	app.Key("right")
	if got := notegraph.DateKey(a.notesLibrary.calendar.date); got != "2026-12-03" {
		t.Fatal("date arrow: ", got)
	}
	app.DoublePress(empty)
	if id := a.notesLibrary.selected; id == target.ID || mustNote(t, f.store, id).Body != "2026-12-04" {
		t.Fatal("double click did not create a note with the clicked date")
	}
	app.Press("label:周视图")
	app.Find("text:11 月 30 日 – 12 月 6 日")
	app.Press("label:日视图")
	app.Find("text:2026 年 12 月 4 日")
	app.Press("label:下一页日历")
	app.Find("text:2026 年 12 月 5 日")
	app.Press("label:回到今天")
	if date := notegraph.DateKey(a.notesLibrary.calendar.date); date != notegraph.DateKey(time.Now()) {
		t.Fatal("today: ", date)
	}
	app.Press(noteLibraryViewMenu)
	app.ChoosePopup("关系图")
	app.Find(noteGraphSelector)
	g := &a.notesLibrary.graph
	for _, node := range g.snapshot.Nodes {
		if node.NoteID == source.ID {
			app.PressAt(noteGraphSelector, core.Point{
				X: core.Points(g.transform.X + node.X*g.transform.Scale),
				Y: core.Points(g.transform.Y + node.Y*g.transform.Scale),
			})
			break
		}
	}
	if a.notesLibrary.selected != source.ID {
		t.Fatal("clicking the painted node did not open the note")
	}
	app.Press("label:定位关系图节点")
	app.ChoosePopup("交付清单")
	if a.notesLibrary.selected != target.ID {
		t.Fatal("graph node did not use the shared detail selection")
	}
	app.Press("label:筛选便签：全部")
	app.ChoosePopup("回收站")
	app.Find("text:请切换到列表查看便签回收站")
}

func TestNoteLibraryReferencesFromCanvasAndFloatingNote(t *testing.T) {
	for _, host := range []string{"canvas", "floating"} {
		t.Run(host, func(t *testing.T) {
			f := newCanvasNoteEditFixture(t, "[[交付清单]]")
			a := f.a
			target, err := f.store.CreateNote(NoteContent{Title: "交付清单"})
			if err != nil {
				t.Fatal(err)
			}
			if host == "canvas" {
				app := desktopFixture(t, a.view, 1000, 680, true)
				app.PressAt(canvasSelector, core.Point{X: 110, Y: 108})
			} else {
				card := f.e.Project.Graph.Nodes[0]
				note := a.newFloatingNote(f.e, card, NoteWindow{NoteID: card.NoteID})
				a.noteWindows.open = map[string]*floatingNote{card.NoteID: note}
				app := desktopFixture(t, func(c *ui.Context) { a.noteWindowView(c, note) }, 300, 240, true)
				app.PressAt("label:便签编辑区", core.Point{X: 10, Y: 8})
			}
			if a.left != allNotes || a.notesLibrary.selected != target.ID || len(a.notices) != 0 {
				t.Fatal("read-only reference did not select the target in the notes library")
			}
		})
	}
}

func TestNativeNotesLibraryViewsScreenshots(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("run with nsgo test -target macos for AppKit pixels")
	}
	for _, size := range []struct{ w, h float32 }{{1000, 680}, {1440, 900}} {
		for _, theme := range []string{"light", "dark"} {
			name := fmt.Sprintf("macos-%gx%g-%s", size.w, size.h, theme)
			t.Run(name, func(t *testing.T) {
				f := newCanvasNoteEditFixture(t, "")
				a := f.a
				a.appearance = theme
				a.openWorkspace(allNotes)
				const activeDay = "2026-12-03"
				for i, item := range []NoteContent{
					{Title: "茶室拍摄计划", Color: "butter", Body: "交稿时间：2026-12-03 18:00\n[[场地与灯光]] · #拍摄\n- [x] 确认光线和机位\n- [ ] 归档精选照片"},
					{Title: "场地与灯光", Color: "sky", Body: activeDay + "\n窗边自然光，补灯用白墙反射。 #拍摄"},
					{Title: "镜头与道具", Color: "mint", Body: activeDay + "\n杯碟、纱帘和一束鲜花。\n[[茶室拍摄计划]]"},
					{Title: "样张校对", Color: "rose", Body: "2026-12-09\n统一色温和导出尺寸。"},
					{Title: "归档备份", Color: "lavender", Body: "2026-12-14\n备份原片和导出的 JPEG。"},
				} {
					n := newNote(fmt.Sprintf("note_g7_fixture_%d", i), item)
					n.CreatedAt, n.UpdatedAt = "2026-12-01T12:00:00Z", "2026-12-02T12:00:00Z"
					if err := f.store.createNoteWithID(n); err != nil {
						t.Fatal(err)
					}
					if i == 0 {
						a.notesLibrary.selected = n.ID
					}
				}
				date, _ := notegraph.DateFromKey(activeDay, time.Local)
				a.notesLibrary.calendar.goTo(date)
				app := desktopFixture(t, a.view, size.w, size.h, true)
				app.Find("label:茶室拍摄计划")
				app.Screenshot(name + "-list")
				app.Press(noteLibraryViewMenu)
				app.ChoosePopup("日历")
				app.Find("text:2026 年 12 月")
				app.Find("text:还有 1 条")
				app.Screenshot(name + "-calendar")
				app.Press(noteLibraryViewMenu)
				app.ChoosePopup("关系图")
				app.Find(noteGraphSelector)
				g := &a.notesLibrary.graph
				if len(g.snapshot.Nodes) < 5 || len(g.edges) == 0 || g.width == 0 {
					t.Fatal("missing graph geometry")
				}
				app.Screenshot(name + "-graph")
				if !strings.Contains(a.notes.library.body, "[[场地与灯光]]") {
					t.Fatal("visiting the views modified the note source")
				}
			})
		}
	}
}
