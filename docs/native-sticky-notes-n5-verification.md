# N-5 画布便签交互验收

## 验收合同

- 悬停便签时，浮栏沿用图片浮栏的上下定位、10 pt 间隙、30 pt 命中区、240 ms 消隐和外观设置。提供颜色、位置锁定、删除图标及悬停和键盘气泡。编辑中的便签隐藏浮栏。便签选中时保持画布界面。
- 单选便签时可用 Shift + Enter 从画布进入浮栏。七色菜单有颜色名称和当前选中标记，上下方向键与 Enter 可选，Esc 关闭。改色一步撤销，下次新建沿用最近一次选定的颜色。
- 在图片、文件、Canvepp 卡片和 Pinterest 的现有粘贴路径之后，将外部纯文本按字面粘贴为一张便签。卡片中心与视口中心重合。超过 64 KiB 时提示，粘贴成功后可一步撤销。单张便签复制时，系统文本为标准 Markdown，Canvepp 卡片数据仍可粘贴。
- 操作历史显示便签的新增、编辑与改色，按记录定位节点。正文溢出时只绘制完整的行，1 pt 细线位于内边距底部，与正文之间至少留 4 逻辑点。
- 用 1000 × 680 和 1440 × 900 两种窗口尺寸、两种主题检查浮栏、气泡、七色菜单与正文溢出。测试资料库隔离。对照 [界面规范](interface-design.md#便签配色) 和 [N-2 的 004 号便签](../artifacts/native-sticky-notes-n2/macos-1440x900-light.png)。

## 已验证

- NSGo 交互测试覆盖悬停间隙、消隐延迟、编辑态隐藏、键盘聚焦、七色选项、Esc 关闭、位置锁定、布局锁禁用、删除及撤销。选中便签时图片设置面板保持关闭。颜色改动只产生一步撤销，最近选定的颜色重开后可以读取，撤销便签颜色时保留该偏好。
- 剪贴板测试以三段带换行和 Markdown 符号的文本验证字面内容、视口居中及一步撤销和重做。原始文本和转义后的正文都受 64 KiB 限制。单张便签复制同时生成标准 Markdown 和保留存储正文的卡片数据，卡片、文件和图片读取错误仍优先于文本回退。
- 历史测试覆盖新建、编辑、改色、撤销／重做文案和用节点 ID 定位。后台 macOS 产品窗口另用正式入口和独立测试身份启动。以辅助功能操作点击合成历史记录，画布取得焦点，居中选中对应便签。启动测试替代了配置根并传入临时 `--data-dir`，退出后确认测试进程结束。[历史定位截图](../artifacts/native-sticky-notes-n5/macos-background-history.png)
- 溢出测试检查最终绘制命令，确认只提交可完整显示的文字行。细线距底边 12 pt，留出正文间距。只读任务框的命中区域使用同一裁剪边界。AppKit 截图采用与 N-2 相同的 102 pt 短便签高度，覆盖浮栏、气泡、裁剪线、选中勾标和方向键高亮。

| 窗口尺寸 | 浅色 | 深色 |
| --- | --- | --- |
| 1000 × 680 | [浮栏及溢出线](../artifacts/native-sticky-notes-n5/macos-1000x680-light-toolbar.png) · [七色菜单](../artifacts/native-sticky-notes-n5/macos-1000x680-light-colors.png) | [浮栏及溢出线](../artifacts/native-sticky-notes-n5/macos-1000x680-dark-toolbar.png) · [七色菜单](../artifacts/native-sticky-notes-n5/macos-1000x680-dark-colors.png) |
| 1440 × 900 | [浮栏及溢出线](../artifacts/native-sticky-notes-n5/macos-1440x900-light-toolbar.png) · [七色菜单](../artifacts/native-sticky-notes-n5/macos-1440x900-light-colors.png) | [浮栏及溢出线](../artifacts/native-sticky-notes-n5/macos-1440x900-dark-toolbar.png) · [七色菜单](../artifacts/native-sticky-notes-n5/macos-1440x900-dark-colors.png) |

## 验证命令

基线为 `feature/sticky-notes` 的 `bacfda9`。在 Apple M4、macOS arm64、Go 1.27.3 和 NSGo 0.2.0 上，从 `native/` 运行以下命令。

```sh
go vet ./...
go test -race ./...
go test -count=1 -run '^(TestNSGoCanvasNoteToolbar|TestCanvasNoteClipboard|TestNSGoOperationHistoryLocatesNote|TestCanvasNotePaintOverflow)' .
go test -run '^$' -bench '^BenchmarkCanvasNotePaint300$' -benchmem -benchtime=1s -count=3 .
go tool nsgo test -target macos -run '^TestNativeCanvasNoteToolbarScreenshots$' \
  -screenshots ../artifacts/native-sticky-notes-n5 .
./scripts/build-macos.sh
./scripts/build-windows.sh
```

以上命令均退出 0。竞态测试的主模块耗时 244.997 s。AppKit 用例通过并产出八张截图。macOS ZIP 通过签名检查，Windows x64 ZIP 和 NSIS 安装包均已生成。 [竞态](../artifacts/native-sticky-notes-n5/race.txt) · [AppKit](../artifacts/native-sticky-notes-n5/appkit.txt) · [macOS 构建](../artifacts/native-sticky-notes-n5/build-macos.txt) · [Windows 构建](../artifacts/native-sticky-notes-n5/build-windows.txt)

300 张便签的绘制 p95 在本轮全量检查和构建并行时为 6.175–7.710 ms，结束本分支的全量竞态测试后一次复测为 4.370–4.977 ms。本分支安装包构建完成后，按相同命令顺序测得基线 2.740–3.380 ms、N-5 3.686–3.975 ms。两次最终测量期间仍有其他工作分支的并行任务。 [基线](../artifacts/native-sticky-notes-n5/benchmark-baseline.txt) · [N-5](../artifacts/native-sticky-notes-n5/benchmark.txt)

## 合并注意项

- `canvas.go` 的改动位于浮栏派发、共享定位和消隐、画布键盘入口及指针移动。保留 W 组在同文件右键菜单中的「钉到桌面」入口，以及 N-3/N-4 的编辑和尺寸手柄输入顺序。
- `canvas_note_edit.go` 只为键盘浮栏记录待聚焦节点，并将只读复选框的命中上限与裁剪高度对齐。应用 W 组编辑提交接入时保留这两项。
- 桌面固定功能接入时，在 `noteHoverToolbar` 的按钮列表增加图标，同时更新 `canvasNoteToolbarButtons`。颜色、锁定和删除仍使用原先的浮栏尺寸公式。

## 未验证

- macOS 实体键鼠下的悬停、快捷键和选色，以及由其他应用往返的真实系统剪贴板。已用 AppKit 输入派发与剪贴板夹具验证对应逻辑。
- 真实中文输入法及候选窗，VoiceOver 实际朗读，Windows 安装后的窗口、键鼠、系统剪贴板、主题和输入法。
- 合入后的正式资料库只读一致性核对由主控安排。
