package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"time"
)

type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}
type Viewport struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Zoom float64 `json:"zoom"`
}
type Params struct {
	Size    string `json:"size"`
	Quality string `json:"quality"`
	N       int    `json:"n"`
}
type Config struct {
	Text            string `json:"text,omitempty"`
	Params          Params `json:"params"`
	PixelMode       string `json:"pixelMode,omitempty"` // "auto" follows inputs, "manual" keeps the saved target.
	Note            string `json:"note,omitempty"`
	CreationStarted bool   `json:"creationStarted,omitempty"`
}

const (
	imageNodeKind = "image"
	textNodeKind  = "text"
	noteNodeKind  = "note"
)

type Node struct {
	PositionLocked bool            `json:"positionLocked,omitempty"`
	Adobe          *adobePlacement `json:"adobeLayer,omitempty"`
	ID             string          `json:"id"`
	ProjectID      string          `json:"projectId"`
	Kind           string          `json:"kind"`
	Name           string          `json:"name"`
	Position       Point           `json:"position"`
	TextSize       Point           `json:"textSize,omitzero"`
	NoteID         string          `json:"noteId,omitempty"`
	NoteColor      string          `json:"noteColor,omitempty"`
	NoteSize       Point           `json:"noteSize,omitzero"`
	LegacyNoteID   string          `json:"legacyNoteId,omitempty"`
	CanvasScale    float64         `json:"canvasScale,omitempty"` // Preserve 0.6.3 backup data when saving an existing canvas.
	ConfigVersion  int             `json:"configVersion"`
	Config         Config          `json:"config"`
	Asset          string          `json:"selectedAssetVersionId,omitempty"`
	Stale          bool            `json:"stale"`
}

// Canvases imported from earlier versions keep kinds such as "generate" for
// picture cards, so every node that holds no text is a picture.
func (n Node) isImage() bool   { return !n.holdsText() }
func (n Node) isText() bool    { return n.Kind == textNodeKind }
func (n Node) isNote() bool    { return n.Kind == noteNodeKind }
func (n Node) holdsText() bool { return n.isText() || n.isNote() }

type Edge struct {
	ID         string `json:"id"`
	Source     string `json:"sourceNodeId"`
	SourcePort string `json:"sourcePort"`
	Target     string `json:"targetNodeId"`
	TargetPort string `json:"targetPort"`
}
type Graph struct {
	Nodes []Node   `json:"nodes"`
	Edges []Edge   `json:"edges"`
	View  Viewport `json:"viewport"`
}
type Project struct {
	LayoutLocked   bool        `json:"layoutLocked,omitempty"`
	AdobeBoard     *adobeBoard `json:"adobeBoard,omitempty"`
	Pinned         bool        `json:"pinned,omitempty"`
	DeletedAt      string      `json:"deletedAt,omitempty"`
	ID             string      `json:"id"`
	Name           string      `json:"name"`
	SchemaVersion  int         `json:"schemaVersion"`
	Revision       int         `json:"graphRevision"`
	LayoutRevision int         `json:"layoutRevision"`
	CreatedAt      string      `json:"createdAt"`
	UpdatedAt      string      `json:"updatedAt"`
	Graph          Graph       `json:"graph"`
}

const canvasNodeLimit = 500

func (p *Project) nodeLimit() int {
	if p.AdobeBoard != nil {
		return max(canvasNodeLimit, p.AdobeBoard.LayerCount)
	}
	return canvasNodeLimit
}

type Asset struct {
	ID         string   `json:"id"`
	ProjectID  string   `json:"projectId"`
	AssetID    string   `json:"assetId"`
	SHA        string   `json:"sha256"`
	Mime       string   `json:"mime"`
	Width      int      `json:"width"`
	Height     int      `json:"height"`
	Bytes      int64    `json:"byteSize"`
	CreatedAt  string   `json:"createdAt"`
	Name       string   `json:"name"`
	Parents    []string `json:"parentVersionIds"`
	RunID      string   `json:"runId,omitempty"`
	NodeID     string   `json:"nodeId,omitempty"`
	Source     string   `json:"source"`
	SourceURL  string   `json:"sourceUrl,omitempty"`
	ExternalID string   `json:"externalId,omitempty"`
	Favorite   bool     `json:"favorite,omitempty"`
	Assessment string   `json:"assessment,omitempty"`
	File       string   `json:"-"`
}
type Trash struct {
	ID        string   `json:"id"`
	ProjectID string   `json:"projectId"`
	Node      Node     `json:"node"`
	Edges     []Edge   `json:"edges"`
	Assets    []string `json:"assetVersionIds"`
	Display   string   `json:"displayAssetVersionId,omitempty"`
	DeletedAt string   `json:"deletedAt"`
}
type Rect struct{ X, Y, W, H float64 }

func (r Rect) Contains(p Point) bool {
	return p.X >= r.X && p.Y >= r.Y && p.X <= r.X+r.W && p.Y <= r.Y+r.H
}
func (r Rect) Intersects(b Rect) bool {
	return r.X <= b.X+b.W && r.X+r.W >= b.X && r.Y <= b.Y+b.H && r.Y+r.H >= b.Y
}
func uuid() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	s := hex.EncodeToString(b[:])
	return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:]
}
func timestamp() string { return time.Now().UTC().Format(time.RFC3339Nano) }
func defaults() Params  { return Params{Size: "1024x1024", Quality: "high", N: 1} }
func newNode(project string, at Point) Node {
	return Node{ID: uuid(), ProjectID: project, Kind: imageNodeKind, Name: "新建图片", Position: at, ConfigVersion: 1, Config: Config{Params: defaults()}}
}
func cloneGraph(g Graph) Graph {
	g.Nodes = slices.Clone(g.Nodes)
	g.Edges = slices.Clone(g.Edges)
	return g
}
func nodeRect(n Node, assets map[string]Asset) Rect {
	if n.isNote() {
		w, h := n.NoteSize.X, n.NoteSize.Y
		if w <= 0 {
			w = defaultNoteWidth
		}
		if h <= 0 {
			h = defaultNoteHeight
		}
		return Rect{n.Position.X, n.Position.Y, w, h}
	}
	if n.isText() {
		return Rect{n.Position.X, n.Position.Y, max(36, n.TextSize.X), max(34, n.TextSize.Y)}
	}
	if layer := n.Adobe; layer != nil && layer.W > 0 && layer.H > 0 {
		return Rect{n.Position.X, n.Position.Y, layer.W, layer.H}
	}
	w, h := 240.0, 200.0
	if a, ok := assets[n.Asset]; ok && a.Width > 0 && a.Height > 0 {
		h = w * float64(a.Height) / float64(a.Width)
		if h > 420 {
			w *= 420 / h
			h = 420
		}
	}
	return Rect{n.Position.X, n.Position.Y, w, h}
}

type nodeDelta struct{ Before, After *Node }
type command struct {
	Note                     *NoteDelta
	CanvasLock               *bool
	Nodes                    []nodeDelta
	AddedEdges, RemovedEdges []Edge
	Label                    string
	GenerationCount          int
}
type Editor struct {
	store            *Store
	noteChanged      func(string)
	noteHistoryError func(error)
	Project          Project
	Assets           map[string]Asset
	Trash            []Trash
	Selection        map[string]bool
	selectionOrder   []string
	onSelection      func()
	View             Viewport
	undo, redo       []command
	nudgeKey         string
	index            map[string]int
	drag             map[string]Point
	textLayouts      canvasTextLayouts
	textSearch       canvasTextSearch
	noteLayouts      map[string]*canvasNoteLayout
	notePaintOps     int
	noteResize       canvasNoteResize
	OnChange         func()
	dirty            bool
	saveError        string
	retryingSave     bool
	Events           []Operation
	Purged           map[string]bool
	saveChanges      canvasSaveChanges
}

func newEditor(p Project, assets []Asset, trash []Trash) *Editor {
	e := &Editor{Project: p, Assets: map[string]Asset{}, Trash: trash, Selection: map[string]bool{}, View: p.Graph.View}
	if e.View.Zoom <= 0 {
		e.View = Viewport{X: 48, Y: 48, Zoom: 1}
	}
	for _, a := range assets {
		e.Assets[a.ID] = a
	}
	e.reindex()
	return e
}
func (e *Editor) reindex() {
	e.rebuildNodeIndex()
	e.textLayouts.reindexed = true
	for id := range e.noteLayouts {
		if n := e.Node(id); n == nil || !n.isNote() {
			delete(e.noteLayouts, id)
		}
	}
}
func (e *Editor) rebuildNodeIndex() {
	e.index = make(map[string]int, len(e.Project.Graph.Nodes))
	for i, n := range e.Project.Graph.Nodes {
		e.index[n.ID] = i
	}
}
func (e *Editor) Node(id string) *Node {
	if i, ok := e.index[id]; ok {
		return &e.Project.Graph.Nodes[i]
	}
	return nil
}
func (e *Editor) World(p Point) Point {
	return Point{(p.X - e.View.X) / e.View.Zoom, (p.Y - e.View.Y) / e.View.Zoom}
}
func (e *Editor) Hit(p Point) string {
	for i := len(e.Project.Graph.Nodes) - 1; i >= 0; i-- {
		n := e.Project.Graph.Nodes[i]
		if e.visible(n) && nodeRect(n, e.Assets).Contains(p) {
			return n.ID
		}
	}
	return ""
}
func (e *Editor) ZoomAt(p Point, factor float64) {
	world := e.World(p)
	if factor <= 0 || math.IsNaN(factor) || math.IsInf(factor, 0) {
		return
	}
	e.View.Zoom = math.Max(.05, math.Min(4, e.View.Zoom*factor))
	e.View.X = p.X - world.X*e.View.Zoom
	e.View.Y = p.Y - world.Y*e.View.Zoom
}
func (e *Editor) Fit(w, h float64) {
	if len(e.Project.Graph.Nodes) == 0 {
		e.View = Viewport{X: 48, Y: 48, Zoom: 1}
		return
	}
	l, t, r, b := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	if board := e.Project.AdobeBoard; board != nil && board.Width > 0 && board.Height > 0 {
		l, t, r, b = 0, 0, board.Width, board.Height
	}
	for _, n := range e.Project.Graph.Nodes {
		if !e.visible(n) {
			continue
		}
		q := nodeRect(n, e.Assets)
		l = math.Min(l, q.X)
		t = math.Min(t, q.Y)
		r = math.Max(r, q.X+q.W)
		b = math.Max(b, q.Y+q.H)
	}
	if math.IsInf(l, 1) {
		e.View = Viewport{X: 48, Y: 48, Zoom: 1}
		return
	}
	z := math.Max(.05, math.Min(1, math.Min((w-96)/(r-l), (h-96)/(b-t))))
	e.View = Viewport{(w-(r-l)*z)/2 - l*z, (h-(b-t)*z)/2 - t*z, z}
}
func (e *Editor) SelectRect(r Rect, add bool) {
	var ids []string
	for _, n := range e.Project.Graph.Nodes {
		if e.visible(n) && r.Intersects(nodeRect(n, e.Assets)) {
			ids = append(ids, n.ID)
		}
	}
	e.selectNodes(add, ids...)
}

func (e *Editor) selectNodes(add bool, ids ...string) {
	changed := false
	if !add {
		changed = len(e.Selection) > 0
		clear(e.Selection)
		e.selectionOrder = e.selectionOrder[:0]
	}
	for _, id := range ids {
		if !e.Selection[id] {
			e.Selection[id] = true
			e.selectionOrder = append(e.selectionOrder, id)
			changed = true
		}
	}
	if changed && e.onSelection != nil {
		e.onSelection()
	}
}

func (e *Editor) deselectNode(id string) {
	if !e.Selection[id] {
		return
	}
	delete(e.Selection, id)
	e.selectionOrder = slices.DeleteFunc(e.selectionOrder, func(selected string) bool { return selected == id })
	if e.onSelection != nil {
		e.onSelection()
	}
}

func (e *Editor) selectAllNodes() {
	ids := make([]string, 0, len(e.Project.Graph.Nodes))
	for _, n := range e.Project.Graph.Nodes {
		ids = append(ids, n.ID)
	}
	e.selectNodes(true, ids...)
}
func (e *Editor) Selected() []Node {
	out := make([]Node, 0, len(e.Selection))
	for _, n := range e.Project.Graph.Nodes {
		if e.Selection[n.ID] && e.visible(n) {
			out = append(out, n)
		}
	}
	return out
}

func (e *Editor) selectedImages() []Node {
	return slices.DeleteFunc(e.Selected(), func(n Node) bool { return !n.isImage() })
}

func (p *Project) imageNodeCount() int {
	count := 0
	for _, n := range p.Graph.Nodes {
		if n.isImage() {
			count++
		}
	}
	return count
}

type nodeCounts struct {
	total, images, texts, notes int
}

func (c *nodeCounts) add(n Node) {
	c.total++
	switch {
	case n.isImage():
		c.images++
	case n.isText():
		c.texts++
	case n.isNote():
		c.notes++
	}
}

func countNodes(nodes []Node) nodeCounts {
	var counts nodeCounts
	for _, n := range nodes {
		counts.add(n)
	}
	return counts
}

func nodeQuantity(counts nodeCounts) string {
	switch {
	case counts.images == counts.total:
		return fmt.Sprintf("%d 张图片", counts.total)
	case counts.texts == counts.total:
		return fmt.Sprintf("%d 段文字", counts.total)
	case counts.notes == counts.total:
		return fmt.Sprintf("%d 张便签", counts.total)
	default:
		return fmt.Sprintf("%d 项内容", counts.total)
	}
}
func (e *Editor) changed() {
	e.dirty = true
	e.Project.Revision++
	e.Project.UpdatedAt = timestamp()
	if e.OnChange != nil {
		e.OnChange()
	}
}
func (e *Editor) Do(c command) {
	e.apply(c, true)
	e.recordCommand(c, "")
	e.pushUndo(c)
	e.redo = nil
	e.changed()
}

const undoLimit = 100

func (e *Editor) pushUndo(c command) {
	e.nudgeKey = ""
	if len(e.undo) == undoLimit {
		copy(e.undo, e.undo[1:])
		e.undo[len(e.undo)-1] = c
		return
	}
	e.undo = append(e.undo, c)
}

func (e *Editor) Undo() {
	e.nudgeKey = ""
	if len(e.drag) > 0 {
		e.EndDrag()
	}
	if len(e.undo) == 0 {
		return
	}
	c := e.undo[len(e.undo)-1]
	applied, err := e.replayNoteDelta(c, false)
	if err != nil && !errors.Is(err, errNoteConflict) {
		return
	}
	e.undo[len(e.undo)-1] = command{}
	e.undo = e.undo[:len(e.undo)-1]
	e.apply(c, false)
	if applied {
		e.recordCommand(c, "undo")
	}
	e.redo = append(e.redo, c)
	e.changed()
}
func (e *Editor) Redo() {
	e.nudgeKey = ""
	if len(e.drag) > 0 {
		e.EndDrag()
	}
	if len(e.redo) == 0 {
		return
	}
	c := e.redo[len(e.redo)-1]
	applied, err := e.replayNoteDelta(c, true)
	if err != nil && !errors.Is(err, errNoteConflict) {
		return
	}
	e.redo[len(e.redo)-1] = command{}
	e.redo = e.redo[:len(e.redo)-1]
	e.apply(c, true)
	if applied {
		e.recordCommand(c, "redo")
	}
	e.pushUndo(c)
	e.changed()
}

// Apply only fields changed by the command, preserving independently returned images.
func mergeNode(cur *Node, from, to Node) {
	if from.PositionLocked != to.PositionLocked {
		cur.PositionLocked = to.PositionLocked
	}
	if from.CanvasScale != to.CanvasScale {
		cur.CanvasScale = to.CanvasScale
	}
	if from.Position != to.Position {
		cur.Position = to.Position
	}
	if from.TextSize != to.TextSize {
		cur.TextSize = to.TextSize
	}
	if from.NoteColor != to.NoteColor {
		cur.NoteColor = to.NoteColor
	}
	if from.NoteSize != to.NoteSize {
		cur.NoteSize = to.NoteSize
	}
	if from.Config != to.Config {
		cur.Config = to.Config
		cur.ConfigVersion++
	}
	if from.Asset != to.Asset {
		cur.Asset = to.Asset
	}
	if from.Name != to.Name {
		cur.Name = to.Name
	}
	if from.Stale != to.Stale {
		cur.Stale = to.Stale
	}
}
func (e *Editor) apply(c command, forward bool) {
	if c.CanvasLock != nil {
		e.Project.LayoutLocked = *c.CanvasLock == forward
	}
	for _, d := range c.Nodes {
		from, to := d.Before, d.After
		if (from != nil && e.Purged[from.ID]) || (to != nil && (e.Purged[to.ID] || e.noteWasPurged(*to))) {
			continue
		}
		if !forward {
			from, to = to, from
		}
		if to == nil {
			if current := e.Node(from.ID); current != nil {
				n := *current
				edges := []Edge{}
				for _, edge := range e.Project.Graph.Edges {
					if edge.Source == n.ID || edge.Target == n.ID {
						edges = append(edges, edge)
					}
				}
				ids := []string{}
				for _, a := range e.Assets {
					if a.NodeID == n.ID || a.ID == n.Asset {
						ids = append(ids, a.ID)
					}
				}
				e.addTrash(Trash{uuid(), e.Project.ID, n, edges, ids, n.Asset, timestamp()})
				e.Project.Graph.Nodes = slices.DeleteFunc(e.Project.Graph.Nodes, func(n Node) bool { return n.ID == from.ID })
				e.deselectNode(from.ID)
				delete(e.textLayouts.nodes, from.ID)
				delete(e.textLayouts.pending, from.ID)
				delete(e.noteLayouts, from.ID)
				e.rebuildNodeIndex()
			}
		} else if cur := e.Node(to.ID); cur != nil {
			if from != nil {
				mergeNode(cur, *from, *to)
				if cur.isText() && (from.Config.Text != to.Config.Text || from.TextSize != to.TextSize) {
					e.invalidateCanvasTextBounds(cur.ID)
				}
			}
		} else {
			restored := *to
			// A result may arrive while the card is deleted or an insertion is
			// undone. Replaying an old command must keep that returned image.
			if restored.Asset == "" {
				for i := len(e.Trash) - 1; i >= 0; i-- {
					if e.Trash[i].Node.ID == restored.ID && e.Trash[i].Node.Asset != "" {
						restored.Asset = e.Trash[i].Node.Asset
						break
					}
				}
			}
			e.Project.Graph.Nodes = append(e.Project.Graph.Nodes, restored)
			e.rebuildNodeIndex()
			if restored.isText() {
				e.invalidateCanvasTextBounds(restored.ID)
			}
		}
	}
	remove, add := c.RemovedEdges, c.AddedEdges
	if !forward {
		remove, add = add, remove
	}
	for _, edge := range remove {
		e.Project.Graph.Edges = slices.DeleteFunc(e.Project.Graph.Edges, func(x Edge) bool { return x.ID == edge.ID })
	}
	for _, edge := range add {
		if e.Node(edge.Source) != nil && e.Node(edge.Target) != nil && !slices.ContainsFunc(e.Project.Graph.Edges, func(x Edge) bool { return x.ID == edge.ID }) {
			e.Project.Graph.Edges = append(e.Project.Graph.Edges, edge)
		}
	}
	e.Project.Graph.Edges = slices.DeleteFunc(e.Project.Graph.Edges, func(x Edge) bool { return e.Node(x.Source) == nil || e.Node(x.Target) == nil })
}
func (e *Editor) addTrash(t Trash) {
	e.Trash = append(e.Trash, t)
	e.trackTrash(t)
}

func (e *Editor) trackTrash(t Trash) {
	// A late result can append another asset to this trash entry during a save.
	t.Assets = slices.Clone(t.Assets)
	c := &e.saveChanges
	c.mu.Lock()
	c.trash = append(c.trash, t)
	c.mu.Unlock()
}

func (e *Editor) Add(nodes []Node, edges []Edge) error { return e.AddNamed(nodes, edges, "新建") }
func (e *Editor) AddNamed(nodes []Node, edges []Edge, label string) error {
	return e.addNamed(nodes, edges, label, true)
}

// addNamed inserts nodes and edges; selectNew controls whether the new nodes
// replace the selection, so off-screen callers can leave the user's selection
// alone.
func (e *Editor) addNamed(nodes []Node, edges []Edge, label string, selectNew bool) error {
	return e.addNoteCards(nodes, edges, label, selectNew, nil)
}

func (e *Editor) addNoteCards(nodes []Node, edges []Edge, label string, selectNew bool, copies map[string]NoteContent) error {
	for _, n := range nodes {
		if n.isNote() && len(e.Project.Graph.Nodes)+len(nodes) > canvasNodeLimit {
			return errNoteCanvasFull
		}
	}
	nodes, err := e.prepareNoteCards(nodes, copies)
	if err != nil {
		return err
	}
	c := command{Label: label, AddedEdges: edges}
	for _, n := range nodes {
		if n.isNote() && n.NoteID == "" {
			if err := n.setNoteBody(n.Config.Text); err != nil {
				return err
			}
			n.NoteColor = noteSwatch(n.NoteColor).Name
		}
		c.Nodes = append(c.Nodes, nodeDelta{After: &n})
	}
	e.Do(c)
	if selectNew {
		ids := make([]string, 0, len(c.Nodes))
		for _, d := range c.Nodes {
			ids = append(ids, d.After.ID)
		}
		e.selectNodes(false, ids...)
	}
	return nil
}
func (e *Editor) Delete() { e.deleteNodes(e.Selected()) }
func (e *Editor) deleteNodes(nodes []Node) {
	if len(nodes) == 0 {
		return
	}
	c := command{Label: "删除"}
	removed := make(map[string]bool, len(nodes))
	for _, n := range nodes {
		n := n
		removed[n.ID] = true
		c.Nodes = append(c.Nodes, nodeDelta{Before: &n})
	}
	for _, edge := range e.Project.Graph.Edges {
		if removed[edge.Source] || removed[edge.Target] {
			c.RemovedEdges = append(c.RemovedEdges, edge)
		}
	}
	e.Do(c)
}
func (e *Editor) Edit(n Node) error {
	old := e.Node(n.ID)
	if old == nil {
		return nil
	}
	label := "修改图片"
	switch {
	case n.isNote():
		if n.NoteID != "" && e.store != nil {
			return e.editNoteCard(*old, n)
		}
		if err := n.setNoteBody(n.Config.Text); err != nil {
			return err
		}
		n.NoteColor = noteSwatch(n.NoteColor).Name
		label = "修改便签"
	case n.isText():
		label = "修改文字"
	}
	if reflect.DeepEqual(*old, n) {
		return nil
	}
	before := *old
	e.Do(command{Label: label, Nodes: []nodeDelta{{&before, &n}}})
	return nil
}
func (e *Editor) BeginDrag() {
	e.drag = map[string]Point{}
	for id := range e.Selection {
		if n := e.Node(id); n != nil && !e.positionLocked(n) {
			e.drag[id] = n.Position
		}
	}
}
func (e *Editor) positionLocked(n *Node) bool {
	return e.Project.LayoutLocked || n.PositionLocked
}
func (e *Editor) toggleCanvasLock() {
	e.EndDrag()
	locked := !e.Project.LayoutLocked
	e.Do(command{Label: "画布布局锁", CanvasLock: &locked})
}
func (e *Editor) toggleNodeLock(id string) {
	if n := e.Node(id); n != nil && !e.Project.LayoutLocked {
		e.EndDrag()
		updated := *n
		updated.PositionLocked = !n.PositionLocked
		e.Edit(updated)
	}
}
func (e *Editor) MoveDrag(dx, dy float64) {
	for id, p := range e.drag {
		if n := e.Node(id); n != nil {
			n.Position = Point{p.X + dx, p.Y + dy}
		}
	}
}
func (e *Editor) EndDrag() {
	e.finishDrag("", false)
}

func (e *Editor) nudgeSelection(key string, repeat bool, dx, dy float64) {
	if e.drag != nil {
		return
	}
	e.BeginDrag()
	e.MoveDrag(dx, dy)
	e.finishDrag(key, repeat)
}

func (e *Editor) finishDrag(key string, repeat bool) {
	positions := e.drag
	e.drag = nil
	previousKey := e.nudgeKey
	e.nudgeKey = ""
	if repeat && key == previousKey && e.extendNudge(positions) {
		e.nudgeKey = key
		e.changed()
		return
	}
	c := command{Label: "移动"}
	for id, p := range positions {
		if n := e.Node(id); n != nil && n.Position != p {
			before, after := *n, *n
			before.Position = p
			c.Nodes = append(c.Nodes, nodeDelta{&before, &after})
		}
	}
	if len(c.Nodes) > 0 {
		e.pushUndo(c)
		e.nudgeKey = key
		e.redo = nil
		e.changed()
	}
}

func (e *Editor) extendNudge(positions map[string]Point) bool {
	if len(e.undo) == 0 {
		return false
	}
	last := &e.undo[len(e.undo)-1]
	if len(last.Nodes) != len(positions) {
		return false
	}
	for _, d := range last.Nodes {
		if p, ok := positions[d.After.ID]; !ok || p != d.After.Position {
			return false
		}
	}
	for _, d := range last.Nodes {
		d.After.Position = e.Node(d.After.ID).Position
	}
	return true
}
func (e *Editor) Restore(id string) error {
	var selected *Trash
	for i := len(e.Trash) - 1; i >= 0; i-- {
		if e.Trash[i].ID == id {
			selected = &e.Trash[i]
			break
		}
	}
	if selected == nil || e.Node(selected.Node.ID) != nil {
		return nil
	}
	n := selected.Node
	if n.Asset == "" {
		n.Asset = selected.Display
	}
	edges := []Edge{}
	for _, t := range e.Trash {
		for _, edge := range t.Edges {
			if (edge.Source == n.ID || e.Node(edge.Source) != nil) && (edge.Target == n.ID || e.Node(edge.Target) != nil) {
				edges = append(edges, edge)
			}
		}
	}
	return e.AddNamed([]Node{n}, edges, "恢复")
}

type Clipboard struct {
	Format    string                 `json:"format"`
	ProjectID string                 `json:"projectId"`
	Nodes     []Node                 `json:"nodes"`
	Edges     []Edge                 `json:"edges"`
	Notes     map[string]NoteContent `json:"notes,omitempty"`
}

func (e *Editor) Copy() Clipboard {
	clip := Clipboard{Format: "CANVEPP_NATIVE_V1", ProjectID: e.Project.ID, Nodes: e.Selected()}
	selected := make(map[string]bool, len(clip.Nodes))
	for i, n := range clip.Nodes {
		if n.Adobe != nil {
			adobeCopy := *n.Adobe
			clip.Nodes[i].Adobe = &adobeCopy
		}
		selected[n.ID] = true
		if n.isNote() && n.NoteID != "" && e.store != nil {
			if note, err := e.store.Note(n.NoteID); err == nil {
				if clip.Notes == nil {
					clip.Notes = make(map[string]NoteContent)
				}
				clip.Notes[n.ID] = note.Content()
				clip.Nodes[i] = e.resolvedNote(clip.Nodes[i])
			}
		}
	}
	for _, edge := range e.Project.Graph.Edges {
		if selected[edge.Source] && selected[edge.Target] {
			clip.Edges = append(clip.Edges, edge)
		}
	}
	return clip
}
func (e *Editor) Paste(clip Clipboard, at Point) error {
	if clip.Format != "CANVEPP_NATIVE_V1" || clip.ProjectID != e.Project.ID || len(clip.Nodes) == 0 || len(e.Project.Graph.Nodes)+len(clip.Nodes) > e.Project.nodeLimit() {
		return fmt.Errorf("无法粘贴该画布内容")
	}
	ids := map[string]string{}
	left, top := math.Inf(1), math.Inf(1)
	for _, n := range clip.Nodes {
		if n.ID == "" || ids[n.ID] != "" || math.IsNaN(n.Position.X) || math.IsInf(n.Position.X, 0) || math.IsNaN(n.Position.Y) || math.IsInf(n.Position.Y, 0) {
			return fmt.Errorf("无效卡片")
		}
		if n.Asset != "" {
			if _, ok := e.Assets[n.Asset]; !ok {
				return fmt.Errorf("原图已不可用")
			}
		}
		ids[n.ID] = uuid()
		left = math.Min(left, n.Position.X)
		top = math.Min(top, n.Position.Y)
	}
	nodes := slices.Clone(clip.Nodes)
	copies := make(map[string]NoteContent, len(clip.Notes))
	for i := range nodes {
		if nodes[i].Adobe != nil {
			adobeCopy := *nodes[i].Adobe
			nodes[i].Adobe = &adobeCopy
		}
		if nodes[i].isNote() {
			content, ok := clip.Notes[nodes[i].ID]
			if !ok {
				content = noteFromLegacyNode(nodes[i], "").Content()
			}
			copies[ids[nodes[i].ID]] = content
			if err := validateNoteBody(content.Body); err != nil {
				return err
			}
		}
		nodes[i].ID = ids[nodes[i].ID]
		nodes[i].ProjectID = e.Project.ID
		nodes[i].Position = Point{at.X + nodes[i].Position.X - left, at.Y + nodes[i].Position.Y - top}
	}
	edges := []Edge{}
	for _, edge := range clip.Edges {
		if ids[edge.Source] == "" || ids[edge.Target] == "" {
			return fmt.Errorf("无效连线")
		}
		edge.ID = uuid()
		edge.Source = ids[edge.Source]
		edge.Target = ids[edge.Target]
		edges = append(edges, edge)
	}
	return e.addNoteCards(nodes, edges, "粘贴", true, copies)
}
func encode(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
