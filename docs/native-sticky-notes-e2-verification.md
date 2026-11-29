# E-2 便签排版、几何与绘制验证

## 验收合同

E-2 在 `native/internal/noteview` 为便签画布和编辑器提供同一套排版、命中和绘制。测试以 `notedoc` 类型字面量构建文档，用内存样例测量和渲染。

- 三级标题、两层列表、任务复选框和行内标记使用扁平样式。颜色由宿主传入，字号、间距、线宽和复选框尺寸随 `Style.Scale` 缩放。
- 折行共享 B-3 的 Unicode 行断点，优先在合法行断点处折行，长词退到字素边界。每行按实际字体测量混合样式的前缀。
- 光标、上下行移动、选区、复选框和链接命中使用绘制所用的行几何。编辑一个块时，复用其余块并重新计算纵向位置。组字文字作为独立的显示输入传入。
- 以 1000 × 680 和 1440 × 900 的 AppKit 测试窗口核对浅色和深色像素。测试样例包含中英文、表情、两行选区、行内代码底色、复选框和带下划线的组字。

## 接入合同

| API | 用法 |
| --- | --- |
| `DefaultStyle(theme *nsview.Theme) Style` | 读取主题颜色和默认排版规格，可覆盖 `Style.Colors`。更新 `Style.Scale` 时传入缩放后的内容宽度。 |
| `(*Cache).Layout(doc, width, style, composition, measure) *Layout` | 每张便签持有一个零值可用的缓存。宽度单位为内容区逻辑点，宿主先扣除内边距。测量使用 `Context.TextWidth` 或 `Painter.TextWidth`。更换测量后端时重置缓存。 |
| `Layout.Height() float32` | 获取排版总高度。 |
| `Layout.CaretRect(Caret) nsview.Rect` 与 `Layout.HitTest(point) Caret` | `Caret.Pos` 使用 `notedoc.Pos`。`Caret.Upstream` 在软折行共享同一个字节偏移时定位到上一行末尾。 |
| `Layout.MoveVertical(caret, rows, goalX) Caret` | 纵向移动时由宿主保留初始 `CaretRect(caret).X` 作为目标列。 |
| `Layout.SelectionRects(selection) []nsview.Rect` | 返回分行高亮矩形，包含选中的块断点。 |
| `Layout.TaskAt(point) (int, bool)` 与 `Layout.LinkAt(point) string` | 返回命中的任务块序号或链接地址。 |
| `Composition{At, Text}` 与 `Layout.CompositionRect(byteOffset) (nsview.Rect, bool)` | 在文档位置插入显示中的组字文本，返回组字内的光标和候选窗定位矩形。 |
| `Layout.Paint(p, origin, PaintOptions)` | 宿主负责底色、裁剪和光标闪烁。可按需传入 `Selection`、`Caret` 与 `CompositionCaret`。 |

几何查询和命中点均以便签内容区为原点。绘制时传入相同的内容原点。已返回的 `Layout` 快照可继续使用。

## 验证命令

从 `native/` 执行。

```sh
go vet ./...
go test -race ./...
go test ./internal/noteview -run '^$' -bench '^BenchmarkLayout64KiB$' -count=5 -benchtime=1s
go tool nsgo test -target macos -trace -run '^TestNative(Screenshots|LayoutLatency)$' \
  -screenshots ../artifacts/native-sticky-notes-e2 ./internal/noteview
./scripts/build-macos.sh
./scripts/build-windows.sh
e2_win_check=$(mktemp -d)
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -c \
  -o "$e2_win_check/noteview.test.exe" ./internal/noteview
```

离屏单测包括所有块和标记的排版快照、混合字重与首次溢出规则、中文标点、表情与组合字素、长英文词、光标双向坐标转换、目标列恢复、跨行跨块选区、链接和复选框命中、组字字节映射，以及缓存、主题和缩放。

`go vet ./...` 与 `go test -race ./...` 通过。macOS arm64 构建与签名校验通过。Windows x64 交叉编译、ZIP 和 NSIS 安装包构建通过，`noteview` 测试二进制也通过 Windows x64 交叉编译。 [竞态测试](../artifacts/native-sticky-notes-e2/race.txt) · [macOS 构建](../artifacts/native-sticky-notes-e2/build-macos.txt) · [Windows 构建](../artifacts/native-sticky-notes-e2/build-windows.txt)

## 性能

在 Apple M4、Go 1.27.3、NSGo 0.2.0 上测试 65,536 字节、600 块文档，内容宽 320 pt。单块更新计入改动块的分行和光标坐标重算，以及文档所有块的纵向位置更新。

| 测量路径 | 首次全量排版 | 单块更新 p95 |
| --- | ---: | ---: |
| 注入等宽测量，5 轮基准 | 平均 12.97–14.49 ms/op | 0.444–0.557 ms |
| AppKit 比例字体测量，初次复测 | 中位数 134.71 ms | 0.479 ms |
| AppKit，同机并行竞态测试与安装包压缩 | 中位数 199.51 ms | 1.068 ms |
| AppKit，本工作树安装包构建结束后复测 | 中位数 165.28 ms | 0.890 ms |

每轮 AppKit 验证采集 5 次全量排版和 200 次增量。增量样本每次修改一个块内同一段文字的末两个字符。块缓存保留有上限的精确字宽结果，下一次编辑可复用相同文字与字体的前缀。最后一轮增量最大值为 9.88 ms。 [Go 基准](../artifacts/native-sticky-notes-e2/benchmark.txt) · [AppKit 初次复测](../artifacts/native-sticky-notes-e2/appkit-latency.txt) · [并行负载采样](../artifacts/native-sticky-notes-e2/appkit.txt) · [AppKit 最终复测](../artifacts/native-sticky-notes-e2/appkit-latency-final.txt)

## AppKit 渲染

| 逻辑窗口尺寸 | 浅色 | 深色 |
| --- | --- | --- |
| 1000 × 680 | [截图](../artifacts/native-sticky-notes-e2/macos-1000x680-light.png) | [截图](../artifacts/native-sticky-notes-e2/macos-1000x680-dark.png) |
| 1440 × 900 | [截图](../artifacts/native-sticky-notes-e2/macos-1440x900-light.png) | [截图](../artifacts/native-sticky-notes-e2/macos-1440x900-dark.png) |

## 实机与集成待验

- Canvepp 产品窗口中的便签画布和编辑器接入，以及进入／退出编辑时的对位，由 N-2 和 E-4 集成后检查。
- macOS 实际输入法的组字和候选窗定位。截图中的组字由测试传入。
- Windows 实际窗口、渲染和输入法。
- 300 张便签静置期间的排版调用次数，由 N-2 复验。
