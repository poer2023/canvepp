# G-5 便签工具条与附件交互

## 界面验收合同

画布内编辑工具条随便签定位并留在视口内。浮窗工具条位于标题下，窄窗以「更多」系统菜单提供相同命令。采用 Canvepp 扁平界面、明暗配色、可访问图标按钮和悬停／焦点提示。正文沿用便签底板。选中图片时显示右下角手柄，结束拖动生成一步撤销。文件悬停卡显示名称、大小、修改时间与存在状态，打开可执行类型前使用系统确认。

在 AppKit 测试宿主检查 1000 × 680、1440 × 900 和两种主题，并用窄窗验证命令收起。正文输入、工具条焦点、附件落盘、读取缓存、链接安全和图片撤销使用自动检查。物理交互和 Windows 真机状态单列。

## 接入与实现

基线 `5142c4c` 的 `native/go.mod` 固定 Go 1.27.3 和 NSGo 0.4.0，按该版本原样构建。所有验收使用测试宿主和临时资料库。

工具条和正文复用同一编辑会话。工具条焦点保留原选区。图片调宽拖动只更新预览，松手才提交正文。首个附件可以创建原本未保存的画布便签；失败时清理该次操作创建的空白记录。图片以 `NoteAsset.Source()` 写入，解码前校验附件归属，按显示大小选择缩略图档位。共享缓存上限为 32 MiB 和 256 个条目，最多两个解码同时执行。Windows 剪贴板的 DIB 转为 PNG 后进入同一个导入流程。

重定位沿用原文件 ID，正文链接标签继续使用插入时的文字，悬停卡显示新位置的当前文件名。文件打开前读取当前路径和状态。系统确认后若位置或符号链接目标已改变，用户需重新发起打开。

### 「全部便签」接入

`BeginGlobalNoteEdit` 会配置工具条所用的链接和粘贴回调。在同一父容器内挂载以下三个入口。正文矩形使用该父容器坐标。

~~~go
a.NoteToolbar(c, edit, toolbarWidth, setColor)
a.NoteEditor(c.Key("body"), edit, body.W, body.H, style)
a.NoteEditorOverlays(c, edit, parentWidth, parentHeight, body)
~~~

`setColor` 可以为 nil。页面已有改色入口时可按页面的保存顺序接入该回调。G-5 的画布入点位于 `canvas.go`，窗口标题更新沿用 `UpdateGlobalNote`，由浮窗撤销栈记录。合并 G-6 时保留后者对浮窗和「全部便签」撤销栈的分流，并协调 `note_window_view.go` 的顶栏、工具条、正文与状态行总高度。

## 原生截图

| 窗口与主题 | 画布只读 | 选中图片 | 网址输入 | 窄浮窗 |
| --- | --- | --- | --- | --- |
| 1000 × 680 浅色 | [截图](../artifacts/native-sticky-notes-g5/macos-1000x680-light-canvas-read.png) | [截图](../artifacts/native-sticky-notes-g5/macos-1000x680-light-canvas-edit.png) | [截图](../artifacts/native-sticky-notes-g5/macos-1000x680-light-url.png) | [截图](../artifacts/native-sticky-notes-g5/macos-1000x680-light-narrow-note.png) |
| 1000 × 680 深色 | [截图](../artifacts/native-sticky-notes-g5/macos-1000x680-dark-canvas-read.png) | [截图](../artifacts/native-sticky-notes-g5/macos-1000x680-dark-canvas-edit.png) | [截图](../artifacts/native-sticky-notes-g5/macos-1000x680-dark-url.png) | [截图](../artifacts/native-sticky-notes-g5/macos-1000x680-dark-narrow-note.png) |
| 1440 × 900 浅色 | [截图](../artifacts/native-sticky-notes-g5/macos-1440x900-light-canvas-read.png) | [截图](../artifacts/native-sticky-notes-g5/macos-1440x900-light-canvas-edit.png) | [截图](../artifacts/native-sticky-notes-g5/macos-1440x900-light-url.png) | [截图](../artifacts/native-sticky-notes-g5/macos-1440x900-light-narrow-note.png) |
| 1440 × 900 深色 | [截图](../artifacts/native-sticky-notes-g5/macos-1440x900-dark-canvas-read.png) | [截图](../artifacts/native-sticky-notes-g5/macos-1440x900-dark-canvas-edit.png) | [截图](../artifacts/native-sticky-notes-g5/macos-1440x900-dark-url.png) | [截图](../artifacts/native-sticky-notes-g5/macos-1440x900-dark-narrow-note.png) |

## 测试命令

从 `native/` 运行。

~~~sh
go vet ./...
go test -race ./...
go test . ./internal/noteview -run '^$' \
  -bench '^(BenchmarkNoteImageDecodeTier|BenchmarkEditorImageResizePreview|BenchmarkEditorSingleKey)$' \
  -benchmem -count=1

stage=$(mktemp -d)
mod=$(python3 scripts/prepare-nsgo.py "$stage/sdk")
GOFLAGS="-modfile=$mod -tags=canvepp_desktop" go vet ./...
GOFLAGS="-modfile=$mod -tags=canvepp_desktop" go test -race ./...
CGO_ENABLED=1 GOFLAGS="-modfile=$mod -tags=canvepp_desktop" go tool nsgo test -target macos \
  -run '^(TestNativeNoteTools(Screenshots|TitleAndLink)|TestNativeCanvasNoteEditing(Alignment|Keys)|TestNativeNoteWindowEditingKeys)$' \
  -screenshots ../artifacts/native-sticky-notes-g5 .
CGO_ENABLED=1 GOFLAGS="-modfile=$mod -tags=canvepp_desktop,canvepp_note_window_test" \
  go test -v -run '^TestNativeNoteWindowSurvivesTriggerDisposal$' .
./scripts/build-macos.sh
./scripts/build-windows.sh
~~~

自动化用例覆盖便签正文历史、上次底色、失效的链接选区、图片选中、拖动预览、宽度限制、取消、一步撤销、附件内容归属、首个附件插入失败的清理、超预算淘汰、剪贴板与混合拖入、系统选择器、文件悬停、打开高风险文件前的确认和缺失文件重定位。

## 测试结果

- 普通和补丁模式的全仓 `go vet ./...` 与 `go test -race ./...` 均通过。该轮主包分别耗时 333.717 秒、323.933 秒。G-5 相关包另以两种模式复跑定向竞态检查。
- AppKit 宿主 5 项通过，覆盖两种尺寸与两种主题下的只读和编辑对齐、工具条与图片选中、网址输入、浮窗标题以及画布和浮窗提交。独立的 AppKit 浮窗生命周期用例通过。
- Apple M4 上，1280 × 720 PNG 解码至 256 长边档约 33.15 ms/op。含 200 段正文的调宽预览约 0.031 ms/op。纯 Go 单键基准中，64 KiB 与 8 KiB 夹具的 p95 分别为 3.193 ms 和 3.389 ms。
- 最终源码的 macOS arm64 和 Windows x64 构建脚本均返回 0。macOS 深度签名校验通过，两个 ZIP 均通过完整性检查，Windows 生成了 NSIS 安装程序。

## 未验证

- macOS 打包前台窗口的物理鼠标和触控板操作，包括跨应用剪贴板、文件拖放、原生选择器及图片手柄拖动。
- macOS 拼音、五笔的真实组字、候选位置和撤销。
- 真实系统浏览器、访达及关联应用的打开结果。高风险测试选择取消。
- Windows 实机安装、窗口与焦点、微软拼音、键鼠、剪贴板、拖放和资源管理器交互。
- VoiceOver 与 Windows 屏幕阅读器的实际朗读。
- 合入 G-6 后「全部便签」的工具条与图片显示。

## 改动文件

- 画布与窗口入口为 `native/canvas.go`、`native/canvas_note.go`、`native/canvas_note_edit.go`、`native/note_window.go`、`native/note_window_view.go`、`native/notes_model.go`。
- 共享实现及测试为 `native/note_toolbar.go`、`native/note_file_links.go`、`native/note_images.go`、`native/note_attachments_edit.go`、`native/note_toolbar_test.go`。
- 编辑器为 `native/internal/noteview/editor.go`、`editor_commands.go`、`editor_image.go`、`editor_keys.go`、`editor_pointer.go`、`editor_view.go`、`editor_rich_test.go`。
- 原生桥接为 `native/internal/nsview/editor_services.go`、`native/internal/nsview/textsink.go`。
- 界面规则和验收记录在 `docs/interface-design.md`、`docs/native-sticky-notes-g5-verification.md`。截图在 `artifacts/native-sticky-notes-g5/`。
