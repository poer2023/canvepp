# F-1 桌面便签窗口验证

基线 `5e4b2dd`。macOS arm64，Go 1.27.3，NSGo 0.2.0。每个测试进程均使用独立临时 `--data-dir`，测试内容均为合成便签。

## 验收合同

保留画布「钉到桌面」命令、窗口工具条、正文和配色。钉到桌面及快速记录生成独立的原生窗口。置顶窗口比工作区层级高，主窗口关闭后继续显示。窗口真实挂载前，画布图钉与持久化打开状态保持关闭。挂载失败时显示错误，并释放本次打开占用的窗口名额。使用 1000×680 或 1440×900 的工作区观察深浅两种配色。

## 复现与根因

用 `./scripts/build-macos.sh` 构建并解压基线与修复版，使用 `--import-only --import-sticky-notes` 为各自新建的库导入一张 240×200 奶黄便签。临时 Go 构建覆盖增加 `--f1-drive`，用于在隔离进程中露出原画布工具栏及调用几何、生命周期和快速记录入口。两版都保留正式构建标签、桌面补丁、链接应用 ID 和 `.app` 布局，覆盖也未修改钉图按钮、窗口选项或 SDK。通过 `agent-desktop` 的 AXPress 执行实际的「钉到桌面」按钮，随后按测试 PID 枚举 `CGWindowListCopyWindowInfo(.optionAll)`。该启动覆盖未提交。

基线执行按钮后，SQLite 已有 `open=1, pinned=1, x=1148, y=353, width=240, height=200`。WindowServer 在画布动作结束后只列出主窗口和辅助窗口。对比调用直接从存活的应用作用域打开同一节点，得到在屏的 240×200 窗口，层级 3、透明度 1。由临时作用域调用并立即释放该作用域时，调用返回成功且 SQLite 保留 `open=1`，新窗口却未能挂载。原版无覆盖安装包使用含打开记录的全新隔离库时也能恢复窗口。用户试用库中另一项重启异常超出该控制实验的证据范围。 [各阶段的 WindowServer 数据](../artifacts/native-sticky-notes-f1/windowserver.jsonl)

NSGo 0.2.0 的 `core.Scope.OpenWindow` 使用 `cx.current()`，由正在执行的回调所有者管理窗口。画布工具栏随着渲染和焦点变化卸载，临时所有者释放时便签的窗口树一并释放。`Window.Closed()` 和 `Window.Visible()` 读取的是 NSGo 内部状态。在平台挂载前写入 `note_windows` 会把一次排队的打开请求记录为成功。

窗口创建和关闭回调注册现在都在 `ApplicationScope.Run` 中执行。等待该窗口从平台收到首个非空 `WindowFrame` 后才显示画布图钉并写入 `open=1`。AppKit 在应用定位前即可回传临时初始坐标，因此首个回报只确认挂载，保留请求的位置与尺寸，后续几何回报继续走原防抖保存。3 秒上限只回收没有确认的请求和报告错误。正常的窗口显示由原有 Show 和 Focus 调用立即发出。意外销毁会清除打开状态。恢复过程中挂载失败会关闭遗留的打开标志，保留位置、尺寸和置顶偏好。

W-1 的生命周期脚本使用 `go build -overlay`，没有 NSGo 桌面补丁、`canvepp_desktop` 标签或打包的 `nsgo.yaml` 应用元数据。它从 `a.win.Update` 调用窗口恢复与重新打开，拥有者是工作区窗口作用域。截图和按键测试另外使用带补丁的 AppKit 宿主，直接挂载 `noteWindowView`。两种测试都对各自的窗口、布局和会话提供了证据，工具栏临时作用域的生命周期未进入测试。设置窗和助手输入条同样先创建隐藏窗口再 Show。设置窗保留系统窗口框架，助手复用无边框窗口，并在 macOS 调整桌面空间和初始输入焦点。对照实验中保持便签自己的这些选项，以触发回调的所有者为变量。 [W-1 验证记录](native-sticky-notes-w1-verification.md)

## 打包验证

| 动作 | 结果 |
| --- | --- |
| 在 1000×680 深色工作区按「钉到桌面」，随后卸载工具栏 | 240×200 便签仍在屏幕上，层级 3、透明度 1。底色、正文和按钮可辨认。 [截图](../artifacts/native-sticky-notes-f1/macos-dark-pin.png) |
| 未改启动流程的包，从 1440×900 浅色工作区恢复 | 便签在 `(928, 298)`，尺寸 240×200，层级 3、透明度 1。 [截图](../artifacts/native-sticky-notes-f1/macos-light-restore.png) |
| 用原生 `SetFrame` 调为 `(940, 302, 358, 261)`，连续关闭和打开两次 | 两次关闭均无在屏便签。两次打开后的 WindowServer 实际坐标和尺寸都精确恢复，SQLite 状态与之对应。 |
| 关闭主窗口，再编辑浮窗会话 | 主窗口退出在屏列表，便签继续在屏。通过同一个便签编辑会话提交并写回所属画布，正文为 `F-1 edit while the main window is closed.`。 [关窗时截图](../artifacts/native-sticky-notes-f1/macos-main-closed.png) |
| 退出后用无启动覆盖的修复包重新打开同一隔离库 | 重启前后的实际边界和 SQLite 均为 `(940, 302, 358, 261)`，四项几何误差均为 0 pt，恢复了编辑后的正文。 [截图](../artifacts/native-sticky-notes-f1/macos-restart.png) |
| 关闭主窗口后走快速记录入口 | 临时库配置的 Ctrl+Alt+Shift+N 返回 `registered`。直接调用该绑定的 `quickNote`，新增在屏的 240×200 浮窗，层级 3、透明度 1，主窗继续隐藏。 [截图](../artifacts/native-sticky-notes-f1/macos-quick-note.png) |

连续两次关开、关闭主窗后编辑和重启的对比都使用同一组明确设置的几何。按键探针没有产出可确认的正文修改，正文写回取自便签会话的提交。 [窗口数据](../artifacts/native-sticky-notes-f1/windowserver.jsonl)

## 回归测试

单元测试覆盖打开确认前的画布状态和写入拦截、打开失败时清除恢复记录、错误通知以及窗口状态写入被 SQLite 拒绝。AppKit 原生回归用独立测试子进程启动 NSGo，在短生命周期作用域里进入原浮窗打开流程，再释放该作用域。断言真实 `NSWindow` 可见、WindowServer 编号有效、窗口层级为浮动、SQLite 显示打开，并检查首次打开写入未覆盖保存坐标。用基线窗口实现跑原生窗口断言时，测试因找不到可见窗口而失败。 [回归源码](../native/note_window_appkit_test.go)

从 `native/` 执行。

```sh
go vet ./...
go test -race ./...
./scripts/build-macos.sh
./scripts/build-windows.sh
go test -run '^$' -bench '^BenchmarkCanvasNotePaint300$' -benchmem -benchtime=1s -count=1 .
go test ./internal/noteview -run '^$' -bench '^BenchmarkEditorSingleKey$' -benchmem -benchtime=1s -count=1

f1_stage=$(mktemp -d)
f1_mod=$(python3 scripts/prepare-nsgo.py "$f1_stage")
GOFLAGS="-modfile=$f1_mod -tags=canvepp_desktop,canvepp_note_window_test" \
  go test -v -run '^TestNativeNoteWindowSurvivesTriggerDisposal$' .
GOFLAGS="-modfile=$f1_mod -tags=canvepp_desktop" \
  go tool nsgo test -target macos -run '^TestNativeNoteWindow(EditingKeys|Screenshots)$' \
  -screenshots ../artifacts/native-sticky-notes-f1-w1-smoke .
```

`go vet ./...`、全量竞态测试、两端官方构建、macOS 签名校验、AppKit 回归及 W-1 的两个 AppKit 测试均通过。Windows 产出了 ZIP 和 NSIS 安装程序。两项已有基准通过，300 张便签绘制 CPU p95 为 2.56 ms，单键 p95 为 0.84 ms（64 KiB／600 块）和 1.23 ms（8 KiB／单块）。 [命令结果](../artifacts/native-sticky-notes-f1/verification-tests.txt)

## 未验证

- 试用实例上一条 `open=1` 记录为何没有在其重启后恢复。隔离库的原版和修复版均成功恢复提供的几何。
- 实体鼠标悬停、右键菜单、拖动和缩放，主窗关闭后通过实体键盘或输入法输入，默认 Cmd+Alt+N 的物理触发。
- macOS 拼音和五笔、候选窗、桌面空间切换、全屏与多显示器。
- Windows 的窗口创建、快捷键、任务栏、置顶、多屏和编辑运行时行为。

## 合并

F-1 未改 `nsdesk/window.go`、SDK 补丁或模块版本。NSGo 升级需保留 `ApplicationScope.Run` 作为应用级所有者的语义，及新窗口平台挂载后的初次几何回传。合并时在升级版重跑真实窗口回归和打包验证。
