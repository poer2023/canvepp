# K-0 便签工具条验收

## 界面验收合同

基线为 `3c0d937`。桌面便签窗口的编辑工具条与「全部便签」详情的编辑工具条直接显示在便签底色上。「全部便签」的标题行留在色块外，工具条在色块顶部，与正文使用相同的水平内边距。

图标采用便签墨色。悬停与选中分别叠加 8% 和 14% 的墨色，禁用时降低不透明度。七种便签色在浅深主题下的图标对比度均至少为 3:1。编辑工具条的应用内选项弹层使用便签底色和 1 pt 墨色细边。画布浮动编辑工具条沿用工作区外观。

在独立资料库中覆盖 1000 × 680 与 1440 × 900 的工作区、浅深主题以及桌面便签的收起和展开工具条。先复现旧版回归失败，再运行原生截图与交互检查、普通及补丁 SDK 的静态检查和竞态测试，以及两端打包脚本。

## 验收证据

| 用户反馈 | 验证 |
| --- | --- |
| 工具条颜色暗一截 | 基线上，布局回归在两处宿主和两种主题下都报告独立填色。修复后，`TestNoteHostToolbarSharesSurface` 断言工具条填色透明，并检查工具条与正文的位置。八张未展开弹层的 AppKit 截图中，工具条空白与正文上方留白的像素取样均同色。 |
| 「全部便签」的工具条浮在色块外 | 同一用例检查标题行在色块外，工具条在色块顶部内缩 12 pt，并与正文左侧对齐。1000 pt 宽的工作区在扣除卡片内边距后使用「更多编辑工具」。1440 pt 宽的工作区展示整排。 |
| 图标、悬停、选中和禁用态要清晰 | `TestNoteToolIconContrast` 从渲染树读取图标墨色、叠层和禁用不透明度，按 sRGB 相对亮度计算七色 × 两主题 × 四状态的对比度。最低为 4.56:1，出现在浅色玫瑰便签的禁用态。当前色块的边缘采用墨色轮廓。 |
| 弹层与便签同色，使用墨色细边 | 宿主回归打开块类型面板、核对不透明便签色和 1 pt 墨色描边，再用 Esc 关闭。桌面窄窗和窄版详情另保存「更多编辑工具」的截图。 |
| 画布保留原有浮动工具条 | 画布传入零值表面参数，沿用 `chromeSurface`、原有命中区、反馈和弹层配色。AppKit 复跑画布工具面板、网址输入和编辑动作。 |

普通按钮的禁用透明度默认是 50%。玫瑰便签接近 3:1 的边界，便签工具按钮通过 `DisabledOpacity` 采用 65%。

## AppKit 截图

桌面便签模拟常见尺寸 240 × 200 与 475 × 300 pt。工作区截图分别是 1000 × 680 与 1440 × 900 pt。测试用 AppKit 宿主和独立临时资料库。

| 工作区 | 主题 | 全部便签 | 桌面便签 |
| --- | --- | --- | --- |
| 1000 × 680 | 浅色 | [详情](../artifacts/native-sticky-notes-k0/macos-1000x680-light-library.png) · [更多工具](../artifacts/native-sticky-notes-k0/macos-1000x680-light-library-overflow.png) · [块类型](../artifacts/native-sticky-notes-k0/macos-1000x680-light-library-block.png) | [窗口](../artifacts/native-sticky-notes-k0/macos-1000x680-light-desktop.png) · [更多工具](../artifacts/native-sticky-notes-k0/macos-1000x680-light-desktop-overflow.png) · [块类型](../artifacts/native-sticky-notes-k0/macos-1000x680-light-desktop-block.png) |
| 1000 × 680 | 深色 | [详情](../artifacts/native-sticky-notes-k0/macos-1000x680-dark-library.png) · [更多工具](../artifacts/native-sticky-notes-k0/macos-1000x680-dark-library-overflow.png) · [块类型](../artifacts/native-sticky-notes-k0/macos-1000x680-dark-library-block.png) | [窗口](../artifacts/native-sticky-notes-k0/macos-1000x680-dark-desktop.png) · [更多工具](../artifacts/native-sticky-notes-k0/macos-1000x680-dark-desktop-overflow.png) · [块类型](../artifacts/native-sticky-notes-k0/macos-1000x680-dark-desktop-block.png) |
| 1440 × 900 | 浅色 | [详情](../artifacts/native-sticky-notes-k0/macos-1440x900-light-library.png) · [块类型](../artifacts/native-sticky-notes-k0/macos-1440x900-light-library-block.png) | [窗口](../artifacts/native-sticky-notes-k0/macos-1440x900-light-desktop.png) · [块类型](../artifacts/native-sticky-notes-k0/macos-1440x900-light-desktop-block.png) |
| 1440 × 900 | 深色 | [详情](../artifacts/native-sticky-notes-k0/macos-1440x900-dark-library.png) · [块类型](../artifacts/native-sticky-notes-k0/macos-1440x900-dark-library-block.png) | [窗口](../artifacts/native-sticky-notes-k0/macos-1440x900-dark-desktop.png) · [块类型](../artifacts/native-sticky-notes-k0/macos-1440x900-dark-desktop-block.png) |

## 验证命令

从 `native/` 运行，使用 Go 1.27.3 与 NSGo 0.4.0。

```sh
go test . -run '^(TestNoteHostToolbarSharesSurface|TestNoteToolIconContrast)$' -count=1
go vet ./...
go test -race ./...

k0_stage=$(mktemp -d)
k0_mod=$(python3 scripts/prepare-nsgo.py "$k0_stage/sdk")
GOFLAGS="-modfile=$k0_mod -tags=canvepp_desktop" go vet ./...
GOFLAGS="-modfile=$k0_mod -tags=canvepp_desktop" go test -race ./...
k0_cases='^(TestNoteHostToolbarSharesSurface|TestNoteToolIconContrast|TestNativeNoteH1TitleAndToolbarTakeover|TestNativeH2NarrowToolbar|TestNativeH2LibraryReadOnlyImage|TestNativeH2NoteToolsAndPreview|TestNativeCanvasNoteLinkScreenshots|TestNativeNotesLibraryKeyboardAndSave|TestNativeNoteToolsTitleAndLink)$'
k0_screenshots=$(python3 -c 'import os, tempfile; print(os.path.relpath(tempfile.mkdtemp(), os.getcwd()))')
CGO_ENABLED=1 GOFLAGS="-modfile=$k0_mod -tags=canvepp_desktop" go tool nsgo test \
  -target macos -run "$k0_cases" -screenshots "$k0_screenshots" .

./scripts/build-macos.sh
./scripts/build-windows.sh
```

`k0_screenshots` 为原生截图暂存目录的相对路径。上表收录 K-0 用例的截图。

用 `go test -overlay` 将界面代码指向基线 `3c0d937` 后，`TestNoteHostToolbarSharesSurface` 返回 1。八个宿主子用例均复现独立底板，四个库详情用例均复现工具条位于色块外。最终源码中的两个 K-0 回归通过。

最终普通 SDK 与补丁 SDK 的 `go vet ./...` 和 `go test -race ./...` 均通过，主包竞态用时分别为 414.133 秒和 403.092 秒。普通 SDK 首轮在并发构建期间，已有千字草稿用例达到其写入等待超时。该用例单独复跑和最终全量复验均通过，测试超时配置沿用原值。AppKit 9 项通过，20 张 K-0 截图的像素尺寸与上表对应。

macOS arm64 与 Windows x64 打包脚本返回 0。macOS 深度签名和两端 ZIP 完整性检查通过。Windows 应用为 x86-64 GUI 可执行文件，NSIS 安装包已生成。

## 未验证

- macOS 打包应用中的真人窗口操作、跨窗焦点、实体键鼠与触控板。AppKit 检查用测试宿主与事件注入。
- macOS 拼音和五笔候选窗口、组字及上屏撤销。
- Windows 安装与运行，含窗口外观、DPI、键盘焦点和微软拼音。
- 跨桌面空间、全屏和多屏窗口行为。

## 合并接点

- K-1 接入便签皮肤后，便签容器负责连续底面，编辑工具条继续透明，选项弹层使用实色。同步保留 `docs/interface-design.md` 的便签工具条规则与皮肤规则。
- `native/notes_library.go` 的 `noteLibraryBody` 包含工具条、正文和编辑覆盖层。涉及该容器的改动须保留正文偏移和共享的 12 pt 水平内边距。
- NSGo 控件如需合并 `native/internal/nsview/view.go` 或 `style.go`，保留便签工具按钮可覆盖禁用态不透明度的入口。
