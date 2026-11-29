package noteview

import (
	"image"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"canvepp/native/internal/notedoc"
	ui "canvepp/native/internal/nsview"
)

const richImageSource = "note-asset:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef.png"

func TestImageLayoutAndGeometry(t *testing.T) {
	doc := notedoc.Parse("before\n![Image](" + richImageSource + ` "w=120 align=right")` + "\nafter")
	style := layoutTestStyle()
	var content ImageContent
	resolve := ImageResolver(func(src string) ImageContent {
		if src != richImageSource {
			t.Errorf("resolve image source = %q", src)
		}
		return content
	})
	style.ResolveImage = &resolve
	var cache Cache
	pending := cache.Layout(doc, 300, style, nil, layoutTestWidth)
	if rect, ok := pending.ImageRect(1); !ok || rect != (ui.Rect{X: 180, Y: 24, W: 120, H: 90}) {
		t.Fatalf("placeholder rect = %v, %v", rect, ok)
	}
	content.Width, content.Height = 800, 400
	layout := cache.Layout(doc, 300, style, nil, layoutTestWidth)
	want := ui.Rect{X: 180, Y: 24, W: 120, H: 60}
	if rect, ok := layout.ImageRect(1); !ok || rect != want || layout.Height() != 108 {
		t.Fatalf("picture bounds = %v, %v, layout height %g", rect, ok, layout.Height())
	}
	if layout.blocks[0].blockLayout != pending.blocks[0].blockLayout ||
		layout.blocks[2].blockLayout != pending.blocks[2].blockLayout {
		t.Fatal("loading image dimensions rebuilt unchanged text blocks")
	}
	content.Bitmap = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 80, 40)))
	ready := cache.Layout(doc, 300, style, nil, layoutTestWidth)
	if ready == layout || ready.blocks[1].blockLayout != layout.blocks[1].blockLayout ||
		layout.blocks[1].bitmap != nil || ready.blocks[1].bitmap != content.Bitmap {
		t.Fatal("bitmap arrival should refresh the snapshot without reflow")
	}
	if next := cache.Layout(doc, 300, style, nil, layoutTestWidth); next != ready {
		t.Fatal("same image layout should reuse the snapshot")
	}
	if h := ready.CompleteRowsHeight(60); h != 20 {
		t.Errorf("partial image did not fit, complete rows height = %g", h)
	}
	for i, point := range []ui.Point{{X: 185, Y: 50}, {X: 292, Y: 50}} {
		caret := Caret{Pos: layoutTestPos(1, i)}
		if got := ready.HitTest(point); got != caret {
			t.Errorf("HitTest(%v) = %+v, want %+v", point, got, caret)
		}
		rect := ready.CaretRect(caret)
		if got := ready.HitTest(ui.Point{X: rect.X, Y: rect.Y + rect.H/2}); got != caret || rect.H != want.H {
			t.Errorf("round trip %+v via rect %v = %+v", caret, rect, got)
		}
	}
	sel := notedoc.Selection{Anchor: layoutTestPos(1, 0), Head: layoutTestPos(1, 1)}
	if got := ready.SelectionRects(sel); !slices.Equal(got, []ui.Rect{want}) {
		t.Errorf("image selection bounds = %v", got)
	}
	handle, ok := ready.ImageResizeHandle(1)
	if !ok || handle != (ui.Rect{X: 286, Y: 70, W: 14, H: 14}) {
		t.Fatalf("resize handle = %v, %v", handle, ok)
	}
	if i, ok := ready.ImageResizeAt(ui.Point{X: 290, Y: 80}); i != 1 || !ok {
		t.Error("handle point must hit image 1")
	}
	if i, ok := ready.ImageAt(ui.Point{X: 185, Y: 50}); i != 1 || !ok {
		t.Error("inside point must hit image 1")
	}
	if _, ok := ready.ImageAt(ui.Point{X: 150, Y: 50}); ok {
		t.Error("point outside picture must miss")
	}
	if _, ok := ready.ImageResizeAt(ui.Point{X: 290, Y: 84}); ok {
		t.Error("point in block gap must miss resize handle")
	}
	next := ready.MoveVertical(Caret{Pos: layoutTestPos(0, 0)}, 1, 295)
	if next.Pos != layoutTestPos(1, 1) || ready.MoveVertical(next, 1, 0).Pos != layoutTestPos(2, 0) {
		t.Error("picture should occupy one vertical navigation row")
	}
}

func TestImageAlignmentsAtScale(t *testing.T) {
	style := layoutTestStyle()
	style.Scale = 2
	resolve := ImageResolver(func(string) ImageContent { return ImageContent{Width: 200, Height: 100} })
	style.ResolveImage = &resolve
	for _, tc := range []struct {
		align notedoc.ImageAlign
		width int
		want  ui.Rect
	}{
		{notedoc.AlignLeft, 120, ui.Rect{W: 240, H: 120}},
		{notedoc.AlignCenter, 120, ui.Rect{X: 30, W: 240, H: 120}},
		{notedoc.AlignRight, 120, ui.Rect{X: 60, W: 240, H: 120}},
		{notedoc.AlignFull, 120, ui.Rect{W: 300, H: 150}},
		{notedoc.AlignLeft, 0, ui.Rect{W: 300, H: 150}},
	} {
		state := new(notedoc.State).InsertImage(notedoc.ImageAttrs{Src: richImageSource, Align: tc.align, Width: tc.width})
		layout := new(Cache).Layout(state.Doc, 300, style, nil, layoutTestWidth)
		if got, ok := layout.ImageRect(0); !ok || got != tc.want {
			t.Errorf("alignment %d, width %d: %v, want %v", tc.align, tc.width, got, tc.want)
		}
	}
}

func TestFileLinkWrapAndHit(t *testing.T) {
	const link = "file-ref:file_1"
	doc := notedoc.Doc{Blocks: []notedoc.Block{{Runs: []notedoc.Run{
		{Text: "ab", Link: link, Highlight: notedoc.HighlightRose},
		{Text: "cdef", Link: link, Marks: notedoc.Bold},
	}}}}
	layout := new(Cache).Layout(doc, 22, layoutTestStyle(), nil, layoutTestWidth)
	rows := layout.blocks[0].rows
	if len(rows) != 2 || rows[0].fragments[0].fileIcon != 10 ||
		rows[0].fragments[0].highlight != notedoc.HighlightRose || rows[1].fragments[0].fileIcon != 0 ||
		rows[0].fragments[0].width != 20 {
		t.Fatalf("wrapped file link geometry = %+v", rows)
	}
	for _, point := range []ui.Point{{X: 2, Y: 5}, {X: 16, Y: 5}, {X: 5, Y: 25}} {
		if id := layout.FileLinkAt(point); id != "file_1" || layout.LinkAt(point) != link {
			t.Errorf("file point %v hit %q", point, id)
		}
	}
	if id := layout.FileLinkAt(ui.Point{X: 21, Y: 5}); id != "" {
		t.Errorf("point outside filename hit %q", id)
	}
}

func TestHighlightContrast(t *testing.T) {
	for _, theme := range []*ui.Theme{ui.LightTheme(), ui.DarkTheme()} {
		colors := DefaultStyle(theme).Colors
		minimum := math.Inf(1)
		for _, background := range colors.Highlights[1:] {
			ink, fill := luminance(colors.HighlightText), luminance(background)
			ratio := (max(ink, fill) + .05) / (min(ink, fill) + .05)
			minimum = min(minimum, ratio)
			if ratio < 4.5 {
				t.Errorf("dark=%v, ink %v and background %v have contrast %.2f:1", theme.Dark, colors.HighlightText, background, ratio)
			}
		}
		t.Logf("dark=%v, minimum highlight contrast %.2f:1", theme.Dark, minimum)
	}
}

func luminance(color ui.Color) float64 {
	linear := func(c uint8) float64 {
		value := float64(c) / 255
		if value <= .04045 {
			return value / 12.92
		}
		return math.Pow((value+.055)/1.055, 2.4)
	}
	return .2126*linear(color.R) + .7152*linear(color.G) + .0722*linear(color.B)
}

func richBenchmarkDocument() notedoc.Doc {
	doc := benchmarkDocument()
	for i := range doc.Blocks {
		block := &doc.Blocks[i]
		if i%100 == 0 {
			*block = notedoc.Block{Kind: notedoc.Image, Image: &notedoc.ImageAttrs{
				Src: richImageSource, Alt: block.PlainText(), Width: 120 + i, Align: notedoc.ImageAlign(i/100) % 4,
			}}
		} else {
			block.Runs[0].Highlight = notedoc.Highlight(i%6 + 1)
			block.Runs[2].Link = "file-ref:file_layout"
		}
	}
	return doc
}

func BenchmarkRichLayout64KiB(b *testing.B) {
	doc := richBenchmarkDocument()
	style := DefaultStyle(ui.LightTheme())
	for _, incremental := range []bool{false, true} {
		name := "Initial"
		if incremental {
			name = "OneBlockChanged"
		}
		b.Run(name, func(b *testing.B) {
			var cache Cache
			run := &doc.Blocks[301].Runs[1]
			before, after := run.Text, strings.Repeat("w", len(run.Text))
			if incremental {
				cache.Layout(doc, 320, style, nil, layoutTestWidth)
			}
			var samples []time.Duration
			b.ReportAllocs()
			for b.Loop() {
				if incremental {
					if run.Text == before {
						run.Text = after
					} else {
						run.Text = before
					}
				} else {
					cache = Cache{}
				}
				start := time.Now()
				cache.Layout(doc, 320, style, nil, layoutTestWidth)
				samples = append(samples, time.Since(start))
			}
			run.Text = before
			slices.Sort(samples)
			b.ReportMetric(float64(samples[(len(samples)-1)*95/100].Nanoseconds())/1e6, "ms/p95")
		})
	}
}

func TestRichBenchmarkFixture(t *testing.T) {
	doc := richBenchmarkDocument()
	if got := len(doc.PlainText()) - len(doc.Blocks) + 1; got != 65536 || len(doc.Blocks) != 600 {
		t.Fatalf("benchmark fixture has %d bytes and %d blocks", got, len(doc.Blocks))
	}
}
