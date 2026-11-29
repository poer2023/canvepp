# G-6 全部便签验收

「全部便签」接在「全部图片」下方，沿用同级标题行和扁平图标。列表和编辑区独立滚动，编辑区顶行保留便签颜色入口，列表可筛选、搜索、排序和用键盘浏览。回收站的恢复与永久删除位于便签详情，永久删除就地说明便签和关联画布的后果。日历与关系图在视图菜单中保留位置。

验收涵盖 1000 × 680 和 1440 × 900 的浅深主题、呈现完整标题、正文保存及错误、两种撤销范围、从便签定位画布卡片和独立 Markdown 导出。设置检查默认尺寸、字号与启动恢复。自动验收采用临时资料库，覆盖普通 SDK 与补丁 SDK 的 vet、竞态测试、AppKit 截图和两端构建。

## 实现与合并接点

- 列表沿用中文、英文与拼音本地匹配。统计采用当前画布引用，保存队列尚未落盘的卡片也立即计入。永久删除确认还计入画布回收站里的卡片。
- 正文和标题随页面导航、切换便签及关闭工作区提交。写入失败时保留草稿和当前页面，可原地重试。桌面窗口持有编辑会话期间，列表详情显示已保存的内容和桌面状态。
- 放到画布后，点击提示中的定位按钮或详情中的画布行可选中并定位卡片。导出在所选目录下创建独立文件夹，收录活动便签、可读取的图片和索引。附件读取失败会清理此次导出的文件夹。便签回收站留在资料库中。
- 新便签默认 240 × 200 pt，正文字号默认 14 pt。可设宽度 220–720 pt、高度 160–960 pt、正文字号 10–26 pt。共有样式读取当前资料库的字号偏好，已有卡片保留自身尺寸。
- G-5 工具条接入 `noteLibraryEditorToolbar`，可继续使用本页的编辑会话、颜色工具位与图片解析回调。G-7 通过 `noteLibraryMode` 和页内内容分派接入；`changeNoteLibraryMode` 会先提交当前草稿。普通与补丁构建的基线是 Go 1.27.3、NSGo 0.4.0。

## AppKit 截图

以下截图由原生测试宿主渲染，测试资料均为临时夹具。

| 窗口 | 浅色 | 深色 |
| --- | --- | --- |
| 1000 × 680 | [全部便签](../artifacts/native-sticky-notes-g6/macos-1000x680-light-notes.png) · [便签设置](../artifacts/native-sticky-notes-g6/macos-1000x680-light-settings.png) | [全部便签](../artifacts/native-sticky-notes-g6/macos-1000x680-dark-notes.png) · [便签设置](../artifacts/native-sticky-notes-g6/macos-1000x680-dark-settings.png) |
| 1440 × 900 | [全部便签](../artifacts/native-sticky-notes-g6/macos-1440x900-light-notes.png) · [便签设置](../artifacts/native-sticky-notes-g6/macos-1440x900-light-settings.png) | [全部便签](../artifacts/native-sticky-notes-g6/macos-1440x900-dark-notes.png) · [便签设置](../artifacts/native-sticky-notes-g6/macos-1440x900-dark-settings.png) |

## 验证命令

从 `native/` 运行。源码验收在 `f2a4642` 上完成。

```sh
go vet ./...
go test -race ./...
go test -run '^(TestNotesLibraryPurgeConfirm|TestNoteLibrary)' \
  -bench '^BenchmarkNoteLibraryFilter1000$' -benchmem -count=1 .

g6_stage=$(mktemp -d)
g6_mod=$(python3 scripts/prepare-nsgo.py "$g6_stage/sdk")
GOFLAGS="-modfile=$g6_mod -tags=canvepp_desktop" go vet ./...
GOFLAGS="-modfile=$g6_mod -tags=canvepp_desktop" go test -race ./...
CGO_ENABLED=1 GOFLAGS="-modfile=$g6_mod -tags=canvepp_desktop" go tool nsgo test \
  -target macos -run '^(TestNativeNotesLibrary.*|TestNotesLibraryPurgeConfirm)$' \
  -screenshots ../artifacts/native-sticky-notes-g6 .
./scripts/build-macos.sh
./scripts/build-windows.sh
```

普通与补丁 SDK 均通过 `go vet ./...` 和 `go test -race ./...`。最终主包用时分别为 267.095 秒和 263.193 秒。macOS 与 Windows 构建脚本均返回 0。macOS 深度签名与两份 ZIP 的完整性检查通过，Windows NSIS 安装包已生成。

单测覆盖混合拼音和中英文检索、三种排序、引用统计、避开占用位置、画布定位、撤销删除、永久删除确认、Markdown 图片内容和路径保护、导出失败清理，以及偏好持久化和编辑保存失败后重试。AppKit 三项通过，覆盖方向键焦点、正文与标题提交、两处撤销、回收站以及截图。1000 张便签混合拼音搜索及标题排序基准为 1.449 ms/op。

## 未验证

- 打包版真实窗口的实体键鼠及触控板，系统菜单、目录选择器以及跨应用剪贴板。
- macOS 拼音、五笔和 Windows 微软拼音的组字、候选窗、上屏与撤销。
- 桌面便签在多屏、全屏和不同桌面空间中的行为。
- Windows 安装后的渲染、快捷键、窗口交互与多 DPI。

## 改动文件

- `native/notes_library.go`、`notes_library_model.go`、`notes_library_session.go`、`notes_library_actions.go`、`notes_library_export.go` 和 `notes_library_settings.go`。
- `native/notes_library_test.go` 和 `notes_library_ui_test.go`。
- `native/app.go`、`native/main.go`、`native/sidebar.go`、`native/settings.go`、`native/note.go`、`native/clipboard.go`、`native/note_link.go` 和 `native/workspace_controls.go`。
- `native/internal/notedoc/markdown.go`、`native/internal/noteview/layout.go` 和 `native/internal/nsview/controls.go`。
- `docs/interface-design.md`、本验证记录及上表的八张 AppKit 截图。
