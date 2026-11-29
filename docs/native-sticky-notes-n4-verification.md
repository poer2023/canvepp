# N-4 便签尺寸验收

基线为 `feature/sticky-notes` 的 `66e4760`。验证环境为 macOS arm64、Apple M4、Go 1.27.3、NSGo 0.2.0。原生窗口使用测试夹具，保存与回读使用临时资料库。

## 验收合同

单选一张未锁定便签时，在右边中点、下边中点和右下角显示手柄。便签短边小于 48 屏幕像素时隐藏手柄。三处显示对应的调整光标和「拖动调整大小」气泡。手柄及命中区使用固定屏幕尺寸。 [视觉和指针](interface-design.md#调整便签尺寸)

左上角固定，拖动实时重排。右边调整宽度（160–720 pt），下边调整高度（120–960 pt），右下角同时调整两边。松手把尺寸作为一次便签编辑保存，可一步撤销和重做。Esc 恢复原尺寸并保留单选。 [画布尺寸合同](native-canvas-restore.md#便签尺寸)

## 已验证

- 新增测试覆盖三个方向及各自上下限、缩放下的固定命中区、48 px 边界、位置与布局锁定、多选、图片节点、旧便签默认尺寸、原位置及正文保留、一步撤销和重做。
- 在 NSGo 画布视图检查三种 Cursor 样式以及悬停气泡。移动期间排版宽度从 216 pt 增至 391 pt，正文减少换行。Esc 恢复原尺寸和原排版，拖动预览未增加撤销步数。
- 保存队列和会话导出均捕获已提交尺寸。临时 SQLite 资料库在拖动期间保存原尺寸，松手后保存新尺寸，撤销后恢复原始字段值。
- AppKit 测试窗口实际派发选择、悬停、拖动、撤销和布局锁输入。四组窗口和主题均验证右边从 240 × 200 pt 调到 410 × 200 pt，并一步撤回。1000 × 680 浅色窗口另验下边到 240 × 120 pt、右下角到 320 × 255 pt。

| 逻辑尺寸 | 浅色 | 深色 |
| --- | --- | --- |
| 1000 × 680 | [手柄和提示](../artifacts/native-sticky-notes-n4/macos-1000x680-light-handles.png) · [拉宽后](../artifacts/native-sticky-notes-n4/macos-1000x680-light-resized.png) · [锁定后](../artifacts/native-sticky-notes-n4/macos-1000x680-light-locked.png) | [手柄和提示](../artifacts/native-sticky-notes-n4/macos-1000x680-dark-handles.png) · [拉宽后](../artifacts/native-sticky-notes-n4/macos-1000x680-dark-resized.png) |
| 1440 × 900 | [手柄和提示](../artifacts/native-sticky-notes-n4/macos-1440x900-light-handles.png) · [拉宽后](../artifacts/native-sticky-notes-n4/macos-1440x900-light-resized.png) | [手柄和提示](../artifacts/native-sticky-notes-n4/macos-1440x900-dark-handles.png) · [拉宽后](../artifacts/native-sticky-notes-n4/macos-1440x900-dark-resized.png) |

## 命令与结果

在 `native/` 运行下列命令，均退出 0。画布交互回归包含 `canvas_interaction_test.go`。macOS 构建产出通过签名检查的 ZIP，Windows 构建产出 x64 ZIP 和 NSIS 安装程序。

```sh
go vet ./...
go test -race ./...
go test -count=1 -run 'Test(CanvasNoteResize|NSGoCanvas|LayoutLock)' .
go tool nsgo test -target macos -run '^TestNativeCanvasNoteResizeScreenshots$' \
  -screenshots ../artifacts/native-sticky-notes-n4 .
go test . -run '^$' -bench '^BenchmarkCanvasNotePaint300$' -benchmem -benchtime=1s -count=3
./scripts/build-macos.sh
./scripts/build-windows.sh
```

300 张便签平移缩放基准在其他检查并行时录得 3.13、4.43、3.26 ms 绘制 CPU p95。全量竞态测试退出后复跑，三轮为 2.37、2.28、2.39 ms。拖动期间的重排由交互测试覆盖。 [基准](../artifacts/native-sticky-notes-n4/benchmark.txt) · [竞态](../artifacts/native-sticky-notes-n4/race.txt) · [AppKit](../artifacts/native-sticky-notes-n4/appkit.txt) · [macOS 构建](../artifacts/native-sticky-notes-n4/build-macos.txt) · [Windows 构建](../artifacts/native-sticky-notes-n4/build-windows.txt)

## 合并注意项

- `canvasInput` 在常规按键前接管进行中的调整。在左键按下分支，手柄命中位于平移和文字放置之后、节点点击及双击之前。N-3/N-5 合并时保留这一顺序。便签编辑态接入时由编辑层拥有该状态的输入。
- 手柄绘制位于节点绘制之后。若 N-3 为编辑态改变节点绘制，应同步控制编辑中便签的手柄显示与命中。`app.go`、`model.go` 和 `session_files.go` 的小段改动负责手势生命周期和已提交尺寸快照。

## 未验证

- macOS 安装包的独立产品窗口、实体鼠标和触控板，以及物理指针形状。AppKit 证据来自原生测试窗口，Cursor 类型通过 NSGo 测试校验。
- 真实中文输入法和候选窗。
- Windows 实机窗口、指针、拖动和输入法。
- 合入前后的正式资料库只读核对由主控安排。
