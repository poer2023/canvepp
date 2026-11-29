# E-4 便签编辑器验证

## 验收合同

编辑器使用 E-2 的行排版绘制正文、选区、光标和组字，叠放的 TextSink 用同一套光标坐标。宿主提供内容区的逻辑尺寸和 Style，提供便签底色并负责保存。示例提供 25%–400% 缩放、浅色和深色主题、七种便签色及下方的 Markdown 源文。焦点、文本编辑和滚动共用同一个裁剪区域。

- 点击定位，拖动选择，双击选词，三击选块。复选框单次点击可一步撤销。Command／Ctrl 点击链接由宿主打开。
- 快捷键覆盖格式、选择、撤销和重做、剪贴板、列表缩进与光标导航。普通键入相邻时合并撤销，输入法上屏独立成步。
- Esc、Command／Ctrl + Enter 和失焦每次会话各触发一次提交。纯文本正文通过可访问值提供，标签为「便签正文」。

## 宿主 API

| API | 用法 |
| --- | --- |
| `NewEditor(EditorOptions) *Editor` | 初始值填 `Markdown`。初始光标 `SelectEnd` 为默认值，也可用 `SelectStart` 或 `SelectAll`。 |
| `(*Editor).View(c, width, height, style) nsview.Element` | 用稳定的 `Context.Key` 挂到宿主树中。宽高是缩放后、不含宿主内边距的内容区逻辑点。用 `Style.Scale` 传缩放，`DefaultStyle(theme)` 可生成默认字体与颜色。 |
| `(*Editor).Focus()`、`(*Editor).SelectAll()` | 程序化聚焦和全选。可以在首帧挂载前调用。 |
| `(*Editor).Markdown() string`、`(*Editor).Dirty() bool` | 获取存储 Markdown 和是否还有未确认的内容修改。 |
| `(*Editor).MarkCommitted(markdown string)` | 宿主写入成功后确认对应快照。写入期间发生的后续修改仍是 dirty。 |
| `OnChange func(markdown string)` | 正文或格式改变后同步提供规范存储 Markdown，供宿主防抖写草稿。 |
| `OnCommit func(reason CommitReason)` | 焦点会话结束时调用一次，原因为 `CommitBlur`、`CommitEscape` 或 `CommitShortcut`。宿主可读取 Markdown 和 Dirty 决定是否写入。 |
| `OnEditLink func(current string, apply func(destination string))` | 请求宿主输入地址。回到 UI 线程，在原焦点会话及原选区仍有效时调用 `apply`。空地址清除链接。 |
| `OnOpenLink func(destination string)` | 接收 Command／Ctrl 点击的地址。 |

每个实例在同一个 UI 线程和视图树内使用。E-3 暂存的 NSGo 补丁提供完整原生快捷键、输入法和剪贴板路径。E-4 复用了已有的指针捕获补丁。

编辑器复用当前排版快照。滚动、焦点变化、光标和选区变化都无需全量排版，绘制只提交与可视区相交的行。外部粘贴沿用纯文本及其换行。本进程最近一次复制匹配剪贴板文本时，粘贴使用保存的文档片段，保留块与行内样式。

## 自动验证

以下命令均已通过，从 `native/` 运行。普通测试覆盖编辑、撤销分组、Markdown 草稿、提交原因、选区、导航与滚动、内外剪贴板格式、缩放和排版快照。AppKit 测试宿主覆盖真实平台键路由的键入、列表规则、格式、撤销重做、合成组字上屏、纯文本可访问值、三种提交方式、复选框、链接、拖选和光标与输入元素对位。粘贴回调另用无界面 PasteReport 注入验证。

```sh
go vet ./...
go test -race ./...
go test ./internal/noteview -run '^$' -bench '^BenchmarkEditorSingleKey$' -benchmem -count=3
./scripts/build-macos.sh
./scripts/build-windows.sh

e4_stage=$(mktemp -d)
e4_mod=$(python3 scripts/prepare-nsgo.py "$e4_stage")
export GOFLAGS="-modfile=$e4_mod -tags=canvepp_desktop"
go tool nsgo test -target macos -run '^TestNativeEditor(Input|Pointer|ZoomCaret)$' ./internal/noteview
go tool nsgo test -target macos -run '^TestNativeEditorSingleKeyCPU' ./internal/noteview
go tool nsgo test -target macos -run '^TestNativeEditorScreenshots$' \
  -screenshots ../artifacts/native-sticky-notes-e4 ./experiments/noteeditor
go build -o "$e4_stage/noteeditor" ./experiments/noteeditor
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o "$e4_stage/noteeditor.exe" ./experiments/noteeditor
```

### 性能

在 Apple M4、Go 1.27.3、NSGo 0.2.0 上采样。每份正文使用独立的 AppKit 测试进程，预热 5 次，随后采样 30 次。每次在正文开头输入一个 `q`，确认草稿回调收到确切的新内容，采样之外撤销并更新视图。通过 `getrusage(RUSAGE_SELF)` 计算派发按键到视图稳定期间的用户态与内核态 CPU 时差。

| 样本 | AppKit CPU p95 | 经过时间 p95 | 从启动测试宿主到完成首次挂载 |
| --- | ---: | ---: | ---: |
| 64 KiB、600 块 | 5.390 ms | 116.815 ms | 3.255 s |
| 8 KiB、单段 | 5.260 ms | 116.504 ms | 259.346 ms |

两轮独立复测均通过单键 CPU p95 ≤ 8 ms 的门槛。第二轮的 64 KiB 与 8 KiB CPU p95 分别为 5.584 ms 和 4.439 ms。首次挂载包含测试宿主启动和原生字体测量，较长的首次打开耗时仍需注意。键入复用已有排版，初始全量排版与测试重置均在单键采样区间之外。离屏基准重复三轮，64 KiB 单键 p95 为 0.562–0.603 ms，8 KiB 单键 p95 为 0.986–1.064 ms。 [AppKit 日志](../artifacts/native-sticky-notes-e4/key-cpu.txt) · [离屏基准](../artifacts/native-sticky-notes-e4/benchmark.txt)

诊断期间观察到 TextSink 移动触发重复视图提交，已保留尺寸回写并取消这次重复刷新。长段落重排复用 Unicode 分行的工作缓冲区，裁剪绘制使用可见文本的精确基线缓存。ASCII 紧邻 Unicode 时先检查相邻字素边界，有上下文影响的组合仍按完整块计算字素边界。离屏测试检查旧排版快照保持有效，以及组合字符、Prepend、ZWJ 和间隔标记保持原有字素边界。

### AppKit 截图

| 窗口尺寸 | 浅色 | 深色 |
| --- | --- | --- |
| 1000 × 680 | [截图](../artifacts/native-sticky-notes-e4/macos-1000x680-dark-false.png) | [截图](../artifacts/native-sticky-notes-e4/macos-1000x680-dark-true.png) |
| 1440 × 900 | [截图](../artifacts/native-sticky-notes-e4/macos-1440x900-dark-false.png) | [截图](../artifacts/native-sticky-notes-e4/macos-1440x900-dark-true.png) |

截图使用合成组字 `nihao`，可见组字下划线、随后光标、格式、任务样式与原始 Markdown。

## 五分钟实机检查

示例的编辑状态和源文均在进程内存中。以下是独立的示例入口。两端均可在末尾加 `--wide` 或 `--dark`。

macOS，从 `native/` 运行。

```sh
e4_stage=$(mktemp -d)
e4_mod=$(python3 scripts/prepare-nsgo.py "$e4_stage")
go run "-modfile=$e4_mod" -tags=canvepp_desktop \
  -ldflags '-X github.com/nsgo-dev/nsgo/core.appID=dev.canvepp.noteeditor' ./experiments/noteeditor
```

Windows PowerShell，从 `native/` 运行。

```powershell
$e4Stage = Join-Path ([IO.Path]::GetTempPath()) ("canvepp-e4-" + [guid]::NewGuid())
$e4Mod = python scripts/prepare-nsgo.py $e4Stage
go run "-modfile=$e4Mod" -tags=canvepp_desktop -ldflags "-X github.com/nsgo-dev/nsgo/core.appID=dev.canvepp.noteeditor" ./experiments/noteeditor
```

1. 先点正文中部，开始输入拼音。macOS 再用五笔做一遍，Windows 用微软拼音。候选窗应靠近自绘光标，正文只有一份带下划线的组字。Enter 上屏，Esc 可取消正在组字的候选。位移窗口后换一行再观察候选位置，Windows 分别试 100% 与 150% DPI。
2. 上屏后键入一两个 ASCII 字符。先按 Command／Ctrl + Z 撤销普通键入，再按一次撤销中文上屏。按 Command／Ctrl + Shift + Z 重做。双击单词后用 Command／Ctrl 加 B、I、E，或 Command／Ctrl + Shift + X 改格式，对照下方 Markdown。
3. 点击任务复选框并撤销。把光标移到列表项按 Tab 与 Shift + Tab。拖选跨行正文后复制并粘贴回便签，确认格式保留。从外部复制包含 `# ` 和 `**` 的两行文字再粘贴，确认字面标记保留。Command／Ctrl 点击示例链接能交给宿主打开。
4. 切到 25% 与 400%，换主题和便签底色。正文超出区域后滚动，按方向键或键入使光标回到可视区。分别用失焦、Esc 和 Command／Ctrl + Enter 结束编辑，检查顶部提交原因及下方源文。

## 未验证

- macOS 前台实际窗口操作、真实拼音与五笔输入法、候选位置与窗口移动、物理组合键和系统剪贴板的实际往返。
- Windows 真机安装、窗口操作、微软拼音候选窗与显示 DPI、快捷键、滚动和剪贴板。
- VoiceOver 或 Windows 屏幕阅读器的实际朗读。
- N-3 画布接入、W-1 悬浮窗接入及合入后的正式资料库一致性。
