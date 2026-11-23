package main

import (
	"reflect"
	"testing"
)

func galleryFixture() *desktop {
	a := testDesktop()
	for _, e := range a.editors {
		e.Assets = map[string]Asset{}
	}
	p := Project{ID: "second", Name: "旅行画布", Graph: Graph{Nodes: []Node{{ID: "photo", ProjectID: "second", Name: "同名", Asset: "second-a", Config: Config{Text: "海边夕阳"}}}}}
	a.editors[p.ID] = newEditor(p, nil, nil)
	a.order = append(a.order, p.ID)
	for i, id := range a.order {
		e := a.editors[id]
		node := e.Project.Graph.Nodes[0].ID
		x := Asset{ID: id + "-a", ProjectID: id, Name: "同名.png", NodeID: node, CreatedAt: "2026-11-06T01:00:00Z", Width: 1024, Height: 1024, SHA: id}
		if i == 1 {
			x.CreatedAt = "2026-11-06T01:00:00.100Z"
		}
		e.Assets[x.ID] = x
		e.Node(node).Asset = x.ID
	}
	a.left = "历史"
	return a
}

func TestGalleryCrossCanvasSearchGroupsAndChronologicalSorting(t *testing.T) {
	a := galleryFixture()
	items := a.libraryItems()
	if len(items) != 2 || items[0].projectID != "second" {
		t.Fatal("newest first with fractional timestamp", items)
	}
	a.gallerySort = 1
	if a.libraryItems()[0].projectID == "second" {
		t.Fatal("oldest first failed")
	}
	a.galleryQuery = "海边夕阳"
	if got := a.libraryItems(); len(got) != 1 || got[0].projectID != "second" {
		t.Fatal("cross-project prompt search", got)
	}
	a.galleryQuery = "旅行"
	if len(a.libraryItems()) != 1 {
		t.Fatal("canvas name search")
	}
	a.galleryQuery = "同名"
	a.galleryGrouping = 1
	a.libraryItems()
	if len(a.libraryGroups) != 2 {
		t.Fatal("same name merged owners")
	}
	a.selectLibraryGroup("second")
	if got := a.visibleLibraryItems(); len(got) != 1 || got[0].projectID != "second" {
		t.Fatal("canvas group failed")
	}
	a.galleryQuery = "no matches"
	if len(a.visibleLibraryItems()) != 0 {
		t.Fatal("empty search retained stale results")
	}
}

func TestGalleryReturnNeverAdoptsOrDuplicatesHistoricalVersion(t *testing.T) {
	a := galleryFixture()
	e := a.editors["second"]
	current := e.Assets["second-a"]
	old := current
	old.ID = "old"
	e.Assets[old.ID] = old
	before := cloneGraph(e.Project.Graph)
	rev := e.Project.Revision
	a.canvasW, a.canvasH = 1100, 800
	a.returnToAsset(libraryEntry{projectID: "second", asset: &old})
	a.focusCanvasNode()
	if a.editor != e || a.left != "画布" || !e.Selection["photo"] || e.View.Zoom <= 0 {
		t.Fatal("source not focused")
	}
	if !reflect.DeepEqual(before, e.Project.Graph) || rev != e.Project.Revision {
		t.Fatal("history navigation changed content")
	}
	e.Delete()
	a.left = "历史"
	before = cloneGraph(e.Project.Graph)
	rev = e.Project.Revision
	a.returnToAsset(libraryEntry{projectID: "second", asset: &current})
	if len(e.Selection) != 0 || !reflect.DeepEqual(before, e.Project.Graph) || rev != e.Project.Revision {
		t.Fatal("deleted source automatically restored")
	}
	a.left = "历史"
	if len(a.libraryItems()) != 3 {
		t.Fatal("deleted image disappeared from gallery")
	}
}

func TestGalleryTrashRestoresOtherCanvasWithContent(t *testing.T) {
	a := galleryFixture()
	e := a.editors["second"]
	e.Add([]Node{{ID: "target", ProjectID: "second", Config: Config{Text: "关联图"}}}, []Edge{{ID: "edge", Source: "photo", Target: "target"}})
	clear(e.Selection)
	e.Selection["photo"] = true
	e.Delete()
	a.left = "回收站"
	items := a.libraryItems()
	if len(items) != 1 || items[0].projectID != "second" || items[0].asset == nil {
		t.Fatal("cross-canvas trash missing", items)
	}
	a.restoreGalleryItem(items[0])
	if n := e.Node("photo"); n == nil || n.Asset != "second-a" || n.Config.Text != "海边夕阳" || len(e.Project.Graph.Edges) != 1 {
		t.Fatal("restoration lost content or edges")
	}
	if len(a.libraryItems()) != 0 {
		t.Fatal("restored entry still in trash")
	}
	e.Undo()
	if e.Node("photo") != nil || len(a.libraryItems()) != 1 {
		t.Fatal("restore undo broken")
	}
}
