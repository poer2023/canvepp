# H-1 桌面便签与自动保存

## 界面验收合同

顶栏空白与标题可拖动，双击标题可改名，按钮独立响应。桌面窗口和「全部便签」的工具条使用便签墨色与同色系底板，图钉只用于置顶。正文或工具条请求编辑时，原宿主先保存，交接失败时保留原编辑内容并显示错误。原宿主显示当前正文。正文和标题在停止输入约 800 ms 后提交，状态反映实际保存阶段。六周月历的最后一行完整可达。

以原项目便签窗口、G-5／G-6 工具条和 G-7 月历为对照。使用临时夹具覆盖 1000 × 680、1440 × 900 与浅深主题。

## 反馈与证据

| 反馈 | 修复与验证 |
| --- | --- |
| ① 桌面便签无法拖动 | 顶栏空白用原生窗口拖动。标题用超过 3 pt 的指针位移移动窗口，双击打开标题输入。AppKit 测试断言拖动后窗口坐标改变，双击可以输入标题。 |
| ① 工具按钮变灰 | 窗口顶栏用便签墨色。桌面窗口与「全部便签」的工具条底色混入 7% 墨色，交互态使用同一色系。单测覆盖七种便签色与明暗主题，下表展示窄工具菜单和展开工具条。 |
| ① 钉到桌面后应用内按钮不可用 | 正文、标题和工具条可请求接管。原宿主保存成功后切为只读预览，显示接管方尚未提交的正文。单测覆盖窗口 → 便签库 → 画布 → 窗口、注入保存错误与重试。AppKit 验证从窗口接管后，便签库工具条的首个任务列表命令会执行。随后聚焦窗口正文可取回会话。 |
| ② 钉到桌面与置顶图标相同 | 桌面状态、操作与恢复设置共用 Lucide `picture-in-picture-2`。取消钉到桌面使用选中态，置顶继续使用图钉。单测断言图标不同，下表可对照窗口置顶和便签库桌面状态。 |
| ⑥ 底部始终显示「保存中」 | 正文与标题静置 800 ms 提交到 `notes`，正文的 500 ms 恢复草稿仍保留。保存后清除匹配草稿，界面重新绘制真实保存状态。单测覆盖三宿主和标题失败重试，AppKit 验证从「保存中」切换到「已保存」。 |
| 月历第六行底部缺失 | 月历网格作为单个完整内容放入滚动区，补齐底边和左边。AppKit 验证 2026 年 8 月的第六周可见，8 月 31 日可点击。 |

连续自动保存合并进同一条已提交撤销记录。失焦、提交快捷键、交接和其他历史操作会结束该组。自动保存沿用临时草稿和版本检查，同一次提交写入正文与标题并删除匹配的草稿行。编辑器原有文字撤销分组继续独立工作。

## AppKit 截图

| 工作区 | 浅色 | 深色 |
| --- | --- | --- |
| 1000 × 680 | [桌面便签 240 × 200](../artifacts/native-sticky-notes-h1/macos-1000x680-light-desktop.png) · [月历](../artifacts/native-sticky-notes-h1/macos-1000x680-light-calendar.png) | [桌面便签 240 × 200](../artifacts/native-sticky-notes-h1/macos-1000x680-dark-desktop.png) · [月历](../artifacts/native-sticky-notes-h1/macos-1000x680-dark-calendar.png) |
| 1440 × 900 | [桌面便签 475 × 300](../artifacts/native-sticky-notes-h1/macos-1440x900-light-desktop.png) · [月历](../artifacts/native-sticky-notes-h1/macos-1440x900-light-calendar.png) | [桌面便签 475 × 300](../artifacts/native-sticky-notes-h1/macos-1440x900-dark-desktop.png) · [月历](../artifacts/native-sticky-notes-h1/macos-1440x900-dark-calendar.png) |

## 验证命令

从 `native/` 运行，Go 1.27.3 和 NSGo 0.4.0。

```sh
go vet ./...
go test -race ./...
go test . -run 'TestNote(Autosave|EditorHandoff|TitleAutosave|TitleDrag|ToolsUse)' \
  -bench '^(BenchmarkNoteAutosaveCommit|BenchmarkGlobalNoteProjection300)$' -benchmem -benchtime=1s -count=1 -cpu=1

h1_stage=$(mktemp -d)
h1_mod=$(python3 scripts/prepare-nsgo.py "$h1_stage/sdk")
GOFLAGS="-modfile=$h1_mod -tags=canvepp_desktop" go vet ./...
GOFLAGS="-modfile=$h1_mod -tags=canvepp_desktop" go test -race ./...
CGO_ENABLED=1 GOFLAGS="-modfile=$h1_mod -tags=canvepp_desktop" go tool nsgo test \
  -target macos -run '^(TestNativeNoteH1.*|TestNativeNoteWindowEditingKeys|TestNativeNotesLibraryKeyboardAndSave|TestNativeNoteToolsTitleAndLink)$' \
  -screenshots ../artifacts/native-sticky-notes-h1 .
CGO_ENABLED=1 GOFLAGS="-modfile=$h1_mod -tags=canvepp_desktop" go test \
  -tags canvepp_note_window_test -run '^TestNativeNoteWindowSurvivesTriggerDisposal$' .
./scripts/build-macos.sh
./scripts/build-windows.sh
```

普通与补丁模式的 `go vet ./...` 和 `go test -race ./...` 均通过，主包竞态测试分别耗时 215.056 秒和 208.017 秒。AppKit 宿主 5 项通过，独立进程的真实 NSWindow 打开及生命周期检查通过。macOS arm64 与 Windows x64 构建脚本均返回 0。macOS 签名、两份 ZIP 完整性检查以及 Windows NSIS 安装包生成通过。Apple M4 单逻辑处理器下，约 14 KiB 正文的草稿与自动提交链为 0.465 ms/op，300 张画布引用投影为 0.058 ms/op。基准排除了 800 ms 防抖等待，包含 SQLite 执行与 Go 端提交处理。

## 未验证

- macOS 打包应用的真人键鼠、触控板和输入法。AppKit 测试注入了鼠标与键盘事件。
- macOS 的多屏、桌面空间、全屏切换，以及 VoiceOver 实际朗读。
- Windows 安装后窗口拖动、焦点、微软拼音、多 DPI 与 Narrator。

测试使用隔离夹具。便签资料库与应用进程沿用任务指定的隔离边界。

## 合并接点

- H-2 在 `native/note_toolbar.go` 接入 `noteToolSurface{Background, Ink}`。保留工具按钮和菜单调用 `useNoteEditor` 的入口、便签色反馈以及零值的画布外观。H-1 也更新了旧标题键盘用例，标题 Esc 提交。
- 其他修改便签详情和图标的分支须保留 `native/notes_library.go` 的只读预览与接管入口、共享状态行和 `note-pin`／`note-unpin` 图标的桌面语义。
- 若另有日历改动，保留 `native/notes_library_calendar.go` 中完整滚动内容和月格边框。合并 `docs/interface-design.md` 时保留 H-1 的编辑交接、颜色、快捷键和保存状态约定。
