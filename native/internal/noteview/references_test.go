package noteview

import (
	"testing"

	"canvepp/native/internal/notedoc"
	ui "canvepp/native/internal/nsview"
)

func TestReferenceDecorationAcrossRunsAndWraps(t *testing.T) {
	const body = "[[**晨间** Brief|Alias]] #计划事项\n`[[literal]]` [#网址](https://example.test)"
	doc := notedoc.Parse(body)
	cache := &Cache{}
	l := cache.Layout(doc, 45, layoutTestStyle(), nil, layoutTestWidth)
	wantWiki := ReferenceDestination(ReferenceWiki, "晨间 Brief")
	wantTag := ReferenceDestination(ReferenceTag, "#计划事项")
	wikiRows, tags := 0, 0
	for i, block := range l.blocks {
		for j, row := range block.rows {
			wikiInRow := false
			for _, part := range row.fragments {
				hit := l.LinkAt(ui.Point{X: part.x + part.width/2, Y: block.rowY(j) + 1})
				switch hit {
				case wantWiki:
					wikiInRow = true
				case wantTag:
					tags++
				case "", "https://example.test":
				default:
					t.Fatalf("unexpected reference in block %d: %q", i, hit)
				}
			}
			if wikiInRow {
				wikiRows++
			}
		}
	}
	if wikiRows < 2 || tags == 0 || doc.Markdown() != notedoc.Parse(body).Markdown() {
		t.Fatalf("wiki rows %d, tag fragments %d, doc %q", wikiRows, tags, doc.Markdown())
	}
}

func TestEditorReferenceClickOnlyWithModifierWhileEditing(t *testing.T) {
	const body = "[[目标#章节]]"
	var opened string
	e := editorForTest(EditorOptions{Markdown: body, OnOpenLink: func(link string) { opened = link }})
	editorLayout(e, 260, 100)
	down := ui.InputEvent{Kind: ui.InputPointerDown, X: 8, Y: 5}
	e.pointer(down)
	if opened != "" {
		t.Fatal("ordinary edit click followed wiki")
	}
	down.Mods = ui.Cmd
	e.pointer(down)
	if opened != ReferenceDestination(ReferenceWiki, "目标") || e.Markdown() != notedoc.Parse(body).Markdown() {
		t.Fatalf("opened %q with body %q", opened, e.Markdown())
	}
}
