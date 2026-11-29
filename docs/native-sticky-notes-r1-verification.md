# R-1 富文本编辑器验证

**结论为不通过。** NSGo 0.2.0 的 Markdown 往返会丢失合法段落里的文字，`nsview.Native` 的接口无法承载富文本 `View`，且 AppKit 两种 64 KiB 样例的单键 CPU p95 都超过 8 ms。即使缩掉任务列表、复杂链接和含反引号的行内代码，普通段落仍然会丢字。保持 N 组的前置关口关闭。若必须在画布内直接编辑富文本，备选是使用现有的画布输入与排版接口实现轻量编辑器，以受限语法树和无损 Markdown 序列化连接编辑、显示与保存，并用同一套验收复测。

基线为 `5e33354`。在 Apple M4、macOS 27.3（26C5047e）、Go 1.27.3 上验证模块缓存内的 `github.com/nsgo-dev/nsgo@v0.2.0`。实验使用独立模块，复用仓库 `internal/nsview`，Goldmark 版本沿用 NSGo 模块选定的 1.8.7。发行包使用仓库现有 `prepare-nsgo.py` 和构建补丁。实验窗口仅运行内存样例，要求传入新建的临时 `--data-dir`。

## 七项验收

| 项目 | 结果 | 证据 |
| --- | --- | --- |
| 中文输入法 | 未实机验证，需要用户操作。合成事件另有撤销合并问题 | 合成组字时正文不变，`你好` 一次上屏，独立一次撤销恢复 `ab`。紧邻普通 `x` 后组字，`ax你好b` 一次撤销变回 `ab`，同时撤销了 `x`。 |
| Markdown 往返 | 不通过 | 固定种子 1000 条，700 条序列化稳定，600 条原文完整，600 条文档树一致。合法段落 `> 引用正文` 与 `---` 往返为空。 |
| 随画布缩放 | 字号与无界面几何通过，实机缩放待验 | 25%、50%、100%、200%、400% 对应正文 4、8、16、32、64 pt。两种尺寸、两种主题下，光标坐标与布局映射相差至多 1 pt，命中映射可逆回原文档位置。AppKit 截图覆盖 100%。 |
| 嵌入方式 | `nsview.Native` 路径不通过。同层绝对定位可用 | `nsview.Native` 接受 `core.Native`，富文本 `View` 不能赋值给该类型。以同一 `core.View` 下的兄弟节点挂载，在 1000 × 680 模型中得到 `(40,140,920,508)`。AppKit 后台窗口和模拟 Windows 键位都收到 `Focus → Esc → Mod+Enter → Blur`。 |
| 体积 | 通过 | macOS 发行 ZIP 增加 1,385,266 字节，Windows NSIS 安装程序增加 585,645 字节，均低于 3 MB。 |
| 性能 | 不通过 | AppKit 中单个长段落 CPU p95 为 45.129 ms，多段落为 10.059 ms，均超过 8 ms。 |
| 主题 | 宿主覆盖通过 | `StylesFunc` 在浅色／深色写入正文前景、选区填充和光标填充。在两种尺寸、五档缩放的节点模型中逐一核对颜色。 |

## Markdown 与 schema

将 `StarterKit` 裁剪为 9 种节点和 5 种标记。节点包括文档、正文和文字、标题、三类列表及两类列表项。标记仅保留粗体、斜体、删除线、行内代码和链接。`Levels: []int{1, 2, 3}` 只限制快捷键和键入规则，另用属性验证覆盖 H4 的导入和命令路径。列表类型是递归的，导入时检查深度，并在 `FilterTransaction` 阻止第三层列表。测试实际捕获了 Tab 生成的第三层事务并确认应用后文档不变。附以历史扩展验证撤销，关闭智能标点和自动追加空段。

`TestMarkdown1000` 使用 `PCG(52,229)`，生成十类各 100 条样例，每条含随机的中文、拉丁字母、组合字符、补充平面汉字或 emoji。原文以各模板独立生成的纯文本为准，对照首次解析及两次往返。额外对三次文档树执行结构比较。测试锁定当前 SDK 的可复现结果。

| 样例 | 稳定 | 原文完整 | 文档树一致 |
| --- | ---: | ---: | ---: |
| 一至三级标题、粗斜删除线、普通链接、普通行内代码、两层无序列表、两层有序列表（各 100 条） | 600 | 600 | 600 |
| URL 中含不配对的右括号，使用合法的尖括号目的地 | 100 | 0 | 0 |
| 任务列表内嵌任务列表 | 0 | 0 | 0 |
| 任务列表内嵌有序列表 | 0 | 0 | 0 |
| 行内代码内容含反引号，使用合法的双反引号围栏 | 0 | 0 | 0 |
| 合计 | 700 | 600 | 600 |

这些比例来自等额分配的实验语料，衡量的是预先选定的边界覆盖。原文完整按纯文本精确匹配统计，包括段落和列表项之间的换行。嵌套列表的失败也包含边界与结构变化，普通段落的反例直接复现了字面文字丢失。

SDK `base/richeditor/markdown.go` 的 `writeBlock` 按任务标记整个前缀补六个空格，Goldmark 读回时不再把内层项解析成列表。`inlineMarkdown` 固定使用一个反引号，并把链接目的地直接拼进括号。这分别改变了代码中的反引号位置和 URL／显示文本。普通段落的 `# 标题` 被改成标题，`1. 数字` 被改成有序列表，`<b>丢字</b>` 丢失尖括号中的字面文本，`> 引用正文` 和 `---` 变为空段落。根因在块首与行内字面量的转义及 `mdReader.blocks` 丢弃未注册类型。裁剪掉引用、代码块和分割线只能限制文档树，段落照样可以包含这些字符。

若继续评估 NSGo，需要修正任务项续行缩进、代码围栏、链接目标、普通文本转义和解析的无损对应。补测结合和交叠标记、空段落、Markdown/HTML 粘贴，以及被裁剪格式进入剪贴板时如何保留原字。合入补丁后重跑端到端往返，并验证旧数据迁移。

## 嵌入、缩放和排版

`internal/nsview/view.go` 中的 `Native` 把 `core.Native` 交给后端。Pinterest 路径用 `Component` 指定已注册组件，该类型没有接收 Go 子节点的字段。编译探针 `testdata/native-embed` 因类型不匹配退出 1。同层示例的入口在 macOS arm64 与 Windows x64 均可编译。AppKit 测试使用同一个 `probeView`，通过 `View.OnBlur` 回调捕获示例按钮主动转移焦点，通过自定义 Keymap 捕获 Esc 和 Cmd + Enter。Windows Ctrl + Enter 已在键位模型验证。采用同层路径需要调整嵌入合同，并在真实画布确认层级、快捷键与焦点归属。

**N-2 排版假设在 API 和无界面布局中成立。** 宿主可从 `StylesFunc` 指定正文 `Content.FontFamily`、`FontSize`、`LineHeight` 和块间 `Gap`，并在 `Nodes` 覆盖各级标题的字号、行高和边距，在 `Marks` 覆盖行内代码字体及行高。实验在 100% 时测得 Georgia 正文 16 pt、24 pt 行高、10 pt 段间距及 Menlo 行内代码 14 pt。五档段间距为 2、5、10、20、40 pt，25% 的目标 2.5 pt 因布局取整显示为 2 pt。两种尺寸和主题下均匹配。显示端仍须用实际安装字体及同一原生排版度量对照中英文回退、换行和列表缩进，单凭相同点数无法确认逐像素一致。

| 宿主覆盖 | 浅色 | 深色 |
| --- | --- | --- |
| 正文 | `#282628` | `#F2EADC` |
| 选区 | `#E1D7FF` | `#494264` |
| 光标 | `#804019` | `#E4AC6B` |

AppKit 后台测试打开独立窗口，在两种尺寸和两种主题下验证焦点、可见光标、选区节点及宿主事件。截图为 100% 编辑态。 [1000 × 680 浅色](../artifacts/native-sticky-notes-r1/macos-1000x680-light.png) · [1000 × 680 深色](../artifacts/native-sticky-notes-r1/macos-1000x680-dark.png) · [1440 × 900 浅色](../artifacts/native-sticky-notes-r1/macos-1440x900-light.png) · [1440 × 900 深色](../artifacts/native-sticky-notes-r1/macos-1440x900-dark.png)

## 64 KiB 性能

两份正文恰为 65,536 个 UTF-8 字节，分别为混合中英文的单个长段落和数百个短段落。每次在同一位置按一次 `q`，确认正文插入一字符，并在测量之外还原。AppKit 后台窗口每份预热 5 次，再采样 30 次。区间从派发单键到测试宿主处理视图提交并返回安定状态，从 `getrusage(RUSAGE_SELF)` 取用户态与内核态时差。区间计入 AppKit 文字度量、布局、绘制和测试驱动开销，屏幕合成器的 CPU 在另一个进程。经过时间包含测试宿主等待窗口安定的时间。短正文对照使用同一驱动与采样方式。无界面按键测事务、引擎更新和模拟布局。独立事务基准仅测构造事务和 `Session.Apply`。

| AppKit 测试正文 | CPU p95 | 经过时间 p95 | 8 ms 门槛 |
| --- | ---: | ---: | --- |
| 短正文对照 | 6.167 ms | 116.440 ms | 对照 |
| 单个长段落 | 45.129 ms | 126.494 ms | 超过 |
| 多段落 | 10.059 ms | 117.832 ms | 超过 |

无界面基准各轮采样 60 次，重复三轮。长段落的事务 CPU p95 为 0.123–0.168 ms，按键到模拟视图提交为 40.60–46.21 ms。多段落分别为 0.028–0.043 ms 和 8.558–17.57 ms。单测事务会明显低估含视图的成本。

额外对两份 64 KiB 无界面样例做 CPU 采样，`core.approxText.carets` 占累计样本的 75.74%。`core/text.go` 为每行的两个端点重新计算从段首到该端点的 UTF-16 长度。这个结果定位了模拟布局长段落的主要成本。AppKit 指标取自独立平台测试。

[AppKit 实测日志](../artifacts/native-sticky-notes-r1/native-key-cpu.txt) · [无界面及独立事务基准](../artifacts/native-sticky-notes-r1/benchmark.txt)

## 发行体积

基线使用现有 macOS 与 Windows 发行脚本。实验版在临时副本的产品入口链接相同的富文本示例，并用同样的发行脚本、固定 SDK 补丁、签名流程和 Codex CLI 运行时打包。表中单位为字节，门槛为 3,000,000 字节。

| 构建产物 | 基线 | 链接富文本 | 增量 |
| --- | ---: | ---: | ---: |
| macOS 发行 ZIP | 158,284,898 | 159,670,164 | +1,385,266 |
| macOS 可执行文件 | 32,959,552 | 35,881,152 | +2,921,600 |
| Windows 发行 ZIP | 186,021,399 | 186,755,170 | +733,771 |
| Windows 可执行文件 | 33,302,528 | 35,445,760 | +2,143,232 |
| Windows NSIS 安装程序 | 127,966,668 | 128,552,313 | +585,645 |

[发行构建及体积记录](../artifacts/native-sticky-notes-r1/package-size.txt)

## 中文输入法机制和未验收范围

- `base/richeditor/input.go` 把不可见的单行 `core.Input` 放在编辑器光标，取 `CoordsAtPos` 并减去滚动量。composition 期间只把未提交文字插入渲染用 spans。composition 结束时 `flushSink` 按差量提交，事务携带 composition ID；`history.go` 仍会按时间与相邻范围合并，因此实测有普通输入一起撤销的情况。
- macOS 的 `internal/platform/macos/input.go` 由 AppKit 的 `NSTextField` field editor 提供 marked text 和 IME 定位。NSGo 读取 `hasMarkedText` / `markedRange` 并转发 composition，居中放置实际原生字段。编辑器可见光标与 field editor 自己的字形、内边距和光标锚点存在差别；缩放、滚动、Retina 和候选窗改位置都要实机确认。
- Windows 的 `internal/platform/windows/input.go` 处理 `WM_IME_*`，区分 `GCS_COMPSTR` 与 `GCS_RESULTSTR`。`placeIME` 用隐藏字段的光标和窗口缩放换算设备像素，调用 `ImmSetCompositionWindow` / `ImmSetCandidateWindow`。其中隐藏字段自己的横向滚动、DPI 取整与新版微软拼音能否遵循定位，在键位模型和交叉编译中均无法确认。
- **未实机验证，需要用户操作。** macOS 拼音、五笔与 Windows 微软拼音的组字、候选窗和真实上屏撤销。
- **未实机验证。** macOS 手动聚焦、系统窗口失焦和快捷键争用，25% 至 400% 跨换行及滚动后的像素对位。Windows 安装与运行、原生焦点和快捷键、两种尺寸和主题下的光标及渲染 CPU。

### 五分钟实机检查

macOS 在仓库根目录执行以下命令。加 `--wide --dark` 可直接打开 1440 × 900 深色窗口。

```sh
cd native/experiments/richtext
r1_data=$(mktemp -d)
go run -ldflags '-X github.com/nsgo-dev/nsgo/core.appID=dev.canvepp.r1' ./cmd/r1-probe --data-dir "$r1_data"
```

Windows PowerShell 在仓库根目录执行以下命令。

```powershell
Set-Location native/experiments/richtext
$r1Data = Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString())
New-Item -ItemType Directory -Path $r1Data | Out-Null
go run -ldflags '-X github.com/nsgo-dev/nsgo/core.appID=dev.canvepp.r1' ./cmd/r1-probe --data-dir $r1Data
```

1. 第 1 分钟，在 macOS 拼音或 Windows 微软拼音下点正文现有文字之间，键入拼音并暂停。确认组字紧贴插入点，候选窗在当前行附近，正文没有重复字。选词后用 Cmd/Ctrl+Z 验证一次只撤销这次上屏。再快速输入相邻普通字符并上屏，确认撤销是否把普通字符一起带走。
2. 第 2 分钟，在 25% 和 400% 两档分别点击同一词间、行尾和换行后的文字，拖选一小段。检查插入点和选区对应字符。400% 下滚到末尾，继续组字，确认候选窗随可见插入点移动。
3. 第 3 分钟，在 macOS 切五笔重复组字、选词、撤销；Windows 重复测试行尾及系统显示缩放下的候选窗。组字中按 Esc 应先关闭候选，结束组字后再按 Esc，应在状态行和终端看到 `Esc`。
4. 第 4 分钟，在空闲编辑状态按 Cmd/Ctrl+Enter，再点「编辑器外」。确认状态行／终端依次出现 `Mod+Enter`、`Blur`，正文仍可继续编辑。
5. 第 5 分钟，切换浅色／深色，检查正文、选区和光标。关闭后用 `--wide --dark` 启动另一尺寸，再核对文字和光标。可把候选窗偏移、撤销结果和截图记到 `artifacts/native-sticky-notes-r1/`。

## 复现命令

产品模块与实验模块的 `go vet` 和无缓存竞态测试均通过。AppKit 截图与按键探针均执行成功，按键探针记录的是性能指标，是否达到 8 ms 以本报告数据为准。 [产品模块检查](../artifacts/native-sticky-notes-r1/native-checks.txt) · [实验模块检查](../artifacts/native-sticky-notes-r1/probe-tests.txt)

```sh
cd native
go vet ./...
go test -race -count=1 ./...
cd experiments/richtext
go vet ./...
go test -race -count=1 -v ./...
# 预期退出 1，编译错误为 richeditor.View 无法赋值给 core.Native。
go build ./testdata/native-embed
GOMAXPROCS=1 go test -run '^$' -bench '^Benchmark64KiB$' -benchtime=60x -count=3 -benchmem
./package-size.sh
```

实验模块单独运行 `go vet` 和 `go test`，因为父模块的 `./...` 不遍历嵌套模块。`package-size.sh` 在临时目录对基线和实验版分别执行 `./scripts/build-macos.sh` 与 `./scripts/build-windows.sh`。若已用同一基线构建过两个平台，可传 `../../dist` 复用基线包。

在实验目录可复查无界面布局的 CPU 热点。

```sh
r1_profile=$(mktemp -d)
GOMAXPROCS=1 go test -run '^$' -bench '^Benchmark64KiB/(single-paragraph|many-paragraphs)/headless-key$' \
  -benchtime=80x -cpuprofile "$r1_profile/cpu.prof" -o "$r1_profile/bench.test"
go tool pprof -list 'approxText.carets' "$r1_profile/bench.test" "$r1_profile/cpu.prof"
```

在实验目录可独立编译示例入口。

```sh
r1_bin=$(mktemp -d)
go build -ldflags '-X github.com/nsgo-dev/nsgo/core.appID=dev.canvepp.r1' \
  -o "$r1_bin/r1-probe" ./cmd/r1-probe
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 \
  go build -ldflags '-X github.com/nsgo-dev/nsgo/core.appID=dev.canvepp.r1' \
  -o "$r1_bin/r1-probe.exe" ./cmd/r1-probe
```

从仓库根目录复测 AppKit 窗口与 CPU。NSGo 的平台测试宿主在内存中准备样例，并在后台发键。

```sh
cd native
r1_tools=$(mktemp -d)
go build -o "$r1_tools/nsgo" github.com/nsgo-dev/nsgo/cmd/nsgo
cd experiments/richtext
"$r1_tools/nsgo" test -target macos -run '^TestNativeScreenshots$' \
  -screenshots ../../../artifacts/native-sticky-notes-r1
"$r1_tools/nsgo" test -target macos -run '^TestNativeKeyCPU$'
```
