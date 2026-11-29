# H-2 便签图片与编辑控件验收

基线为 `b55e87a`。验证环境为 Apple M4、macOS 27.3、Go 1.27.3 和 NSGo 0.4.0。范围涵盖画布便签、桌面便签正文及「全部便签」。原便签项目的图片、工具条及底色选择作为交互参考。截图使用 AppKit 测试宿主和独立临时资料库，覆盖 1000 × 680、1440 × 900，以及浅色和深色主题。

| 用户反馈 | 验收条件 |
| --- | --- |
| 图片默认是缩略图，点击可查看大图或源文件 | 无宽度的横图和竖图最长边不超过 240 pt，随内容区变窄等比缩放。插入无宽度，调宽后写入宽度。验证只读单击、编辑双击与 Esc 焦点恢复，以及原始附件字节与菜单。 |
| 块类型和文字底色控件需要调整 | 块类型弹层预览四种字体，有选中标记，支持方向键、回车和 Esc。底色拆分最近颜色与七个色块，便签配色复用色块弹层。弹层纯色、1 pt 边线，图标有可访问名称与气泡。 |
| 任务列表勾选框视觉上偏高 | 对齐首行实际字形的垂直中心，命中区与绘制一致。检查中英文、折行、三个正文字号及 25%–400% 缩放。 |

正文与三级标题图标沿用 Lucide。 [type](https://lucide.dev/icons/type) · [heading-1](https://lucide.dev/icons/heading-1) · [heading-2](https://lucide.dev/icons/heading-2) · [heading-3](https://lucide.dev/icons/heading-3)

## 截图

| AppKit 窗口 | 缩略图与勾选框 | 原图 | 块类型 | 文字底色 | 便签颜色 |
| --- | --- | --- | --- | --- | --- |
| 1000 × 680 浅色 | [缩略图](../artifacts/native-sticky-notes-h2/macos-1000x680-light-thumbnail.png) | [原图](../artifacts/native-sticky-notes-h2/macos-1000x680-light-original.png) | [块类型](../artifacts/native-sticky-notes-h2/macos-1000x680-light-block-type.png) | [文字底色](../artifacts/native-sticky-notes-h2/macos-1000x680-light-highlight.png) | [便签颜色](../artifacts/native-sticky-notes-h2/macos-1000x680-light-note-color.png) |
| 1000 × 680 深色 | [缩略图](../artifacts/native-sticky-notes-h2/macos-1000x680-dark-thumbnail.png) | [原图](../artifacts/native-sticky-notes-h2/macos-1000x680-dark-original.png) | [块类型](../artifacts/native-sticky-notes-h2/macos-1000x680-dark-block-type.png) | [文字底色](../artifacts/native-sticky-notes-h2/macos-1000x680-dark-highlight.png) | [便签颜色](../artifacts/native-sticky-notes-h2/macos-1000x680-dark-note-color.png) |
| 1440 × 900 浅色 | [缩略图](../artifacts/native-sticky-notes-h2/macos-1440x900-light-thumbnail.png) | [原图](../artifacts/native-sticky-notes-h2/macos-1440x900-light-original.png) | [块类型](../artifacts/native-sticky-notes-h2/macos-1440x900-light-block-type.png) | [文字底色](../artifacts/native-sticky-notes-h2/macos-1440x900-light-highlight.png) | [便签颜色](../artifacts/native-sticky-notes-h2/macos-1440x900-light-note-color.png) |
| 1440 × 900 深色 | [缩略图](../artifacts/native-sticky-notes-h2/macos-1440x900-dark-thumbnail.png) | [原图](../artifacts/native-sticky-notes-h2/macos-1440x900-dark-original.png) | [块类型](../artifacts/native-sticky-notes-h2/macos-1440x900-dark-block-type.png) | [文字底色](../artifacts/native-sticky-notes-h2/macos-1440x900-dark-highlight.png) | [便签颜色](../artifacts/native-sticky-notes-h2/macos-1440x900-dark-note-color.png) |

## 自动化检查

以下命令从 `native/` 运行。

```sh
go vet ./...
go test -race ./...
go test . ./internal/noteview -run '^$' \
  -bench '^(BenchmarkH2NoteThumbnailDecode|BenchmarkTaskCheckboxLayout|BenchmarkNoteImageDecodeTier|BenchmarkEditorImageResizePreview)$' \
  -benchmem -count=1

h2_stage=$(mktemp -d)
h2_mod=$(python3 scripts/prepare-nsgo.py "$h2_stage/sdk")
GOFLAGS="-modfile=$h2_mod -tags=canvepp_desktop" go vet ./...
GOFLAGS="-modfile=$h2_mod -tags=canvepp_desktop" go test -race ./...
CGO_ENABLED=1 GOFLAGS="-modfile=$h2_mod -tags=canvepp_desktop" go tool nsgo test -target macos \
  -run '^(TestNativeH2(NoteToolsAndPreview|NarrowToolbar|LibraryReadOnlyImage)|TestNativeNoteToolsScreenshots)$' \
  -screenshots ../artifacts/native-sticky-notes-h2 .
CGO_ENABLED=1 GOFLAGS="-modfile=$h2_mod -tags=canvepp_desktop" go tool nsgo test -target macos \
  -run '^(TestNativeTaskCheckboxInkCenter|TestNativeEditorPointer)$' ./internal/noteview
./scripts/build-macos.sh
./scripts/build-windows.sh
```

- 缩略图单测覆盖横图、竖图、窄内容区、原尺寸小于上限、手动宽度及缓存档位。另核对持久化内容无 `w=`、附件归属、复制图片和文件字节，以及 Markdown 中的源路径保护。
- AppKit 分别检查只读单击、编辑单击选中与双击预览、Esc 恢复正文焦点、方向键及回车选格式、快捷键、文字底色清除与再次应用、便签七色及窄窗弹层。
- 像素测试从 AppKit 截图提取标记及首行墨迹边界。10、14 和 26 pt 正文分别在 25%、100%、400% 下测试拉丁及 CJK 折行任务，共 18 组。墨迹中心和勾选框中心应相差至多 0.5 屏幕 pt。首行命中、续行不命中也由同一用例核对。
- Apple M4 的单次基准中，1600 × 2400 PNG 生成 240 像素长边缩略图为 31.77 ms/op，Go 侧分配为 155,712 B/op。100 个任务块首次排版为 109.27 µs/op，既有 G-5 的图片档位与调宽基准分别为 9.02 ms/op、32.05 µs/op。

## 结果

普通 SDK 和补丁 SDK 的 `go vet ./...` 与 `go test -race ./...` 均通过，主包竞态用时分别为 187.058 秒和 181.186 秒。AppKit 主包 4 项和 noteview 2 项均通过，18 组像素对齐及命中断言通过。两种主题与两种窗口尺寸各保留五张截图。macOS arm64 和 Windows x64 构建脚本均返回 0。macOS 深度签名和两份 ZIP 的完整性检查通过，Windows ZIP 内的应用为 x86-64，NSIS 安装程序已生成。

## 未验证与合并注意

- 未用打包的真实桌面窗口操作置顶便签的预览、跨窗口焦点、实体键鼠、触控板及跨应用剪贴板。AppKit 隔离宿主及无窗口剪贴板用例分别覆盖应用内部交互与字节。
- 未驱动 macOS 默认看图应用、访达，以及真实拼音及五笔组字。
- 未运行 Windows 安装程序、缩略图的 WIC 与字形的 DirectWrite 实机路径、窗口焦点、资源管理器及微软拼音。Windows 未安装可选 WebP 解码器时，缩略图生成保留 Go 解码回退，该路径会解码原尺寸后缩放。
- 测试均使用临时资料库。试用进程 PID 64284 及其数据目录未参与测试。
- 合并 H-1 时保留一份 `noteToolSurface{Background, Ink ui.Color}` 和五参数 `NoteToolbar` 签名。H-2 的调用点传零值以使用现有主题。桌面窗及「全部便签」合并时改为传实际底色与正文色。保留 `notes_library.go` 的只读图片回调和 `canvas_note_edit.go` 增加的分栏箭头宽度计算。
- `docs/interface-design.md` 中的编辑工具条段落可能与 H-1 相邻。合并时保留各自的合同，重新验证色块与便签表面在两种主题下的对比度。

## 改动文件

- 图片与通用原图预览。 `native/app.go`、`native/canvas.go`、`native/canvas_note.go`、`native/note_image_preview.go`、`native/note_images.go`、`native/note_thumbnail_darwin.go`、`native/note_thumbnail_fallback.go`、`native/note_thumbnail_windows.go`、`native/notes_attachments.go`。
- 工具条、弹层及宿主。 `native/note_toolbar.go`、`native/note_toolbar_choices.go`、`native/internal/nsview/collections.go`、`native/internal/nsview/view.go`、`native/canvas_note_edit.go`、`native/note_window_view.go`、`native/notes_library.go`。
- `native/internal/noteview/` 下的 `editor.go`、`editor_image.go`、`editor_keys.go`、`editor_pointer.go`、`editor_view.go`、`layout.go`、`layout_image.go`、`task_ink_darwin.go`、`task_ink_fallback.go`、`task_ink_windows_amd64.go`。
- 回归用例、界面规范与证据。 `native/note_h2_test.go`、`native/internal/noteview/h2_test.go`、`docs/interface-design.md`、本记录及上表 20 张截图。
