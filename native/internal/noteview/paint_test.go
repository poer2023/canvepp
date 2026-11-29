package noteview

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"canvepp/native/internal/notedoc"
	ui "canvepp/native/internal/nsview"

	_ "github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestMain(m *testing.M) { nsgotest.Main(m) }

func TestNativeScreenshots(t *testing.T) {
	if nsgotest.Target() == "" {
		t.Skip("run with nsgo test -target macos for AppKit pixels")
	}
	doc := notedoc.Doc{Blocks: []notedoc.Block{
		{Kind: notedoc.Heading, Level: 1, Runs: []notedoc.Run{{Text: "周末拍摄计划"}}},
		{Runs: []notedoc.Run{
			{Text: "日出前集合。", Marks: notedoc.Bold},
			{Text: "Pack a spare battery", Marks: notedoc.Italic},
			{Text: "，旧机身已取消", Marks: notedoc.Strike},
			{Text: "。素材存到 "},
			{Text: "shoot/raw", Marks: notedoc.Code},
			{Text: "。"},
		}},
		{Kind: notedoc.Heading, Level: 2, Runs: []notedoc.Run{{Text: "路线"}}},
		{Kind: notedoc.Ordered, Runs: []notedoc.Run{{Text: "桥东入口集合"}}},
		{Kind: notedoc.Bullet, Level: 1, Runs: []notedoc.Run{{Text: "步行到江边 👩‍💻"}}},
		{Kind: notedoc.Ordered, Runs: []notedoc.Run{{Text: "查看"}, {Text: "参考照片与路线图", Link: "https://example.test"}}},
		{Kind: notedoc.Heading, Level: 3, Runs: []notedoc.Run{{Text: "出发前"}}},
		{Kind: notedoc.Task, Checked: true, Runs: []notedoc.Run{{Text: "检查存储卡"}}},
		{Kind: notedoc.Task, Runs: []notedoc.Run{{Text: "确认天气"}}},
		{},
		layoutTestParagraph("备注：到场后联系"),
	}}
	composition := Composition{At: layoutTestPos(10, len("备注：")), Text: "现场联系人"}
	selection := notedoc.Selection{Anchor: layoutTestPos(1, len("日出前")), Head: layoutTestPos(1, len("日出前集合。Pack a spare battery，旧机身已取消。素材存到 shoot"))}
	caret := Caret{Pos: composition.At}
	preeditCaret := len(composition.Text)
	options := PaintOptions{Selection: &selection, Caret: &caret, CompositionCaret: &preeditCaret}
	for _, size := range []struct{ w, h core.Points }{{1000, 680}, {1440, 900}} {
		for _, dark := range []bool{false, true} {
			name, theme := "light", ui.LightTheme()
			if dark {
				name, theme = "dark", ui.DarkTheme()
			}
			name = fmt.Sprintf("macos-%gx%g-%s", size.w, size.h, name)
			t.Run(name, func(t *testing.T) {
				var cache Cache
				app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
					return ui.NewSurface(scope, func(c *ui.Context) {
						c.SetTheme(theme)
						ui.Box(c).Fill().Label("Sticky note sample").Background(theme.Background).Draw(func(p *ui.Painter, _ ui.Rect) {
							origin := ui.Point{X: 42, Y: 42}
							l := cache.Layout(doc, 300, DefaultStyle(theme), &composition, p.TextWidth)
							p.Fill(ui.Rect{X: 24, Y: 24, W: 336, H: l.Height() + 36}, theme.Surface, 6)
							l.Paint(p, origin, options)
						})
					}, nil).Node()
				}, nsgotest.Size(size.w, size.h))
				app.Find("label:Sticky note sample")
				app.Screenshot(name)
			})
		}
	}
}

func TestNativeLayoutLatency(t *testing.T) {
	doc := benchmarkDocument()
	testNativeLayoutLatency(t, doc, len(doc.Blocks)/2)
}

func testNativeLayoutLatency(t *testing.T, doc notedoc.Doc, editBlock int) {
	t.Helper()
	if nsgotest.Target() == "" {
		t.Skip("run with nsgo test -target macos for platform text measurements")
	}
	var measure MeasureFunc
	app := nsgotest.Start(t, func(scope *core.Scope) core.Node {
		return ui.NewSurface(scope, func(c *ui.Context) {
			measure = c.TextWidth
		}, nil).Node()
	})
	style := DefaultStyle(ui.LightTheme())
	var first []time.Duration
	var updates []time.Duration
	var proportional bool
	app.Post(func() {
		proportional = measure("WWWW", style.Body) > measure("iiii", style.Body)
		for range 5 {
			var cache Cache
			start := time.Now()
			cache.Layout(doc, 320, style, nil, measure)
			first = append(first, time.Since(start))
			run := &doc.Blocks[editBlock].Runs[1]
			original := run.Text
			for i := range 40 {
				run.Text = fmt.Sprintf("%s%02d", original[:len(original)-2], i)
				start := time.Now()
				cache.Layout(doc, 320, style, nil, measure)
				updates = append(updates, time.Since(start))
			}
			run.Text = original
		}
	})
	app.Settle()
	if !proportional {
		t.Fatal("expected the platform text engine to measure proportional glyphs")
	}
	slices.Sort(first)
	slices.Sort(updates)
	if len(first) != 5 || len(updates) != 200 {
		t.Fatalf("native layout samples: full %d, update %d", len(first), len(updates))
	}
	app.Mark(fmt.Sprintf("full min=%s median=%s max=%s, one changed block plus all block positions p95=%s max=%s",
		first[0], first[len(first)/2], first[len(first)-1], updates[189], updates[len(updates)-1]))
}
