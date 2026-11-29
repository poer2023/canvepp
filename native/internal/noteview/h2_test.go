package noteview

import (
	"math"
	"strings"
	"testing"
	"time"

	"canvepp/native/internal/notedoc"
	ui "canvepp/native/internal/nsview"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestDefaultImageThumbnailGeometry(t *testing.T) {
	for _, tt := range []struct {
		w, h, stored int
		available    float32
		want         ui.Rect
	}{
		{1600, 800, 0, 500, ui.Rect{W: 240, H: 120}},
		{800, 1600, 0, 500, ui.Rect{W: 120, H: 240}},
		{1600, 800, 0, 160, ui.Rect{W: 160, H: 80}},
		{96, 48, 0, 500, ui.Rect{W: 96, H: 48}},
		{1600, 800, 320, 500, ui.Rect{W: 320, H: 160}},
	} {
		resolve := ImageResolver(func(string) ImageContent { return ImageContent{Width: tt.w, Height: tt.h} })
		style := layoutTestStyle()
		style.ResolveImage = &resolve
		doc := new(notedoc.State).InsertImage(notedoc.ImageAttrs{Src: richImageSource, Align: notedoc.AlignLeft, Width: tt.stored}).Doc
		layout := new(Cache).Layout(doc, tt.available, style, nil, layoutTestWidth)
		if got, ok := layout.ImageRect(0); !ok || got != tt.want {
			t.Errorf("%+v: got %v", tt, got)
		}
	}
}

func TestImageClickEditingAndReadOnly(t *testing.T) {
	s := new(notedoc.State).InsertImage(notedoc.ImageAttrs{Src: richImageSource, Align: notedoc.AlignLeft})
	count := 0
	e := NewEditor(EditorOptions{Markdown: s.Doc.Markdown(), KeepEditing: true, OnOpenImage: func(img notedoc.ImageAttrs) {
		if img.Src != richImageSource {
			t.Errorf("preview source = %q", img.Src)
		}
		count++
	}})
	e.reflow(360, 290, layoutTestStyle(), layoutTestWidth)
	at := ui.InputEvent{Kind: ui.InputPointerDown, Clicks: 1, X: 60, Y: 40}
	e.pointer(at)
	if count != 1 {
		t.Fatal("unfocused desktop note did not preview with one click")
	}
	e.onFocus()
	e.pointer(at)
	if _, ok := e.SelectedImage(); !ok || count != 1 {
		t.Fatal("editing single click did not select the image")
	}
	at.Clicks = 2
	e.pointer(at)
	if count != 2 {
		t.Fatal("editing double click did not preview")
	}
	e.bodyFocused = false // Tools can keep the editing session alive while the body loses focus.
	at.Clicks = 1
	e.pointer(at)
	if count != 3 {
		t.Fatal("preview depended on session focus instead of body focus")
	}
	e.SetLocked(true)
	point := ui.Point{X: 60, Y: 40}
	if !e.openImageAt(point, 1) || count != 4 {
		t.Fatal("locked editor did not preview with one click")
	}
	e.Reload("new text")
	if e.openImageAt(point, 1) {
		t.Fatal("the previous layout opened an image after the document changed")
	}
}

func TestHeadingFormatShortcuts(t *testing.T) {
	e := NewEditor(EditorOptions{Markdown: "行文"})
	for _, digit := range "1230" {
		if !e.key(ui.TextKey{Key: ui.Key(string(digit)), Mods: ui.Cmd | ui.Alt}, time.Now(), nil, false) {
			t.Fatalf("shortcut %c was not handled", digit)
		}
		want := strings.Repeat("#", int(digit-'0'))
		if want != "" {
			want += " "
		}
		if got := e.Markdown(); got != want+"行文" {
			t.Fatalf("shortcut %c produced %q", digit, got)
		}
	}
}

func TestNativeTaskCheckboxInkCenter(t *testing.T) {
	if nsgotest.Target() != "macos" {
		t.Skip("needs an AppKit screenshot")
	}
	style := DefaultStyle(ui.LightTheme())
	style.Colors.Text = ui.Hex("#0033ff")
	style.Colors.Marker = ui.Hex("#ee0000")
	zoom := float32(1)
	body := ""
	var layout *Layout
	var invalidate func()
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		return ui.NewSurface(scope, func(c *ui.Context) {
			invalidate = c.Invalidate
			layout = new(Cache).Layout(notedoc.Parse(body), 96, style, nil, c.TextWidth)
			ui.Box(c).Fill().Background(ui.Hex("#ffffff")).Draw(func(p *ui.Painter, r ui.Rect) {
				p.ClipScale(r, zoom, func() {
					layout.Paint(p, ui.Point{X: 16, Y: 16}, PaintOptions{})
				})
			})
		}, nil).Node()
	}, nsgotest.Size(540, 420))
	for _, size := range []float32{10, 14, 26} {
		for _, scale := range []float32{.25, 1, 4} {
			for _, word := range []string{"gyp", "中文"} {
				var box ui.Rect
				var lineHeight float32
				app.Post(func() {
					style.Body.Size, zoom = size, scale
					body = "- [ ] " + word + " " + strings.Repeat(word+" ", 14)
					invalidate()
				})
				app.Settle()
				app.Post(func() {
					task := layout.blocks[0]
					box, lineHeight = task.checkbox, task.lineHeight
					if len(task.rows) < 2 {
						t.Error("test task must wrap")
					}
					if _, ok := layout.TaskAt(ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2}); !ok {
						t.Error("checkbox center missed")
					}
					if _, ok := layout.TaskAt(ui.Point{X: box.X + box.W/2, Y: lineHeight + box.Y + box.H/2}); ok {
						t.Error("continuation line unexpectedly hit")
					}
				})
				app.Settle()
				im := app.Capture()
				bounds := im.Bounds()
				pixelRatio := float64(bounds.Dx()) / 540
				top, bottom := [2]int{bounds.Max.Y, bounds.Max.Y}, [2]int{-1, -1}
				// A 12 pt box may extend below a 10 pt first line's text.
				textEnd := int(math.Ceil(float64((16+lineHeight)*scale) * pixelRatio))
				end := min(bounds.Max.Y, max(textEnd, int(math.Ceil(float64((16+box.Y+box.H)*scale)*pixelRatio))))
				for y := 0; y < end; y++ {
					for x := 0; x < bounds.Max.X; x++ {
						r, g, b, _ := im.At(x, y).RGBA()
						ink := -1
						switch {
						case r > g+0x1000 && r > b+0x1000:
							ink = 0
						case y < textEnd && b > g+0x1000 && b > r+0x1000:
							ink = 1
						}
						if ink >= 0 {
							top[ink], bottom[ink] = min(top[ink], y), max(bottom[ink], y)
						}
					}
				}
				if bottom[0] < top[0] || bottom[1] < top[1] {
					t.Errorf("%g pt × %g %q could not find both inks: %v, %v", size, scale, word, top, bottom)
				} else if delta := math.Abs(float64(top[0]+bottom[0]-top[1]-bottom[1])) / (2 * pixelRatio); delta > .5 {
					t.Errorf("%g pt × %g %q ink center differs %.2f pt (%v, %v)", size, scale, word, delta, top, bottom)
				}
			}
		}
	}
}

func BenchmarkTaskCheckboxLayout(b *testing.B) {
	style := DefaultStyle(ui.LightTheme())
	doc := notedoc.Parse(strings.Repeat("- [ ] Review 录入清单\n", 100))
	b.ReportAllocs()
	for range b.N {
		new(Cache).Layout(doc, 220, style, nil, layoutTestWidth)
	}
}
