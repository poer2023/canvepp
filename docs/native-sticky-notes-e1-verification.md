# E-1 便签文档模型与编辑操作验证

基线为 `feature/sticky-notes` 的 `ce29889`，验证环境为 Apple M4（darwin/arm64）、Go 1.27.3、NSGo 0.2.0。变更范围为 `native/internal/notedoc` 和本记录。E-2 与 E-4 共用的类型定义见 [doc.go](../native/internal/notedoc/doc.go)。

## 功能与往返

- `TestMarkdownRoundTrip10000` 使用 PCG 固定种子 (52, 229)，检查 10,000 份生成文档序列化后能恢复为规范化文档，以及 10,000 个输入字符串经解析、序列化、再次解析后保持稳定。样例包含中文、组合字符、ZWJ 表情、旗帜、空行、标记字面量、残缺的括号和星号，以及非 UTF-8 字节。
- 两个 fuzz 目标分别检查任意输入的解析稳定性和生成文档的往返。单元测试另核对字面文字完整性、交叠标记、复杂链接、存储与外部导出的行分隔、代码围栏和缩进。
- 编辑测试覆盖插入、正向与反向删除、跨块删除选区、拆块、合并、行内标记、链接、块类型、勾选、缩进、复制与粘贴。对跨样式的组合字符与 ZWJ 表情检查，确认移动、删除会经过完整字素。插入测试同时检查了旧快照和未编辑块的 runs 复用。
- 历史测试覆盖相邻键入分组、时间和位置断开、组字上屏单步撤销、反向选区恢复、重做、分支编辑和 200 步上限。

## 测试命令

所有命令从 `native/` 运行。

| 命令 | 结果 |
| --- | --- |
| `go vet ./...` | 通过 |
| `go test -race ./...` | 通过。macOS 链接器提示忽略重复的 `-lobjc`，退出码为 0 |
| `go test ./internal/notedoc` | 通过，包括固定种子和编辑单元测试 |
| `go test ./internal/notedoc -run='^$' -fuzz='^FuzzMarkdownSource$' -fuzztime=20s -parallel=2` | 通过，297,790 次执行 |
| `go test ./internal/notedoc -run='^$' -fuzz='^FuzzMarkdownDocument$' -fuzztime=20s -parallel=2` | 通过，55,498 次执行 |
| `go test ./internal/notedoc -run='^$' -bench='^BenchmarkNote64KiB$' -benchmem -count=3` | 通过，见下表 |
| `./scripts/build-macos.sh` | 通过，生成 macOS arm64 应用 ZIP |
| `./scripts/build-windows.sh` | 通过，生成 Windows x64 ZIP 和 NSIS 安装器 |
| `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -c -o "$staging/notedoc.test.exe" ./internal/notedoc` | 通过，`staging` 指向临时目录 |

## 性能

样本的存储 Markdown 长度为 65,536 字节，共 600 个块，混合段落、标题、列表、任务和行内标记。插入基准轮换各块的中部光标，每次从同一文档快照插入一个汉字。Markdown 基准写出整份文档并核对与输入样本一致。每轮使用至多最近 4,096 个耗时样本计算 p95。

| 操作 | 第 1 轮 p95 | 第 2 轮 p95 | 第 3 轮 p95 | 规格上限 |
| --- | ---: | ---: | ---: | ---: |
| 插入单字 | 0.02642 ms | 0.04917 ms | 0.04029 ms | 0.2 ms |
| `Markdown()` | 0.7549 ms | 0.8581 ms | 0.7991 ms | 2 ms |

## 集成约定

- 键入合并窗口取 750 ms。调用方为普通键入传 `EditTyping`，一次输入法上屏传 `EditComposition`，焦点或选区单独变化时调用 `BreakGroup`。
- 选区使用块内 UTF-8 字节偏移，编辑前将选区向外对齐字素，光标落在完整字素边界。词移动将单个汉字和符号字素作为独立停靠点。
- 回车在列表内续项，拆出的任务项默认未勾选。在标题末尾回车，新块为普通段落。
- 纯文本粘贴通过 `InsertFragment(FromPlainText(text))` 保留字面前缀。编辑结果、复制片段与历史快照可共享未修改的切片，调用方应将它们视为只读。
- 存储使用 `Doc.Markdown()`。外部复制或助手使用 `Doc.ExportMarkdown()`，后者在标准 Markdown 分隔符无法表达相邻和交叠样式时使用内联 HTML。

## 未验证

- macOS 真实窗口内的交互、1000 × 680 和 1440 × 900 两种尺寸，以及浅色和深色主题。
- macOS 拼音、五笔的组字、候选窗定位和实际键入上屏。
- Windows 实机安装和运行、原生窗口交互、微软拼音组字和上屏。
- 合入后的正式资料库一致性。
