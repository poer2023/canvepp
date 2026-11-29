# U-1 升级 NSGo v0.4.0 验证记录

对比基线是 `feature/sticky-notes` 的 `5e4b2dd`。构建和测试使用 Apple M4、macOS 27.3、Go 1.27.3。模块缓存直接验证 NSGo v0.4.0。桌面构建和原生测试在独立目录应用补丁。只启动了测试资料库，无付费生图。

## 补丁核对

| v0.2.0 补丁 | v0.4.0 的处理 | 源码依据 |
| --- | --- | --- |
| `drop` | 移植 | `core.View.OnFileDrop` 仍只接收文件。保留有大小上限的文本、HTML 和 URI 拖放，接入新版 core 节点属性与 AppKit 的拖放协商。 |
| `open-links` | 删除 | `desktop.OnOpenLinks` 由 Windows 后端在首次启动和实例转发时直接投递。Canvepp 现有监听器会筛选 `canvepp://materials/pinterest` 与当前资料库的生成通知 scheme。删去补丁选项和 nsdesk 的两种构建分支。自有 NSIS 安装器继续注册 `canvepp` 协议。 |
| `pointer-capture` | 移植 | macOS 的 `pressed` 仍复用按下位置，移动仍在当前视图边内筛选。Windows 的 `reportMouseMove` 仍按指针当前命中选目标。保留按下视图的越界拖动与抬起位置。 |
| `quick-note-hotkey` | 移植 | `Scope.RegisterHotKey` 仍没有独占参数。保留 macOS Carbon 独占选项，用注册结果反映组合键占用。 |
| `text-sink` | 移植 | 普通 `core.Input` 已改善候选窗位置、组字和测试功能键映射，现有公开事件仍未提供自绘便签所需的原始组合键拦截和独立字串提交。保留 AppKit 组字、Win32 IMM 提交、粘贴、光标定位和重复键。Windows 的便签接收器继续走 IMM，普通输入框使用新版 RichEdit。无窗口测试仿真按插入文本逐次提交，保持接收器字段值为空。 |
| `wheel-position` | 移植 | `wheel.go` 仍把无窗口事件的屏幕坐标交给接收视图。保留与命中测试一致的屏幕到窗口变换。 |
| `windows-window-thread` | 移植 | 上游仍无公开的 HWND 线程回调。补丁继续在关联窗口的 Win32 消息线程提交回调，移至新版内部 `driver.WindowCommand`。 |

macOS 打包新增 `macos-cgo-build` 补丁。v0.4.0 的打包器会校验 CGO 禁用时被排除的源文件。Canvepp 的构建脚本现在显式启用 CGO，并由 NSGo 直接编译、打包，保留 Apple 事件、Adobe、Pinterest 与 PDF 桥以及 NSGo 生成的打包元数据。同架构 macOS 运行器才接受显式启用，其他目标沿用上游默认值。

K-2 增加 `offscreen-shader` 补丁。离屏录制发现着色指令时，与普通画布一样启用 SDK 的 canvas shader 后端。补丁由 `prepare-nsgo.py` 自动发现和校验，两端打包均使用同一暂存机制。该修复可以提交上游。 [冷启动探针](native-skins-k2-verification.md)

`nsgo.yaml` 的 `licenses.allow` 限于两个已有模块。`modernc.org/memory` 的 `LICENSE-LOGO` 是图片归属链接，`modernc.org/sqlite` 的 `LICENSE-SQLITE` 是 SQLite 公有领域声明。两份文件触发新版分类器的未知许可错误。其他许可策略和直接依赖版本沿用升级前的配置。

## 构建与测试

从 `native/` 运行。

```sh
go get github.com/nsgo-dev/nsgo@v0.4.0
go get github.com/nsgo-dev/nsgo/cmd/nsgo@v0.4.0
go mod tidy
go tool nsgo version
go vet ./...
go test -race ./...

stage=$(mktemp -d)
mod=$(python3 scripts/prepare-nsgo.py "$stage/sdk")
GOFLAGS="-modfile=$mod -tags=canvepp_desktop" go vet ./...
GOFLAGS="-modfile=$mod -tags=canvepp_desktop" go test -race ./...
./scripts/build-macos.sh
./scripts/build-windows.sh
```

新版工具的依赖由第二个 `go get` 补齐。`prepare-nsgo.py` 逐份用 `git apply` 干净应用当时的七份 v0.4.0 补丁。保留 Inspector 的三次滚动与全部断言，测试从新版可独立滚动的多行输入框改为定位外层表单。绘图单测用 SDK 的 `DrawOp.Equal` 保留逐操作比较，兼容新版字体轴与特性字段。

普通和补丁模式的 `go vet ./...` 与 `go test -race ./...` 均通过。两套竞态测试的主包分别耗时 207.071 秒和 206.133 秒。macOS arm64 和 Windows x64 打包脚本均返回 0。已核对 macOS ZIP、Windows NSIS 安装器和 Windows ZIP，后者包含 x86-64 GUI 可执行文件。

AppKit 测试沿用 e2、e3、e4、n2、n3、n4、n5、n6、w1、w2 的断言。暂存 SDK 后，用 `CGO_ENABLED=1 GOFLAGS="-modfile=$mod -tags=canvepp_desktop" go tool nsgo test -target macos` 与下列过滤器运行。截图参数 `-screenshots` 接收相对目录，放在包名之前。

| 包 | `-run` | 通过 |
| --- | --- | ---: |
| `./internal/noteview` | `^TestNative(Screenshots\|LayoutLatency)$`（带 `-trace`） | 2 |
| `./experiments/notesink` | `^TestNative(TextSink\|NoteSinkScreenshots)$` | 2 |
| `./internal/noteview` | `^TestNativeEditor(Input\|Pointer\|ZoomCaret\|SingleKeyCPU.*)$` | 5 |
| `./experiments/noteeditor` | `^TestNativeEditorScreenshots$` | 1 |
| `.` | `^TestNativeCanvasNote(Degradation)?Screenshots$` | 2 |
| `.` | `^TestNativeCanvasNoteEditing(Alignment\|Keys)$` | 2 |
| `.` | `^TestNativeCanvasNoteResizeScreenshots$` | 1 |
| `.` | `^TestNativeCanvasNoteToolbarScreenshots$` | 1 |
| `.` | `^TestNativeCanvasNoteLinkScreenshots$` | 1 |
| `.` | `^TestNativeNoteWindow(EditingKeys\|Screenshots)$` | 2 |
| `.` | `^Test(NativeQuickNoteSettingsScreenshots\|QuickNoteSettingsRecorder)$` | 2 |

## 性能基准

升级前后均在 `native/` 运行下列命令。

```sh
go test . ./internal/noteview -run '^$' \
  -bench '^(BenchmarkCanvasNotePaint300|BenchmarkEditorSingleKey|BenchmarkCanvasGrid)$' \
  -benchmem -benchtime=1s -count=3
```

首轮存在后台负载差异。随后将两版测试用 `go test -c` 编译，交替运行每项三次，每次采样一秒。表中为十个 Go 逻辑处理器下的中位数。

| 基准 | v0.2.0 耗时 | v0.4.0 耗时 | B/op（升级前 → 升级后） | allocs/op（升级前 → 升级后） |
| --- | ---: | ---: | ---: | ---: |
| `BenchmarkCanvasNotePaint300` | 5.375 ms/op | 5.088 ms/op | 26,900,802 → 13,344,164 | 805 → 700 |
| `BenchmarkEditorSingleKey/64KiB-600-blocks` | 341.2 µs/op | 360.4 µs/op | 727,466 → 727,484 | 61 → 61 |
| `BenchmarkEditorSingleKey/8KiB-single-block` | 713.5 µs/op | 679.1 µs/op | 186,158 → 186,156 | 361 → 361 |
| `BenchmarkCanvasGrid/Paths` | 535.4 µs/op | 219.4 µs/op | 4,818,858 → 1,131,771 | 37 → 12 |
| `BenchmarkCanvasGrid/Bitmap` | 12.33 µs/op | 15.24 µs/op | 28,167 → 8,188 | 75 → 16 |

300 张便签的绘制指令耗时 p95 中位数从 3.283 ms 降至 2.781 ms。先后顺序运行的单处理器复测曾出现升级版耗时偏高。用同一组已编译程序交替运行后，单处理器的耗时中位数从 5.967 降至 4.696 ms/op，p95 从 2.997 降至 2.184 ms。网格位图的交替测量中位数增加 2.91 µs/op，分配量降低约 71%。这些基准量化 Go 绘制指令和编辑开销，实机帧率未测。 [升级前](../artifacts/native-nsgo-0.4.0-upgrade/benchmark-v0.2.0.txt) · [升级后](../artifacts/native-nsgo-0.4.0-upgrade/benchmark-v0.4.0.txt) · [复测](../artifacts/native-nsgo-0.4.0-upgrade/benchmark-rechecks.txt)

## 原生截图

重跑 v0.2.0 和 v0.4.0 的同一组原生测试。两个版本均生成 75 张同尺寸截图，涵盖 1000 × 680、1440 × 900 及两种主题。新版 AppKit `pngFromBitmapRep` 会将窗口图像转换为 sRGB。旧版 PNG 携带显示器色彩描述，原始像素比较在深色样本中几乎全图不同。用 ColorSync 把旧截图转换到 sRGB 后，最终运行有 7 张逐像素相同，59 张有差异且低于 1%，最大差异 4.245%。

抽查差异较大的画布、设置与浮窗，按钮、面板和便签几何一致。剩余差异主要在画布网格、窗口边缘和字形。Apple 文本计量新版会用字体基础的 ascent/descent 对齐行盒，标题字形有轻微垂直变化。保留全部像素及交互断言和既有历史截图，提供 v0.4.0 代表性截图作为后续对照。 [逐图比较](../artifacts/native-nsgo-0.4.0-upgrade/pixel-diff-srgb.txt) · [新版浮窗截图](../artifacts/native-nsgo-0.4.0-upgrade/macos-220x160-dark-note.png)

## 打包实机

校验 macOS 包的 ad-hoc 签名后直接启动包内可执行文件，传入全新的临时 `--data-dir` 和 `--window-size 1000x680`。在按 PID 核对的窗口里点击「新建便签」，向该进程发送键入与 Command + Return。画布显示 `u1smoke`，隔离 SQLite 保存一张同内容便签，草稿表有 0 条记录。只请求此次启动的 PID 正常退出，进程返回 0，应用日志为空。标准错误在启动时有一条指向临时包的 macOS `sandbox_extension_issue_file_to_process` 消息，退出时无新增日志。用户试用实例的原 PID 仍在。 [打包后主窗口截图](../artifacts/native-nsgo-0.4.0-upgrade/macos-packaged-smoke.png)

## 未验证

- 真人操作 macOS 拼音与五笔的候选窗、输入法切换和上屏撤销。AppKit 测试覆盖的是注入的组字序列。
- 实体键盘、触控板、跨应用剪贴板和拖放，以及全局快捷键从其他应用触发与系统权限边界。
- 桌面便签跨 Space、全屏和多屏显示。该实机缺陷由 F-1 另行跟踪。
- Windows 安装后的启动、链接冷启动与转发、RichEdit 与微软拼音、全局热键、窗口层级和 HWND 回调。此次只在 macOS 构建 Windows x64。
- 真实模型下的整理与生图行为。

## 合并注意事项

U-1 修改 `native/go.mod`、`go.sum`、`nsgo.yaml`、`README.md`、`main.go`、`scripts/prepare-nsgo.py`、`scripts/build-desktop.sh` 和 `patches/`。另外移除 `internal/nsdesk/launch_links*.go`，调整 `internal/nsview/drawing_text_test.go` 与 `inspector_parity_test.go` 的新版 API 调用。

`native/internal/nsdesk/window.go` 与 `native/note_window*.go` 没有 U-1 改动。Windows 的平台层现在首批挂载完成后才显示窗口。和 F-1 合并后，需检查钉到桌面的首帧显示、隐藏后重开，以及以 HWND 为目标的回调顺序。合并时将版本固定、补丁文件与打包脚本一起带入。
