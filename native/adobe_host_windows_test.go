package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Run in the logged-in Windows session after opening only the corresponding
// Canvepp QA document. A normal test run does not connect to a user's editor.
func TestAdobeSnapshotFromWindowsHost(t *testing.T) {
	host := os.Getenv("CANVEPP_TEST_ADOBE_HOST")
	if host == "" {
		t.Skip("set CANVEPP_TEST_ADOBE_HOST after opening the Canvepp QA document")
	}
	var source, name string
	var layers []string
	switch {
	case strings.EqualFold(filepath.Base(host), "Photoshop.exe"):
		source, name = "photoshop", "Canvepp-QA-Photoshop"
		layers = []string{"Blue panel", "Red sample"}
	case host == "Illustrator.Application":
		source, name = "illustrator", "Canvepp-QA-Illustrator"
		layers = []string{"Base shapes", "Foreground icon"}
	default:
		t.Fatalf("unsupported fixture host %q", filepath.Base(host))
	}
	store := testStore(t)
	a := &desktop{store: store}
	id, err := a.runAdobeCapture(host)
	if err != nil {
		t.Fatal(err)
	}
	projects, err := store.Projects()
	if err != nil || len(projects) != 1 || projects[0].ID != id {
		t.Fatalf("snapshot was not persisted in isolation: %v", err)
	}
	p := projects[0]
	if strings.TrimSuffix(p.Name, filepath.Ext(p.Name)) != name || p.AdobeBoard == nil ||
		p.AdobeBoard.Width != 320 || p.AdobeBoard.Height != 180 || len(p.Graph.Nodes) != 2 {
		t.Fatalf("unexpected fixture document or canvas geometry: %q %+v (%d nodes)", p.Name, p.AdobeBoard, len(p.Graph.Nodes))
	}
	var got []string
	for _, n := range p.Graph.Nodes {
		got = append(got, n.Name)
		if n.Adobe == nil || n.Adobe.W <= 0 || n.Adobe.H <= 0 || n.Asset == "" {
			t.Fatalf("missing rendered layer or placement: %q", n.Name)
		}
	}
	if !slices.Equal(layers, got) {
		t.Fatalf("layer order got %v, want %v", got, layers)
	}
	assets, err := store.Assets(id)
	if err != nil || len(assets) != 3 {
		t.Fatalf("expected two layers and one composite: %d assets, %v", len(assets), err)
	}
	for _, asset := range assets {
		if asset.Source != source {
			t.Fatal("snapshot lost its Adobe source")
		}
		if _, err := store.AssetPath(asset); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("%s · 320 × 180 · %v · %d persisted assets", source, got, len(assets))
}
