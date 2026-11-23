package main

import (
	ui "canvepp/native/internal/nsview"
	"math"
	"testing"
)

func TestOverviewPreservesExtremeImageRatios(t *testing.T) {
	var images []libraryEntry
	for _, size := range [][2]int{{4800, 800}, {640, 3840}, {429, 625}, {32, 32}, {640, 640}, {4800, 400}, {96, 96}} {
		images = append(images, libraryEntry{asset: &Asset{Width: size[0], Height: size[1]}})
	}
	for _, width := range []float32{217, 820, 1530} {
		rows, _ := justifiedPictureRows(images, width)
		shown := 0
		for _, row := range rows {
			edge := -overviewGap
			for _, tile := range row.tiles {
				asset := tile.entry.asset
				if math.Abs(float64(tile.x-edge-overviewGap)) > .002 || tile.x+tile.width > width+.002 {
					t.Fatalf("overlap or overflow at %v: %#v", width, tile)
				}
				edge = tile.x + tile.width
				box := pictureThumbnailRect(ui.Rect{W: tile.width, H: row.height}, asset)
				if math.Abs(float64(box.W/box.H-galleryPictureRatio(asset))) > .001 {
					t.Fatal("photo stretched", box, asset)
				}
				if galleryPictureRatio(asset) >= 5 && (tile.width != width || len(row.tiles) != 1) {
					t.Fatal("panorama should span the row")
				}
				if asset.Width == 32 && (box.W > 64 || tile.width > 76) {
					t.Fatal("small image enlarged past the cap", box, tile)
				}
				shown++
			}
		}
		if shown != len(images) {
			t.Fatal("layout dropped an image", width, shown)
		}
	}
	landscape := libraryEntry{asset: &Asset{Width: 480, Height: 320}}
	rows, _ := justifiedPictureRows([]libraryEntry{landscape, landscape, images[0], landscape, landscape}, 720)
	if len(rows) != 3 || len(rows[0].tiles) != 3 || rows[1].tiles[0].entry.asset != images[0].asset {
		t.Fatal("adjacent frames should fill the partial row before a panorama", rows)
	}
	last := rows[0].tiles[len(rows[0].tiles)-1]
	if last.x+last.width < 719.99 {
		t.Fatal("ordinary row did not reach the right edge", rows[0])
	}
}

func TestOverviewMoveRetainsSharedPhotoAndRollsBackOnStaleTarget(t *testing.T) {
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	from, to := Project{ID: "from"}, Project{ID: "to"}
	first, copy := newNode(from.ID, Point{}), newNode(from.ID, Point{300, 0})
	asset, err := s.ImportImage(tinyPNG(), from.ID, first.ID, "共享.png", "import", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	first.Asset, copy.Asset = asset.ID, asset.ID
	from.Graph.Nodes = []Node{first, copy}
	for _, p := range []Project{from, to} {
		if err := s.Save(p, nil); err != nil {
			t.Fatal(err)
		}
	}
	a, err := newDesktop(s)
	if err != nil {
		t.Fatal(err)
	}
	source, target := a.editors[from.ID], a.editors[to.ID]
	entry := libraryEntry{projectID: from.ID, asset: &asset, name: asset.Name}
	to.Revision++
	if err := s.Save(to, nil); err != nil {
		t.Fatal(err)
	}
	if err := a.moveOverviewPicture(entry, target); err == nil {
		t.Fatal("move should reject the stale target")
	}
	if source.Node(first.ID) == nil || len(target.Assets) != 0 {
		t.Fatal("failed transaction updated the in-memory gallery")
	}
	projects, err := s.Projects()
	if err != nil || len(projects) != 2 || len(projects[0].Graph.Nodes) != 2 {
		t.Fatal("failed transaction left a partially saved canvas", projects, err)
	}
	target.Project = to
	if err := a.moveOverviewPicture(entry, target); err != nil {
		t.Fatal(err)
	}
	placed := target.Project.Graph.Nodes[0]
	if source.Node(first.ID) != nil || source.Node(copy.ID).Asset != asset.ID ||
		placed.Asset == asset.ID || target.Assets[placed.Asset].File != asset.File {
		t.Fatal("transfer changed a shared placement or duplicated the file", source.Project.Graph.Nodes, placed)
	}
}

func TestOverviewArchivesOnlySelectedVersion(t *testing.T) {
	a := testDesktop()
	e := a.editor
	card := &e.Project.Graph.Nodes[0]
	previous := Asset{ID: "previous", NodeID: card.ID}
	active := Asset{ID: "active", NodeID: card.ID}
	card.Asset = active.ID
	e.Assets[previous.ID], e.Assets[active.ID] = previous, active
	a.archiveOverviewPicture(libraryEntry{projectID: e.Project.ID, asset: &active, name: "当前版本"})
	if card.Asset != previous.ID || len(e.Trash) != 1 || e.Trash[0].Display != active.ID ||
		archivedPictureVersions(e)[previous.ID] || !archivedPictureVersions(e)[active.ID] {
		t.Fatal("archiving one thumbnail touched an unrelated version")
	}
}
