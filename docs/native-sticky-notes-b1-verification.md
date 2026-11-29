# B-1 节点类型判断验证

基线为 `5e33354`，分支为 `t3/refactor-note-type-checks`。验证环境为 macOS arm64、Go 1.27.3 和 NSGo 0.2.0。

## 类型判断

- 选中的图片、图片计数、设置面板、悬浮工具栏、生成请求与生成状态以及助手的图片摘要都要求 `isImage()`。只有 `image` 类型满足此条件。
- 文字排版、编辑、画布封面、纯文本剪贴板及历史和回收站的文字分支仍要求 `isText()`。这些分支读取现有文字字段或依赖文字编辑器。`holdsText()` 同时识别文字和便签。
- 画布几何、绘制、回收站卡片和永久删除仍沿用各自既有的回退分支。便签专用的展示和编辑由后续编号实现。
- 操作历史、移入回收站提示和删除画布确认使用相同的数量规则。纯便签写作「张便签」，混合选区写作「项内容」。

## 已验证

以下命令在 `native/` 执行。

- `go vet ./...` 通过。
- `go test -race ./...` 通过，`canvepp/native` 用时 244.951 秒，`internal/nsview` 用时 2.075 秒。
- `go test -race -count=1 -run 'Test(NodeKindPredicates|ImageSelectionAndCountExcludeNotes|CanvasGenerationExcludesNotes|SelectingNoteDoesNotOpenImagePanel|NoteOperationQuantities)$' -v .` 通过。
- `./scripts/build-macos.sh` 通过，生成 `dist/CanveppNative-0.6.13-macos-arm64.zip`。
- `./scripts/build-windows.sh` 通过，生成 `dist/CanveppNative-0.6.13-windows-x64.zip` 和 `dist/CanveppNative-0.6.13-windows-x64-setup.exe`。
- 非测试 Go 代码中针对节点类型的直接比较只出现在 `model.go` 的三个节点判断方法。检索 `Kind [=!]= ` 时还会匹配既有的输入事件判断。

回归测试覆盖三类节点与未知类型的判断、混合选区的图片筛选与计数、从画布选区和显式请求提交的生成、点选和同步草稿时的图片设置面板开关，以及新建、粘贴、恢复和移入回收站的历史文案。B-1 的规格没有列出基准测试。

## 未验证

- macOS 真实窗口中的选中和悬浮交互，包括两种窗口尺寸和明暗主题。选中行为通过单元测试验证。
- 系统输入法的组合输入。
- Windows 上安装和运行应用。
- 合入后的正式资料库只读核对。本次验证使用测试夹具，未访问正式资料库。

## 合并时核对

- B-2 可能同时修改 `model.go`、`app.go` 和 `operations.go`。合并时保留历史数量统计和待写操作入队。
- B-3 修改 `canvas_text.go` 的文字边界同步时保留 `isText()`。B-4 修改 `canvas.go` 的绘制与输入时保留图片工具栏及面板的 `isImage()` 条件。
- N-1 扩展 `Node` 数据字段时复用 `model.go` 中的 `noteNodeKind` 和节点判断方法。
