# G-2 便签富内容验证

验收范围为 `notedoc` 的底色、图片和本地文件引用往返及编辑，以及 `noteview` 的布局、绘制、命中与增量排版。AppKit 测试宿主在 1000 × 680 与 1440 × 900 下检查两种主题。画布和编辑工具条的接入由 G-1、G-5 负责。

- 文字底色来自宿主样式，正文对比度至少 4.5:1。行内文件图标和文件名共用命中区。
- 图片在文档中占一个编辑单位，偏移 0 和 1 分别是前后边界。排版保持长宽比，并覆盖四种对齐、占位、选区与右下角调宽命中。
- Markdown 导出保留 `note-asset:` 图片语法。文件引用仅导出文件名。

## 接入合同

| 导出 API | 用法 |
| --- | --- |
| `notedoc.State.SetHighlight(Highlight)`、`InlineHighlight()` | 设置或读取输入底色。传 `NoHighlight` 清除。 |
| `notedoc.State.InsertImage(ImageAttrs)`、`SetImageWidth(block, width int)`、`SetImageAlign(block int, align ImageAlign)`、`DeleteImage(block int)` | 编辑图片块。宽度 0 使用自然宽度，显式宽度限制在 120–1600 pt。 `AlignFull` 取内容区宽度。退格或 Delete 先选中图片，再按一次删除。 |
| `notedoc.State.InsertFileLink(id, name string)`、`notedoc.FileRefID(link string) string` | 文件 ID 保留 `file_` 前缀。正文中的链接目标形如 `file-ref:file_123`。 |
| `noteview.ImageResolver`、`ImageContent`、`Style.ResolveImage` | 回调接收完整的 `note-asset:` 源，返回位图与原始像素宽高。可先返回尺寸以预留画幅，再返回位图。 |
| `Layout.ImageRect`、`ImageAt`、`ImageResizeHandle`、`ImageResizeAt`、`FileLinkAt` | 几何和命中均使用便签内容区局部坐标。 `FileLinkAt` 返回文件 ID，右下角命中区边长最多 14 布局点。 |
| `Colors.Highlights`、`Colors.HighlightText` | 六色底色按 `notedoc.Highlight` 索引。独立前景色使底色正文在不同便签底板上仍保持对比度。 |

`Style.ResolveImage` 是 `*ImageResolver`，现有宿主可继续按值比较 `Style`。G-1 与 G-5 接入异步图片加载时，需要在尺寸或位图就绪后让外层重新进入 `Cache.Layout`。改变回调指针也能使比较 `Style` 的外层缓存失效。G-5 打开本地文件时用 `FileLinkAt` 取 ID，并在宿主解析路径。图片选中的两个位置是同一块的偏移 0 和 1。

## 验证命令

从 `native/` 运行。环境为 macOS 27.3、Apple Silicon、Go 1.27.3 和 NSGo 0.4.0。

```sh
go vet ./...
go test -race ./...

stage=$(mktemp -d)
mod=$(python3 scripts/prepare-nsgo.py "$stage/sdk")
GOFLAGS="-modfile=$mod -tags=canvepp_desktop" go vet ./...
GOFLAGS="-modfile=$mod -tags=canvepp_desktop" go test -race ./...

go test ./internal/notedoc -run '^$' -fuzz '^FuzzMarkdownSource$' -fuzztime=45s -parallel=2
go test ./internal/notedoc -run '^$' -fuzz '^FuzzMarkdownDocument$' -fuzztime=45s -fuzzminimizetime=100x -parallel=2
go test ./internal/notedoc ./internal/noteview -run '^$' \
  -bench '^(BenchmarkNote64KiB|BenchmarkLayout64KiB|BenchmarkRichLayout64KiB)$' \
  -count=3 -benchtime=1s -benchmem

CGO_ENABLED=1 GOFLAGS="-modfile=$mod -tags=canvepp_desktop" go tool nsgo test -target macos -trace \
  -run '^TestNative(RichContentScreenshots|RichLayoutLatency|LayoutLatency)$' \
  -screenshots ../artifacts/native-sticky-notes-g2 ./internal/noteview

./scripts/build-macos.sh
./scripts/build-windows.sh
```

- 普通 SDK 和七份补丁的 SDK 均通过全仓 vet 与竞态测试。
- 旧版 1 万组固定种子及新增富内容 1 万组均通过。两个往返不变式分别验证规范文档序列化和任意 Markdown 解析。源文本模糊测试完成 2,354,708 次执行，生成文档模糊测试完成 1,032,790 次执行，均通过。
- AppKit 测试宿主的 3 项测试均通过。四张截图实际显示六色底色、文件图标与文件名、对齐后的图片和等待加载的占位。正文与底色对比度最低为浅色 10.99:1、深色 7.20:1。 [1000 × 680 浅色](../artifacts/native-sticky-notes-g2/macos-1000x680-light.png) · [1000 × 680 深色](../artifacts/native-sticky-notes-g2/macos-1000x680-dark.png) · [1440 × 900 浅色](../artifacts/native-sticky-notes-g2/macos-1440x900-light.png) · [1440 × 900 深色](../artifacts/native-sticky-notes-g2/macos-1440x900-dark.png)
- 64 KiB 文字及图片说明、600 块的富内容夹具中，AppKit 首次排版中位数 86.953 ms，单块改动和全量位置更新 p95 0.344 ms。普通文字夹具分别为 87.673 ms 与 0.348 ms。 [AppKit 测量日志](../artifacts/native-sticky-notes-g2/appkit.log)
- 纯 Go 排版基准重复三次。富内容单块改动 p95 为 0.303–0.426 ms，普通文字为 0.335–0.411 ms。现有文档基准插入文字的 p95 为 0.014–0.016 ms，Markdown 序列化为 0.325–0.391 ms。 [基准数据](../artifacts/native-sticky-notes-g2/benchmark.txt)
- macOS arm64 与 Windows x64 打包均成功。两个 ZIP 均通过完整性检查，Windows ZIP 内的应用为 x86-64 GUI 程序。 [macOS 构建日志](../artifacts/native-sticky-notes-g2/build-macos.log) · [Windows 构建日志](../artifacts/native-sticky-notes-g2/build-windows.log)

## 未验证

- 打包应用中用实体键鼠或触控板编辑富内容，以及 G-1、G-5 合入后的真实文件打开、插入、拖放、调宽和剪贴板行为。
- 真人操作 macOS 拼音、五笔的候选窗和上屏撤销。
- Windows 安装后的窗口、微软拼音、实际渲染和输入交互。

## 改动文件

- `native/internal/notedoc/` 下的 `benchmark_test.go`、`edit.go`、`format.go`、`history.go`、`markdown.go`、`markdown_test.go`、`normalize.go`、`rich_content_test.go`、`rich_edit.go`、`rich_markdown.go`、`selection.go`。
- `native/internal/noteview/` 下的 `geometry.go`、`layout.go`、`layout_image.go`、`layout_rich_test.go`、`paint.go`、`paint_rich_test.go`、`paint_test.go`。
- `docs/native-sticky-notes-g2-verification.md`。
