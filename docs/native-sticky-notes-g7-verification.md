# G-7 全部便签视图

## 界面验收合同

「全部便签」右上角视图菜单提供列表、日历、关系图，三种视图使用同一个搜索、筛选和详情编辑会话。保存失败时保留当前视图与编辑内容。回收站仍可用列表管理，日历和关系图说明其可用范围。

日历显示月、周、日和当前日期范围，支持翻页、今天、方向键和展开同日的更多便签。右侧详情承接条目选择。空白日期可在原位新建。关系图在纯色工作面上区分双链、标签与日期关系，提供定位节点的键盘入口。拖动、指针中心缩放、固定与释放均在图内完成。正文双链和标签沿用链接样式，编辑时以 Command／Ctrl + 单击触发。

验收使用临时资料库。在 1000 × 680 与 1440 × 900 的浅深主题下捕获三种视图。自动检查覆盖导航、保存失败、双链命中、日期归档和图布局交互。性能记录包含每帧绘制指令与模拟的 p95。

## 实现与合并接点

- 列表、日历和关系图使用同一份过滤结果和详情编辑会话。视图偏好存入当前资料库的 `native_meta.note_library_mode`。「全部图片」的布局状态位于运行中的工作区，跨重启偏好沿用便签设置的资料库存储方式。
- 日历将 G-4 的正文日期条目与本地时区下的创建和更新时间合并。一个日期格内同一便签出现一次。双击日期空白处以 `YYYY-MM-DD` 作为新便签正文，并在当前日历打开详情。
- 图沿用 G-4 的节点上限与位置延续规则。普通模式每帧推进两步，冷却后停止调度。减少动态效果时使用静态布局。标签避开节点和其他标签，密集处可通过悬停或「定位关系图节点」读取全名。图中区分三类边的颜色、线宽与断线。
- `noteview` 在排版时读取 `notegraph.VisitRelationSpans`。匹配跨富文本片段及折行，保留已有的 Markdown 链接和行内代码样式。双链沿用 G-4 的显式标题／首个非空正文块、空白与大小写匹配。同名时在全部活动便签中优先选择最近更新的便签。标签按完整词匹配。
- 合并时留意 `notes_library.go` 的视图分派和共享详情、`notes_library_actions.go` 的新建入口、`note_toolbar.go` 和 `note_file_links.go` 中的链接分派、`noteview/layout.go` 的显示层链接及本次共享的 G-4 引用扫描入口。保留 G-5 的文件链接安全检查、图片缓存和共用工具条。日期与引用解析规则沿用 G-4。

## AppKit 截图

四组截图均使用独立的临时资料库和 AppKit 测试宿主，每组包含列表、月历和关系图。

| 窗口与主题 | 列表 | 日历 | 关系图 |
| --- | --- | --- | --- |
| 1000 × 680 浅色 | [查看](../artifacts/native-sticky-notes-g7/macos-1000x680-light-list.png) | [查看](../artifacts/native-sticky-notes-g7/macos-1000x680-light-calendar.png) | [查看](../artifacts/native-sticky-notes-g7/macos-1000x680-light-graph.png) |
| 1000 × 680 深色 | [查看](../artifacts/native-sticky-notes-g7/macos-1000x680-dark-list.png) | [查看](../artifacts/native-sticky-notes-g7/macos-1000x680-dark-calendar.png) | [查看](../artifacts/native-sticky-notes-g7/macos-1000x680-dark-graph.png) |
| 1440 × 900 浅色 | [查看](../artifacts/native-sticky-notes-g7/macos-1440x900-light-list.png) | [查看](../artifacts/native-sticky-notes-g7/macos-1440x900-light-calendar.png) | [查看](../artifacts/native-sticky-notes-g7/macos-1440x900-light-graph.png) |
| 1440 × 900 深色 | [查看](../artifacts/native-sticky-notes-g7/macos-1440x900-dark-list.png) | [查看](../artifacts/native-sticky-notes-g7/macos-1440x900-dark-calendar.png) | [查看](../artifacts/native-sticky-notes-g7/macos-1440x900-dark-graph.png) |

## 验证命令

在 Apple M4、Go 1.27.3、NSGo 0.4.0 下从 `native/` 运行。

```sh
go vet ./...
go test -race ./...
go test . ./internal/noteview ./internal/notegraph \
  -run '^(TestNoteLibrary|TestReference|TestEditorReference|TestExtractRelation)' -count=1
go test . -run '^$' -bench '^BenchmarkNoteLibraryGraphFrame300Notes1000Edges$' \
  -benchmem -benchtime=1s -count=3 -cpu=1

g7_stage=$(mktemp -d)
g7_mod=$(python3 scripts/prepare-nsgo.py "$g7_stage/sdk")
GOFLAGS="-modfile=$g7_mod -tags=canvepp_desktop" go vet ./...
GOFLAGS="-modfile=$g7_mod -tags=canvepp_desktop" go test -race ./...
CGO_ENABLED=1 GOFLAGS="-modfile=$g7_mod -tags=canvepp_desktop" go tool nsgo test \
  -target macos -run '^(TestNativeNotesLibraryViewsScreenshots|TestNoteLibraryViewInteractions|TestNoteLibraryReferencesFromCanvasAndFloatingNote)$' \
  -screenshots ../artifacts/native-sticky-notes-g7 .
./scripts/build-macos.sh
./scripts/build-windows.sh
```

普通与补丁两种 SDK 模式的 `go vet ./...` 和 `go test -race ./...` 均通过，主包竞态测试分别用时 190.305 秒和 184.755 秒。AppKit 三项通过，复测固定日期夹具后，日历交互用例在 AppKit 和两种竞态模式下均通过。macOS arm64 构建和深度签名检查通过。Windows x64 ZIP 与 NSIS 安装器构建通过。两份 ZIP 均通过完整性检查。

单元测试涵盖本地日期、重复条目、翻页和方向键、保存失败阻止切换、视图偏好重新读取、双链与精确标签匹配、缺失便签创建、跨片段及折行命中、平移、固定、释放、指针中心缩放和拓扑更新。AppKit 检查三处便签的跳转入口、日期双击新建、视图菜单、关系图节点与可访问定位菜单以及回收站空态。

以 300 张便签、15 个日期节点、15 个标签节点和 1000 条不同关系构造基准。三轮 p95 分别是 **3.573、2.929、2.516 ms**。采样覆盖两步力导向推进、位置快照、标签摆放及 Go 绘制指令生成。

## 未验证

- 打包版 macOS 真实窗口中的实体键鼠、触控板、VoiceOver，以及桌面便签跨 Space、全屏或多屏时的跳转。
- macOS 拼音和五笔的组字、候选窗、上屏和撤销。
- Windows 安装、运行时渲染、微软拼音、实体输入和 Narrator。
- 原生窗口的 GPU 合成与实机帧率。

测试使用独立临时库。正式资料库和 `/tmp/canvepp-try/data` 均未访问。未调用付费生图。

## 改动文件

- 页面与视图。 `native/notes_library.go`、`notes_library_actions.go`、`notes_library_model.go`、`notes_library_views.go`、`notes_library_calendar.go`、`notes_library_graph.go`、`notes_library_references.go`。
- 正文显示与分派。 `native/internal/notegraph/relation.go`、`native/internal/noteview/editor.go`、`editor_pointer.go`、`editor_view.go`、`layout.go`、`references.go`、`native/note_toolbar.go`、`native/note_file_links.go`。
- 测试与截图。 `native/notes_library_views_test.go`、`notes_library_views_ui_test.go`、`native/internal/noteview/references_test.go`，以及上表的十二张 AppKit 截图。
- 界面规范和验收。 `docs/interface-design.md` 与本记录。
