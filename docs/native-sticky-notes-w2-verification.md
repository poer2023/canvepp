# W-2 全局快捷键快速记录

## 验收合同

- 在「设置 → 通用 → 便签」用开关启停全局快捷键，在同一行显示组合键和注册状态。「修改」只接受带修饰键的组合，Esc 取消。下一行可选择跟随上次打开的画布或固定某张。使用原生设置控件及浅色、深色正文面。
- 在另一应用位于前台时触发，500 ms 内应可在鼠标所在屏幕偏上的空白浮窗输入。主窗口保持隐藏或在原处。首次输入在目标画布视口中心附近创建节点，落点沿 260 × 220 网格螺旋搜索。未输入就关闭应保留零个节点、草稿、窗口记录与撤销步骤。
- 画布已满或已有 12 张浮窗时显示独立的短时文字提示。窗口打开后画布才满时，浮窗保留正文、显示错误并允许重试。
- 用隔离资料库验收。在 1000 × 680 和 1440 × 900 下检查两种主题。核对冲突、关闭和重新启用，并用真实系统键路验证后台触发。

## 平台和数据

- macOS 用 NSGo 的 Carbon 后端并为快速记录启用 `kEventHotKeyExclusive`。平台返回 `eventHotKeyExistsErr` 时显示「被占用」。本机探针观察到 Carbon 允许先存在普通的非独占注册时再申请独占注册。系统报告独占冲突时才显示「被占用」。不带 SDK 构建补丁的 macOS 开发构建沿用 NSGo 的普通注册，安装包使用补丁。Windows 则使用 NSGo 的 `RegisterHotKey` 后端。
- 热键配置保存在 `native_meta` 的 `quick_note_hotkey` 条目中。注册属于应用作用域，关闭设置窗口、隐藏主窗口和释放快捷键时都能保留已打开的便签。显式退出和关闭快捷键时注销。
- 固定画布不可用时依次检查当前及上次保存的画布、最近更新的未删除画布，最后创建「快速记录」。悬浮窗与节点都满时优先提示窗口上限。使用非激活小浮窗反馈上限，禁用系统通知时仍能显示。
- 快速记录复用 W-1 编辑器与 N-3 草稿路径。首次输入写入一个「新建」命令，正文提交单独进入撤销栈。打开空窗口时只预留 ID 与位置。达到节点上限时保留编辑器内容，释放容量后可重试保存。

## 已验证

环境为 Apple M4、macOS arm64、Go 1.27.3、NSGo 0.2.0。

- AppKit 设置测试验证普通按键不会修改组合、Option + J 可以录制、Esc 取消、开关禁用，以及固定画布选择。相应的纯 Go 测试覆盖配置往返、系统冲突状态及注销、画布回退、网格落点、空窗关闭、节点数和窗口数上限，以及触发之后才满时重试与保存正文。
- 独立进程占用默认组合后，真实 Carbon 后端返回 `-9878`，Canvepp 状态为「被占用」。释放组合并重新注册后，从其他应用位于前台发出 `CGEventPost`，393.3 ms 后确认便签的 `NsgoTextView` 获得原生焦点，主窗口仍隐藏。继续发送系统字符，无需点击编辑器。关闭后隔离 SQLite 确认固定画布有一张便签，原画布无新增。一次较早的字符注入未上屏，该轮快捷键触发和焦点检查仍通过。 [最终后台回执](../artifacts/native-sticky-notes-w2/receipt-native.txt) · [字符注入探针](../artifacts/native-sticky-notes-w2/receipt-native-key-probe.txt)
- 500 个密集便签中的空位搜索基准约 92 µs/op。该项测量画布落点搜索。 [基准回执](../artifacts/native-sticky-notes-w2/benchmark.txt)

| AppKit 窗口 | 浅色 | 深色 |
| --- | --- | --- |
| 1000 × 680 | [设置](../artifacts/native-sticky-notes-w2/macos-1000x680-light-settings.png) | [设置](../artifacts/native-sticky-notes-w2/macos-1000x680-dark-settings.png) |
| 1440 × 900 | [设置](../artifacts/native-sticky-notes-w2/macos-1440x900-light-settings.png) | [设置](../artifacts/native-sticky-notes-w2/macos-1440x900-dark-settings.png) |

从 `native/` 运行以下命令。

```sh
go vet ./...
go test -race ./...
go test -run '^$' -bench '^BenchmarkQuickNotePositionDenseCanvas$' -benchmem -count=1 .
./scripts/build-macos.sh
./scripts/build-windows.sh

w2_stage=$(mktemp -d)
w2_mod=$(python3 scripts/prepare-nsgo.py "$w2_stage")
GOFLAGS="-modfile=$w2_mod -tags=canvepp_desktop" go tool nsgo test -target macos \
  -run '^Test(NativeQuickNoteSettingsScreenshots|QuickNoteSettingsRecorder)$' \
  -screenshots ../artifacts/native-sticky-notes-w2 .
CGO_ENABLED=0 GOFLAGS="-modfile=$w2_mod -tags=canvepp_desktop" go build -o "$w2_stage/canvepp" .
python3 ../artifacts/native-sticky-notes-w2/run-native-receipt.py
```

[竞态](../artifacts/native-sticky-notes-w2/race.txt) · [AppKit](../artifacts/native-sticky-notes-w2/appkit.txt) · [macOS 构建](../artifacts/native-sticky-notes-w2/build-macos.txt) · [Windows 构建](../artifacts/native-sticky-notes-w2/build-windows.txt)

## 未验证的实机项与复验步骤

1. **macOS 实体键盘、无输入监控授权和多屏。** 本地验收宿主的输入监控预检为 `true`。用构建出的应用和新的 `--data-dir`，关闭助手三击空格并保持该验收应用的输入监控权限关闭。在 Finder 或其他应用位于前台时，把鼠标移到副屏，按 Command + Option + N 并立即键入。确认副屏上半部出现便签，主窗口保持原状。关掉无文字的第二张浮窗，核对画布节点数不变。
2. **Windows 实机、托盘与占用。** 在 Windows 解压构建 ZIP，从 PowerShell 用独立 `--data-dir` 启动。关闭主窗口到托盘后把记事本放在前台，实体键盘按 Ctrl + Alt + N 并立即输入。用另一个程序先以 `RegisterHotKey` 占用同组键，核对「被占用」，释放后将快速记录开关关开再触发。多显示器下分别检查不同 DPI。
3. **真实输入法。** 两个平台的悬浮便签用系统拼音分别输入、切换候选、上屏后关闭。重新打开目标画布核对保存结果。AppKit 与 CGEvent 验收使用注入字符。
4. **上限提示的可见性。** 先打开 12 张浮窗，或用 500 节点的隔离画布作为固定目标，从另一应用触发。核对主窗口保持原状、背景仍有焦点、短时提示可读。先开启一张空窗再把目标画布填满，检查窗口的正文与重试流程。
5. **合入后资料库核对。** 按通用验收由主控处理。

## 合并注意点

- `main.go` 保留恢复完成后注册，以及显式退出保存成功后注销的顺序。窗口上限触发后，若有已输入的未落盘内容，退出失败分支必须重新解锁编辑器。
- `note_window.go`、`note_window_view.go` 与 `canvas_note_edit.go` 共享 W-1／N-3 生命周期。保留 `edit.placing` 对空白浮窗的窗口表写入、画布同步和草稿提交的控制。
- `native/patches/nsgo-0.2.0-quick-note-hotkey.patch` 由现有 SDK 准备脚本自动载入。独占选项仅由快速记录请求。三击空格继续使用原实现，Adobe 快捷键继续使用原来的注册选项。
