# G-4 便签日历与关系图验证记录

G-4 在 `native/internal/notegraph` 读取 `notedoc.Doc`，输出日历条目、日格、关系图拓扑与布局。包依赖 Go 标准库和 `notedoc`，由 G-7 接入「全部便签」页。

## 数据与交互合同

- `Note{ID, Title, Color, UpdatedAt, Doc}` 接收便签数据，`DisplayTitle()` 取显式标题或第一个非空文本块。日期来自正文。条目的 `LineNumber` 从 1 开始，对应文档块索引。
- `ExtractDateKey` 支持 2000 至 2099 年以及 `-`、`/`、`.` 分隔符，以首个有效日期为准。 `ExtractDateEntries` 和 `BuildCalendarEntries` 识别列表沿用日期、空行断开日期及「物料」「交稿时间」的组合。正文内联样式由 notedoc 解析，日期与关系使用可见文本。日历标签最多 42 个 Unicode 码点，同日按标题字典序、行号稳定排序。
- `BuildCalendarViewDays(month, activeDateKey, view, entries, today)` 支持 `CalendarViewMonth`、`CalendarViewWeek`、`CalendarViewDay`。月格固定 42 天，周一开周，周格 7 天，日格 1 天。按 `month.Location()` 计算本地日期，`today` 由调用方传入。 `DateKey` 和 `DateFromKey` 可供导航复用。
- `BuildRelationGraph(notes, entries, selectedNoteID, activeDateKey)` 沿用原项目的可见范围，包含有日历条目的便签与当前所选便签。双链优先在可见便签中解析，未解析链接和标签各有术语节点。便签、日期、术语上限分别为 180、90、90，所选便签、当前日期和所选便签的术语优先保留。互链和同日多条日历条目合并成一条无向边。 `ExtractRelationRefs`、`NormalizeWikiLinkLabel`、`NormalizeRelationTarget` 可供 G-7 解析跳转。
- `NewSimulation(graph, width, height)` 创建布局。 `Step()` 返回本次是否推进，`Graph()` 返回独立快照。 `Update(graph)` 按节点 ID 延续位置、速度和固定状态，新邻居从已有节点附近出发。使用 `Pin(id, x, y)` 固定或移动节点，`Unpin(id)` 释放，`Resize(width, height)` 更新向心目标。 `Alpha()` 读取当前温度，`Reheat(alpha)` 可继续已冷却的布局。调用方在同一个 goroutine 驱动模拟器。
- `FitRelationGraphToCanvas` 返回缩放和平移，`HitTestRelationGraphNode` 接受视图局部坐标，`BuildRelationGraphConnectedSet` 返回悬停节点的一跳邻居，或当前激活节点与边的端点。

模拟器沿用原项目的距离、强度、速度阻尼与 alpha 衰减。四叉树为 Barnes–Hut 斥力和两轮碰撞搜索提供空间索引。固定节点参与斥力与碰撞，位置和速度锁定。相同输入和操作序列使用相同种子。与原项目的差异包括 Go 字典序代替本地化排序，以及日历去除标签中的有效日期时覆盖 10–12 月。图的布局坐标由 Go 模拟器计算。

## 单元测试与基准

在 Apple M4、macOS arm64、Go 1.27.3 下从 `native/` 运行。补丁模式使用独立的 SDK 暂存目录。

```sh
stage=$(mktemp -d)
mod=$(python3 scripts/prepare-nsgo.py "$stage/sdk")
```

| 命令 | 结果 |
| --- | --- |
| `go test ./internal/notegraph -count=1` | 通过 |
| `go test ./internal/notegraph -cover` | 通过，语句覆盖率 96.6% |
| `go vet ./...` | 通过 |
| `go test -race ./...` | 通过，主包 175.489 s，notegraph 1.062 s |
| `GOFLAGS="-modfile=$mod -tags=canvepp_desktop" go vet ./...` | 通过，SDK 应用全部七份 NSGo v0.4.0 补丁 |
| `GOFLAGS="-modfile=$mod -tags=canvepp_desktop" go test -race ./...` | 通过，主包 159.500 s，notegraph 1.105 s |
| `CGO_ENABLED=1 GOFLAGS="-modfile=$mod -tags=canvepp_desktop" go tool nsgo test -target macos -run '^Test(ExtractDate\|BuildCalendar\|ExtractRelation\|BuildRelation\|FitAndHit\|Simulation)' ./internal/notegraph` | 11 项通过，0 失败、0 跳过 |
| `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -c -o "$target/notegraph.test.exe" ./internal/notegraph` | 通过，产物为 Windows x86-64 PE32+ 测试可执行文件，`target` 为临时目录 |
| `./scripts/build-macos.sh` | 通过，生成签名后的 macOS arm64 ZIP |
| `./scripts/build-windows.sh` | 通过，生成 Windows x64 ZIP 和 NSIS 安装器 |

单元测试覆盖中文物料和交稿时间、复核日期、有效日期和闰年、富文本 run、任务与列表、附件元数据、跨月和夏令时日格、双链与标签去重、图节点上限、聚焦和命中、确定性、冷却、碰撞及持续拖动。固定节点与自由节点的收敛测试允许附加碰撞留白有半个坐标单位的残余误差。

```sh
go test ./internal/notegraph -run '^$' -bench '^BenchmarkSimulationStep300Notes1000Edges$' -benchmem -benchtime=1s -count=3
```

基准直接构造 300 个便签节点及 1000 条无向边，测量力与碰撞的单步推进。三次分别为 433.276、418.916、430.116 µs/步，中位数 **430.116 µs/步**，35–37 B/op，allocs/op 显示为 0。布局冷却后重新升温以持续测量，快照和绘制时间另由调用方承担。

## 未验证

- G-7 接入真实「全部便签」窗口后的日历切换、点击、拖拽、缩放和双链跳转，以及两种主题、窗口尺寸和实机帧率。
- macOS 拼音、五笔、候选窗口与实体键鼠、触控板操作。
- Windows 安装后的窗口、交互及微软拼音。Windows 验证覆盖在 macOS 上交叉编译和打包。
- 正式资料库与正在试用的资料库均未访问。未启动 Canvepp Native 应用，也未使用真实模型或付费生图。

## 合并注意事项

G-4 的源码和测试均在 `native/internal/notegraph/`。G-2 合入后应确认 `Doc.PlainText` 和 `Block.PlainText` 仍提供供日期与引用提取的文本。G-7 需将已解析的 `notedoc.Doc` 和有效便签列表传入 API，并以快照中的 `NoteID`、`DateKey`、`RefKind` 解释图节点；图节点和边的 `ID` 用作不透明键。
