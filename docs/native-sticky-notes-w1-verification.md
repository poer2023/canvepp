# W-1 桌面便签窗口验证

基线为 `bacfda9`。环境为 Apple M4、macOS arm64、Go 1.27.3 与 NSGo 0.2.0。应用验证使用独立的 `--data-dir`。 [设计和验收合同](../designs/canvepp-note-window/README.md)

## 编辑与数据

- 画布内编辑和浮窗复用 `noteEditSession`。草稿写入有 500 ms 防抖。提交捕获正文快照，经所属画布的 `CommitNoteDraft` 进入撤销栈。两次提交之间的输入各占一步，即使第一次写入仍在进行。
- 试过浮窗输入、富文本撤销重做、Command + Enter 保存后继续输入、Esc 保存和释放正文焦点、Tab 移到顶栏并提交。切换当前画布后，保存只改写原画布，原画布得到三个可撤销命令。
- 测试验证重复打开时使用现有编辑器、改色和尺寸同步、画布撤销及重做后重载正文、撤销时丢弃过时的在途草稿、删除至回收站时关闭浮窗。永久删除清理继续由 `TestNotePurgeRemovesSideRecordsAndBlocksLateWrites` 覆盖。
- 100 次合成位置与尺寸通知防抖成一次窗口表更新。设置默认恢复窗口，关闭后重启保留设置并清理不存在的节点记录。第 13 个窗口被拒绝，快速记录入口不留下空节点。SQLite 触发器验证草稿写入失败会阻止退出，重试后只生成一步撤销。

## AppKit 渲染

| 主窗口 | 浅色 | 深色 |
| --- | --- | --- |
| 1000 × 680 | [画布](../artifacts/native-sticky-notes-w1/macos-1000x680-light-canvas.png) · [220 × 160 浮窗](../artifacts/native-sticky-notes-w1/macos-220x160-light-note.png) | [画布](../artifacts/native-sticky-notes-w1/macos-1000x680-dark-canvas.png) · [220 × 160 浮窗](../artifacts/native-sticky-notes-w1/macos-220x160-dark-note.png) |
| 1440 × 900 | [画布](../artifacts/native-sticky-notes-w1/macos-1440x900-light-canvas.png) · [240 × 200 浮窗](../artifacts/native-sticky-notes-w1/macos-240x200-light-note.png) | [画布](../artifacts/native-sticky-notes-w1/macos-1440x900-dark-canvas.png) · [240 × 200 浮窗](../artifacts/native-sticky-notes-w1/macos-240x200-dark-note.png) |

## 原生窗口和常驻内存

后台测试进程创建 12 个实际 AppKit 窗口。用 NSGo 调整其中一个窗口到 `(136, 94, 358, 261)` pt，连续关开两次并重启进程，四项几何误差均为 0 pt。调用原生主窗口关闭后，12 个浮窗保持打开，再编辑其中一个窗口的正文。重启后该正文已写入，12 个窗口全部恢复。 [原生窗口日志](../artifacts/native-sticky-notes-w1/receipt-native.txt)

F-1 复测明确了这份记录的覆盖范围。生命周期脚本用 `go build -overlay` 生成未打包、未应用桌面补丁、独立应用 ID 的进程。启动覆盖先显示主窗口，再经 `a.win.Update` 调用恢复和开关入口。编辑通过直接调用便签会话完成。截图与按键测试则由 AppKit 测试宿主直接挂载便签视图。这两条路径均绕过画布工具栏命令的临时所有者。后续在正式打包配置中走该命令时，发现窗口随所有者回收，SQLite 却留下打开记录。 [F-1 的根因与打包验证](native-sticky-notes-f1-verification.md)

`--receipt` 的常驻内存基线取自同一进程打开首个浮窗前，末值取自应用退出流程开始保存后。使用 12 张约 1.9 KiB 的合成便签，主窗口为 1000 × 680 pt。

| 运行 | 基线 | 12 窗口 | 增量 |
| --- | ---: | ---: | ---: |
| [首次](../artifacts/native-sticky-notes-w1/receipt-initial.json) | 152,059,904 B | 187,957,248 B | 34.2 MiB |
| [重启](../artifacts/native-sticky-notes-w1/receipt-restart.json) | 149,585,920 B | 195,395,584 B | 43.7 MiB |

## 验证命令

从 `native/` 执行。

```sh
go vet ./...
go test -race ./...
./scripts/build-macos.sh
./scripts/build-windows.sh
go test -run '^$' -bench '^BenchmarkCanvasNotePaint300$' -benchmem -benchtime=1s -count=1 .
go test ./internal/noteview -run '^$' -bench '^BenchmarkEditorSingleKey$' -benchmem -benchtime=1s -count=1

w1_stage=$(mktemp -d)
w1_mod=$(python3 scripts/prepare-nsgo.py "$w1_stage")
GOFLAGS="-modfile=$w1_mod -tags=canvepp_desktop" go tool nsgo test -target macos \
  -run '^TestNativeNoteWindow(EditingKeys|Screenshots)$' \
  -screenshots ../artifacts/native-sticky-notes-w1 .
python3 ../artifacts/native-sticky-notes-w1/run-receipt.py
```

全量竞态检查及 `go vet` 均退出 0。AppKit 两项通过，产出八张截图。macOS arm64 通过构建和签名校验。Windows x64 构建产生 ZIP 与 NSIS 安装包。 [竞态](../artifacts/native-sticky-notes-w1/race.txt) · [AppKit](../artifacts/native-sticky-notes-w1/appkit.txt) · [macOS 构建](../artifacts/native-sticky-notes-w1/build-macos.txt) · [Windows 构建](../artifacts/native-sticky-notes-w1/build-windows.txt)

300 张画布便签的绘制 CPU p95 为 2.38 ms。离屏编辑器单键 p95 为 1.23 ms（64 KiB／600 块）和 1.82 ms（8 KiB／单块）。 [画布基准](../artifacts/native-sticky-notes-w1/benchmark-canvas.txt) · [编辑器基准](../artifacts/native-sticky-notes-w1/benchmark-editor.txt)

## 未验证

- macOS 实际切换桌面空间和穿越其他应用的全屏空间。实现使用 NSGo 0.2.0 的 `WindowWorkspacesAll`。
- macOS 安装包在前台的实体鼠标拖动、键盘、双击聚焦和应用之间焦点切换。窗口生命周期与几何来自后台原生进程，文本快捷键与布局来自 AppKit 测试宿主。
- macOS 与 Windows 的真实系统输入法、候选窗和组字上屏。
- Windows 实机任务栏、全局置顶、拖动缩放、DPI 切换、主窗口关闭和重启恢复。
- 合入后正式资料库只读核对由主控安排。

## 合并与 W-2

- `canvas.go` 的修改位于右键菜单、便签绘制分支和 `performanceReceipt`。与 N-5 合并时保留浮窗右键命令和便签图钉。N-5 的浮动工具栏可以直接调用下列接口。
- `canvas_note_edit.go` 的共享改动集中在会话初始化与草稿提交、`beginCanvasNote` 聚焦分支、`canvasHistory`、任务复选框和绘制正文选择。N-5 应保留 `insertCanvasNote`、`a.notes.color` 和 `canvasNoteColorKey` 的现有入口。N-6 如改动应用的画布变更回调，保留 `syncNoteWindows`。
- `main.go` 的恢复入口位于主窗口关闭处理器安装之后。合入 W-2 时保留显式退出下的锁定、提交、刷新窗口记录和关闭顺序。

在 UI 线程调用 `OpenNoteWindow(canvas *Editor, nodeID string) error`、`CloseNoteWindow(nodeID string)` 与 `IsNoteWindowOpen(nodeID string) bool`。W-2 调用 `NewNoteWindow(canvas *Editor, at Point) (nodeID string, err error)`。传入目标画布及画布世界坐标，返回新建节点 ID。成功时打开并聚焦浮窗。
